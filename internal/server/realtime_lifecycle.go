// This file implements the per-user IDLE watcher lifecycle behind the realtime
// UI: it owns at most one ticket-33 imap.Watcher per user, starts it when the
// first browser session subscribes, shares the watcher across that user's open
// sessions by reference counting, and stops it on logout or once the last
// session has been gone for the grace period.
//
// The manager wraps the frozen imap.Watcher and internal/updates bus rather
// than changing them: a WatcherFactory builds a watcher against the user's
// selected mailbox, and each user gets a private bus so one user's mailbox
// events can never reach another's subscribers.
package server

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/updates"
)

// DefaultRealtimeIdleTimeout is how long a user's watcher is kept after their
// last browser session unsubscribes, so navigating between pages does not stop
// and restart the IDLE connection.
const DefaultRealtimeIdleTimeout = 30 * time.Second

// ErrRealtimeClosed reports that Acquire was called on a closed WatcherManager.
var ErrRealtimeClosed = errors.New("server: realtime manager is closed")

// Watcher is the IDLE watcher lifecycle the manager drives, one per user. The
// ticket-33 *imap.Watcher implements it; keeping it an interface lets a test
// substitute a fake and assert start/stop without a mail server.
type Watcher interface {
	// Start launches the watcher's goroutine and is a no-op after the first
	// call.
	Start(ctx context.Context)
	// Stop stops the watcher, waits for its goroutine, and releases its
	// connection. It is idempotent.
	Stop() error
}

// WatcherFactory builds a Watcher for one user's mailbox that publishes changes
// to bus. Production uses NewIMAPWatcherFactory; tests substitute a fake.
type WatcherFactory func(username, password, mailbox string, bus *updates.Bus) (Watcher, error)

// NewIMAPWatcherFactory returns a WatcherFactory that builds ticket-33 IDLE
// watchers against cfg, one per user and watched mailbox.
func NewIMAPWatcherFactory(cfg imap.Config, opts imap.WatcherOptions) WatcherFactory {
	return func(username, password, mailbox string, bus *updates.Bus) (Watcher, error) {
		return imap.NewWatcher(cfg, username, password, mailbox, bus, opts)
	}
}

// WatcherManagerOptions tune a WatcherManager. The zero value is usable.
type WatcherManagerOptions struct {
	// IdleTimeout is how long a user's watcher is kept after the last browser
	// session unsubscribes. Zero selects DefaultRealtimeIdleTimeout; a negative
	// value stops the watcher immediately on the last unsubscribe.
	IdleTimeout time.Duration
	// Logger receives lifecycle diagnostics. Nil selects slog.Default().
	Logger *slog.Logger
}

// WatcherManager owns one IDLE watcher and one update bus per user. A watcher
// is started on the user's first subscription and shared by every later one;
// StopUser drops it on logout and Close drops them all. It is safe for
// concurrent use.
type WatcherManager struct {
	factory     WatcherFactory
	idleTimeout time.Duration
	logger      *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	users  map[string]*realtimeUser
	closed bool

	closeOnce sync.Once
}

// realtimeUser is one user's live watcher state: their private bus, the
// watcher publishing to it, the mailbox it watches, and how many browser
// sessions are subscribed.
//
// Known limitation (review-34, deliberately deferred): a watcher is keyed by
// username alone, so a user who watches two mailboxes at once shares a single
// watcher that is re-pointed at whichever mailbox was selected most recently;
// the older page then sees changes only for the re-pointed mailbox. Keying by
// user+mailbox is a design change tracked separately and is not implemented
// here.
type realtimeUser struct {
	username  string
	mailbox   string
	bus       *updates.Bus
	watcher   Watcher
	refs      int
	idleTimer *time.Timer
}

