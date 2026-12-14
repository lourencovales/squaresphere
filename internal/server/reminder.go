// This file implements the reminder sweep: the background half of Web Push
// reminders (ADR-0031, ticket 6). Reminders fire without a request — there is
// no session in a background context to read credentials from — so each sweep
//
//  1. lists the users holding at least one push subscription,
//  2. reaches each user's CalDAV with the credentials of their most recent
//     session, vault-decrypted the same way a request would,
//  3. queries every calendar for events overlapping a short window around
//     now, expands recurrence, and resolves each VALARM's fire instant,
//  4. delivers one push per due alarm to every subscription the user holds,
//     pruning endpoints the push service reports gone.
//
// The sweep's own state is one timestamp in memory: alarms whose fire instant
// falls in (lastSweep, now] are delivered, so a sweep interval cannot
// double-fire, and a restart skips nothing that already fired but never
// replays a backlog — reminders are best-effort, and a server that was down
// should not wake a phone for every alarm that passed while it was down.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
)

// reminderPayload is the JSON body pushed to the service worker: enough for a
// notification without leaking the calendar's contents. The service worker
// shows title and body; fires_at is the alarm's own instant, so the
// notification can say when it is due.
type reminderPayload struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	FiresAtISO string `json:"fires_at"`
}

// ReminderCalendarSource is the calendar seam the sweep reads: the same
// calendar.Store the agenda drives, resolved per user. *calendar.Factory
// implements it through ForUser; tests fake it.
type ReminderCalendarSource interface {
	// RemindersDue returns the alarms due in (from, to] across every calendar
	// the user holds, as (summary, fire time) pairs ready to deliver.
	RemindersDue(ctx context.Context, username, password string, from, to time.Time) ([]DueReminder, error)
}

// DueReminder is one alarm resolved to a fire instant, ready to deliver.
type DueReminder struct {
	Summary  string
	FireTime time.Time
}

// PushConfig is what the sweep and the endpoints share: the delivery seam,
// the subscription store, and whether the feature is configured at all.
type PushConfig struct {
	Sender push.Sender
	Store  push.Store
	// Vault opens the sealed passwords the sweep reads from each user's most
	// recent session. The binding is the user id, exactly as the request path
	// binds it.
	Vault      PasswordVault
	Users      UserStore
	Calendars  ReminderCalendarSource
	SessionSrc ReminderSessionSource
	Enabled    bool
}

// ReminderSessionSource is the sliver of the session store the sweep needs:
// each user's most recent session, vault-sealed. The row type is push's
// SealedSession, the shape every backend's implementation returns.
type ReminderSessionSource interface {
	LatestSessionPerUser(ctx context.Context, userIDs []int64) (map[int64]push.SealedSession, error)
}

// ReminderSweeper runs the reminder sweep on a ticker until stopped. It is
// started by cmd wiring next to the maintenance loop and stopped with it.
type ReminderSweeper struct {
	cfg       PushConfig
	logger    *slog.Logger
	interval  time.Duration
	lastSweep time.Time
}

// NewReminderSweeper returns a sweeper running at interval. The first sweep
// sets the baseline: nothing before the process started is delivered.
func NewReminderSweeper(cfg PushConfig, logger *slog.Logger, interval time.Duration) *ReminderSweeper {
	return &ReminderSweeper{
		cfg:       cfg,
		logger:    logger,
		interval:  interval,
		lastSweep: time.Now(),
	}
}

// Run sweeps until ctx is done. One sweep's failure is logged and the loop
// continues, exactly like the maintenance loop: a transient CalDAV or database
// failure cannot take the sweeper down.
func (s *ReminderSweeper) Run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sweepOnce(ctx)
		}
	}
}

// sweepOnce delivers every alarm due since the last sweep.
func (s *ReminderSweeper) sweepOnce(ctx context.Context) {
	now := time.Now()
	windowFrom := s.lastSweep
	// The window advances before the work: a sweep's failure is logged and the
	// loop continues, and re-reading the same window next time would retry a
	// window's alarms once per failure. The best-effort contract accepts the
	// lost interval; what it never does is double-fire.
	s.lastSweep = now

	userIDs, err := s.cfg.Store.Users(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "reminder: list push users", "error", err)
		return
	}
	if len(userIDs) == 0 {
		return
	}
	sessions, err := s.cfg.SessionSrc.LatestSessionPerUser(ctx, userIDs)
	if err != nil {
		s.logger.ErrorContext(ctx, "reminder: latest sessions", "error", err)
		return
	}

	for _, userID := range userIDs {
		sess, ok := sessions[userID]
		if !ok {
			continue // no session to reach CalDAV with
		}
		user, err := s.cfg.Users.GetUser(ctx, userID)
		if err != nil {
			s.logger.ErrorContext(ctx, "reminder: resolve user", "user_id", userID, "error", err)
			continue
		}
		password, err := s.cfg.Vault.Decrypt(sess.EncryptedPassword, sess.KeyID, strconv.FormatInt(userID, 10))
		if err != nil {
			// A session sealed under an unknown key (a rotation that lost its
			// retired key) is not recoverable by any retry; log and skip.
			s.logger.ErrorContext(ctx, "reminder: decrypt session password",
				"user_id", userID, "error", err)
			continue
		}
		due, err := s.cfg.Calendars.RemindersDue(ctx, user.Username, password, windowFrom, now)
		if err != nil {
			s.logger.WarnContext(ctx, "reminder: read calendars",
				"user_id", userID, "error", err)
			continue
		}
		s.deliver(ctx, userID, due)
	}
}