// NewWatcherManager returns a WatcherManager that builds watchers with factory.
func NewWatcherManager(factory WatcherFactory, opts WatcherManagerOptions) *WatcherManager {
	idle := opts.IdleTimeout
	if idle == 0 {
		idle = DefaultRealtimeIdleTimeout
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WatcherManager{
		factory:     factory,
		idleTimeout: idle,
		logger:      cmp.Or(opts.Logger, slog.Default()),
		ctx:         ctx,
		cancel:      cancel,
		users:       make(map[string]*realtimeUser),
	}
}

// Acquire subscribes one browser session to the user's mailbox events. It
// starts the user's watcher on the first call, reusing it while the mailbox is
// unchanged; a different mailbox stops the old watcher and starts one for the
// new mailbox. The returned Subscription is closed by Unsubscribe, StopUser or
// Close, and the returned release function must be called once the session
// ends. Only one watcher runs per user at a time.
func (m *WatcherManager) Acquire(username, password, mailbox string) (*updates.Subscription, func(), error) {
	if mailbox == "" {
		return nil, nil, errors.New("server: realtime mailbox is empty")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, ErrRealtimeClosed
	}
	u := m.users[username]
	created := u == nil
	if created {
		u = &realtimeUser{username: username, bus: updates.NewBus()}
		m.users[username] = u
	}
	if u.idleTimer != nil {
		u.idleTimer.Stop()
		u.idleTimer = nil
	}
	// Subscribe before the watcher is built, so an event published the moment
	// the watcher starts is queued for this session rather than dropped.
	u.refs++
	sub := u.bus.Subscribe(0)
	if err := m.startWatcherLocked(u, password, mailbox); err != nil {
		sub.Unsubscribe()
		if u.refs > 0 {
			u.refs--
		}
		if u.refs == 0 {
			// No session is left and the watcher never came up. Reap the entry
			// (now or after the grace period) instead of stranding it and its
			// open bus in the map with no timer to stop them.
			m.scheduleStopLocked(u)
		}
		m.mu.Unlock()
		return nil, nil, err
	}
	m.mu.Unlock()
	return sub, func() { m.release(username) }, nil
}

// startWatcherLocked ensures u's watcher watches mailbox, stopping any watcher
// for a different mailbox first. The caller must hold m.mu.
func (m *WatcherManager) startWatcherLocked(u *realtimeUser, password, mailbox string) error {
	if u.watcher != nil && u.mailbox == mailbox {
		return nil
	}
	if u.watcher != nil {
		if err := u.watcher.Stop(); err != nil {
			m.logger.Warn("realtime: stop previous watcher", "user", u.username, "error", err)
		}
		u.watcher = nil
	}
	w, err := m.factory(u.username, password, mailbox, u.bus)
	if err != nil {
		return err
	}
	u.watcher = w
	u.mailbox = mailbox
	w.Start(m.ctx)
	return nil
}

// release ends one browser session's subscription. The last release either
// stops the watcher immediately or schedules that stop after the grace period,
// so a page navigation can re-subscribe without churning the IDLE connection.
func (m *WatcherManager) release(username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[username]
	if u == nil {
		return
	}
	if u.refs > 0 {
		u.refs--
	}
	if u.refs > 0 {
		return
	}
	m.scheduleStopLocked(u)
}

// scheduleStopLocked stops u's watcher once its refs have reached zero:
// immediately when the grace period is disabled, otherwise after the idle
// timeout so a page navigation can re-subscribe without churning the IDLE
// connection. The caller must hold m.mu.
func (m *WatcherManager) scheduleStopLocked(u *realtimeUser) {
	if m.idleTimeout < 0 {
		m.stopUserLocked(u)
		return
	}
	if u.idleTimer == nil {
		username := u.username
		u.idleTimer = time.AfterFunc(m.idleTimeout, func() { m.expire(username) })
	}
}

// expire stops a user's watcher after the grace period, unless a session
// subscribed again in the meantime.
func (m *WatcherManager) expire(username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[username]
	if u == nil || u.refs > 0 {
		return
	}
	u.idleTimer = nil
	m.stopUserLocked(u)
}

// StopUser stops a user's watcher and closes their bus, ending every open
// browser session's subscription. It is called on logout, and is a no-op for a
// user with no watcher.
func (m *WatcherManager) StopUser(username string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u := m.users[username]; u != nil {
		u.refs = 0
		m.stopUserLocked(u)
	}
}

// stopUserLocked stops u's watcher, closes its bus and forgets the user. The
// caller must hold m.mu.
func (m *WatcherManager) stopUserLocked(u *realtimeUser) {
	if u.idleTimer != nil {
		u.idleTimer.Stop()
		u.idleTimer = nil
	}
	if u.watcher != nil {
		if err := u.watcher.Stop(); err != nil {
			m.logger.Warn("realtime: stop watcher", "user", u.username, "error", err)
		}
		u.watcher = nil
	}
	u.bus.Close()
	delete(m.users, u.username)
}

// Close stops every watcher and releases every bus. It is idempotent, and
// Acquire afterwards returns ErrRealtimeClosed.
func (m *WatcherManager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		for _, u := range m.users {
			m.stopUserLocked(u)
		}
		m.closed = true
		m.mu.Unlock()
		m.cancel()
	})
}