// deliver sends one push per due alarm to every subscription the user holds,
// pruning subscriptions the push service reports gone. The last delivery's
// status decides the log line; per-alarm failures are counted, not fatal.
func (s *ReminderSweeper) deliver(ctx context.Context, userID int64, due []DueReminder) {
	if len(due) == 0 {
		return
	}
	subs, err := s.cfg.Store.Subscriptions(ctx, userID)
	if err != nil {
		s.logger.ErrorContext(ctx, "reminder: list subscriptions", "user_id", userID, "error", err)
		return
	}
	for _, sub := range subs {
	alarms:
		for _, r := range due {
			body, err := json.Marshal(reminderPayload{
				Title:      "Calendar reminder",
				Body:       r.Summary,
				FiresAtISO: r.FireTime.Format(time.RFC3339),
			})
			if err != nil {
				// Marshal of a plain struct with fixed field types cannot fail;
				// the guard exists so the delivery below stays a single path.
				s.logger.ErrorContext(ctx, "reminder: encode payload", "error", err)
				continue
			}
			err = s.cfg.Sender.Send(ctx, sub, body)
			switch {
			case err == nil:
				_ = s.cfg.Store.Touch(ctx, sub.ID)
			case errors.Is(err, push.ErrGone):
				// One durable verdict per subscription: prune and stop — the
				// remaining alarms would each fail gone and re-delete.
				s.logger.InfoContext(ctx, "reminder: pruning expired push endpoint",
					"user_id", userID, "endpoint", sub.Endpoint)
				_ = s.cfg.Store.Delete(ctx, sub.ID)
				break alarms
			default:
				s.logger.WarnContext(ctx, "reminder: deliver",
					"user_id", userID, "error", err)
			}
		}
	}
}

// reminderFetchSpan is how far beyond the alarm window the adapter widens its
// CalDAV query, so an alarm whose trigger sits off its event's boundary is
// still fetched. Forty-eight hours covers "the day before" style reminders
// with room for the alarm to be relative to an event's end.
const reminderFetchSpan = 48 * time.Hour

// calendarReminders adapts internal/calendar's Factory to the sweep's
// ReminderCalendarSource: one per-user client, every calendar queried for the
// window, each object parsed and recurrence-expanded. The viewer location for
// expansion is UTC — the sweep compares instants, not wall clocks, and the
// payload carries RFC 3339 so the browser renders it in its own zone.
type calendarReminders struct {
	// forUser resolves the calendar.Store one user's credentials see. It is a
	// function rather than the concrete Factory so tests can inject a fake
	// calendar store, exactly as the request-path seams do.
	forUser func(username, password string) calendar.Store
}

// NewReminderCalendarSource returns the production calendar source for the
// configured CalDAV endpoint.
func NewReminderCalendarSource(factory *calendar.Factory) ReminderCalendarSource {
	return calendarReminders{forUser: factory.ForUser}
}

// RemindersDue returns every alarm across the user's calendars whose fire
// instant falls in (from, to]. A calendar whose objects cannot be listed, or
// one unreadable object, costs itself rather than failing the user's whole
// sweep: the first such error is returned only when nothing was due, so a
// flaky calendar cannot suppress an alarm the other calendars resolved.
//
// The CalDAV query is widened well beyond the alarm window, deliberately: a
// time-range filter matches when the EVENT overlaps the window, and an alarm
// can fire far outside its own event's span ("15 minutes before", or a
// day-ahead reminder on an event starting tomorrow). reminderFetchSpan is the
// bound on how far off an event's boundary a trigger may sit and still be
// found; a trigger beyond it is missed by the sweep and left to the in-page
// scheduler, which is the documented limitation of the best-effort path.
func (a calendarReminders) RemindersDue(ctx context.Context, username, password string, from, to time.Time) ([]DueReminder, error) {
	store := a.forUser(username, password)
	cals, err := store.ListCalendars(ctx)
	if err != nil {
		return nil, fmt.Errorf("list calendars: %w", err)
	}
	queryStart, queryEnd := from.Add(-reminderFetchSpan), to.Add(reminderFetchSpan)
	var due []DueReminder
	var firstErr error
	for _, cal := range cals {
		objs, err := store.QueryObjects(ctx, cal.Path, queryStart, queryEnd)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("calendar %q: %w", cal.Name, err)
			}
			continue
		}
		var events []calendar.Event
		for _, o := range objs {
			evs, err := calendar.ParseCalendar(o.Data, cal.Name)
			if err != nil {
				continue // one unreadable object costs itself
			}
			events = append(events, evs...)
		}
		occs, err := calendar.Expand(events, queryStart, queryEnd, time.UTC)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("expand %q: %w", cal.Name, err)
			}
			continue
		}
		for _, occ := range occs {
			for _, alarm := range occ.Alarms {
				if alarm.FireTime.After(from) && !alarm.FireTime.After(to) {
					due = append(due, DueReminder{Summary: occ.Summary, FireTime: alarm.FireTime})
				}
			}
		}
	}
	if firstErr != nil && len(due) == 0 {
		return nil, firstErr
	}
	return due, nil
}
