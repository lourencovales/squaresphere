package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// CalendarStore is the per-user calendar the agenda reads and the event CRUD
// handlers write through. It is an alias of internal/calendar.Store so a
// handler-test fake and the production CalDAV client are interchangeable at the
// same seam, mirroring ContactStore.
type CalendarStore = calendar.Store

// CalendarStoreFactory builds a per-user CalendarStore from the session's mail
// credentials, so the calendar needs no second credential. It is a seam so
// handler tests need no CalDAV server; production wires internal/calendar.Factory.
type CalendarStoreFactory interface {
	ForUser(username, password string) CalendarStore
}

// CalendarActions is the write subset of CalendarStore the event CRUD handlers
// depend on. *calendar.client (through the factory) and the handler-test fake
// both satisfy it, so the mutations are typed separately from the agenda read.
type CalendarActions interface {
	GetObject(ctx context.Context, path string) (calendar.Object, error)
	PutObject(ctx context.Context, path string, cal *ical.Calendar) (calendar.Object, error)
	DeleteObject(ctx context.Context, path string) error
}

// WithCalendar supplies the calendar factory. A server built without it renders
// the calendar as unavailable and offers no event CRUD.
func WithCalendar(f CalendarStoreFactory) Option {
	return func(s *Server) { s.calendar = f }
}

// CalendarPrefStore persists the per-user calendar legend preferences (which
// calendars are hidden and their colours). It is additive to the Server's
// dependencies: a server built without it keeps every calendar visible with its
// deterministic palette colour and refuses visibility changes.
type CalendarPrefStore interface {
	GetCalendarPrefs(ctx context.Context, userID int64) ([]store.CalendarPref, error)
	SaveCalendarPrefs(ctx context.Context, userID int64, prefs []store.CalendarPref) error
}

// WithCalendarPrefs supplies the calendar preference store. A server built
// without it serves the built-in visibility defaults.
func WithCalendarPrefs(p CalendarPrefStore) Option {
	return func(s *Server) { s.calendarPrefs = p }
}

// agendaWindowDays is the agenda's default window length: today plus the next
// 30 days, matching the prototype's "Next 30 days".
const agendaWindowDays = 30

// calendarPalette assigns each calendar a deterministic colour by its index in
// the discovered list. Per-user preferences override it once a user has saved a
// colour for a calendar.
var calendarPalette = []string{
	"#3b82f6", // blue
	"#10b981", // green
	"#f59e0b", // amber
	"#ef4444", // red
	"#8b5cf6", // violet
	"#06b6d4", // cyan
	"#ec4899", // pink
	"#84cc16", // lime
}

// repeatOption is one choice in the event form's Repeats select. Value is the
// RRULE the choice writes ("" means no recurrence).
type repeatOption struct {
	Value string
	Label string
}

// repeatOptions are the recurrence choices the form offers. Values are the
// exact RRULEs the choices write ("" means no recurrence); an edit may also
// keep a richer authored rule, which repeatChoices surfaces as an extra option.
var repeatOptions = []repeatOption{
	{Value: "", Label: "does not repeat"},
	{Value: "FREQ=DAILY", Label: "daily"},
	{Value: "FREQ=WEEKLY", Label: "weekly"},
	{Value: "FREQ=MONTHLY", Label: "monthly"},
	{Value: "FREQ=YEARLY", Label: "yearly"},
}

// rruleDayNames maps an RRULE BYDAY code to its short human name for the
// recurrence select's label.
var rruleDayNames = map[string]string{
	"MO": "Mon", "TU": "Tue", "WE": "Wed", "TH": "Thu",
	"FR": "Fri", "SA": "Sat", "SU": "Sun",
}

// repeatLabel names an authored RRULE for the recurrence select, covering the
// common FREQ/BYDAY/COUNT/UNTIL shapes and falling back to the raw rule. It is
// display-only: the option's value is always the exact rule, so a richer rule
// round-trips unchanged.
func repeatLabel(rule string) string {
	var freq, byday, count, until string
	for part := range strings.SplitSeq(rule, ";") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.ToUpper(key) {
		case "FREQ":
			freq = strings.ToLower(value)
		case "BYDAY":
			byday = value
		case "COUNT":
			count = value
		case "UNTIL":
			until = value
		}
	}
	label := freq
	if label == "" {
		label = rule
	}
	if byday != "" {
		var days []string
		for day := range strings.SplitSeq(byday, ",") {
			if name, ok := rruleDayNames[strings.ToUpper(day)]; ok {
				days = append(days, name)
			} else {
				days = append(days, day)
			}
		}
		label += " on " + strings.Join(days, ", ")
	}
	if count != "" {
		label += " (" + count + " times)"
	}
	if until != "" {
		label += " until " + until
	}
	return label
}

// repeatChoices is the form's Recurrence select: the offered options plus, when
// editing, the event's authored rule as a selected option. Rendering the
// authored rule keeps an imported or richer RRULE (COUNT/UNTIL/BYDAY) from
// being silently lost; its option value is the exact rule, so it round-trips.
func repeatChoices(authored string) []repeatOption {
	if authored == "" || slices.ContainsFunc(repeatOptions, func(o repeatOption) bool { return o.Value == authored }) {
		return repeatOptions
	}
	return append(slices.Clone(repeatOptions), repeatOption{Value: authored, Label: repeatLabel(authored) + " (current)"})
}

// repeatAllowed reports whether a submitted repeats value may be written. An
// empty value clears the recurrence; an edit may keep the event's authored
// rule (which repeatChoices surfaces as an option); everything else must be one
// of the form's offers. RRULE is written raw, so this allowlist is what keeps
// arbitrary text, including CR/LF, out of the stored resource.
func repeatAllowed(value, authored string) bool {
	if value == "" || value == authored {
		return true
	}
	return slices.ContainsFunc(repeatOptions, func(o repeatOption) bool { return o.Value == value })
}

// calendarLegend is one calendar's row in the agenda legend.
type calendarLegend struct {
	Path    string
	Name    string
	Color   string
	Visible bool
}

// agendaEvent is one occurrence as the agenda list renders it.
type agendaEvent struct {
	TimeLabel string
	Title     string
	Location  string
	Color     string
	Recurring bool
	EditURL   string
}

// agendaDay is one day's group of occurrences. key is the day's midnight in the
// location the day was computed in; it is unexported because it is only used to
// group and sort, never rendered.
type agendaDay struct {
	key    time.Time
	Label  string
	Events []agendaEvent
}

// agendaEntry is one occurrence paired with the day it sorts and groups under.
type agendaEntry struct {
	day   time.Time
	start time.Time
	view  agendaEvent
}

// The scope of an edit or delete on a recurring event: one instance or the
// whole series. "This and future" is out (ticket 04: Radicale has no
// THISANDFUTURE).
const (
	scopeOccurrence = "occurrence"
	scopeSeries     = "series"
)

// eventForm is the create/edit form's values, echoed back on a rejected
// submission so nothing typed is lost.
type eventForm struct {
	Path     string // CalDAV resource path; empty for a new event
	UID      string
	Calendar string // CalDAV collection path
	Title    string
	AllDay   bool
	From     string // "2006-01-02T15:04", or "2006-01-02" for an all-day event
	To       string
	Repeats  string // an RRULE, or "" for no recurrence
	Timezone string
	Location string
	Notes    string

	// Recurring reports whether the edited event has a series, which is what
	// opens the scope prompt. RecurrenceID is the original start of the
	// instance the form was opened on; Scope is which instances an edit or
	// delete applies to (scopeOccurrence or scopeSeries).
	Recurring    bool
	RecurrenceID string
	Scope        string

	// repeatsSet records whether the submitted form carried a repeats field
	// at all, so an edit that omits it keeps the authored rule instead of
	// clearing it.
	repeatsSet bool
}

// agendaPage is the calendar view model, shared by the agenda page and the
// event form.
type agendaPage struct {
	CSRFToken   string
	WindowLabel string
	Days        []agendaDay
	Calendars   []calendarLegend

	// Form holds the event being created or edited; FormOpen shows it.
	Form     eventForm
	FormOpen bool

	Timezones []string
	Repeats   []repeatOption

	// Error is a load or persistence failure; Warning reports events that could
	// not be parsed and were skipped (ticket 08's Parse contract) without
	// blanking the view.
	Error       string
	Warning     string
	Notice      string
	Unavailable bool
}

// OccurrenceScopeSelected and SeriesScopeSelected mark the edit form's scope
// options. They are template helpers so the scope select needs no quoted
// template action inline in the tag.
func (p agendaPage) OccurrenceScopeSelected() bool { return p.Form.Scope == scopeOccurrence }
func (p agendaPage) SeriesScopeSelected() bool     { return p.Form.Scope != scopeOccurrence }

// handleCalendar renders the agenda for the default window.
func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
	s.renderCalendar(w, r, page)
}

// handleCalendarNew renders the agenda with an empty event form.
func (s *Server) handleCalendarNew(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, true)
	s.renderCalendar(w, r, page)
}

// handleCalendarEvent loads one event into the form and renders the agenda with
// that form filled in.
func (s *Server) handleCalendarEvent(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	form := eventForm{
		Path:         r.URL.Query().Get("path"),
		Calendar:     r.URL.Query().Get("calendar"),
		Timezone:     defaultTimezone(user),
		RecurrenceID: strings.TrimSpace(r.URL.Query().Get("recurrence_id")),
	}
	page := s.calendarView(r.Context(), user, form, true)
	if page.Unavailable || page.Error != "" {
		s.renderCalendar(w, r, page)
		return
	}
	actions, ok := s.calendarActions(user)
	if !ok {
		page.Error = "The calendar is unavailable."
		s.renderCalendar(w, r, page)
		return
	}
	object, err := actions.GetObject(r.Context(), form.Path)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "calendar: load event",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "That event could not be loaded."
		s.renderCalendar(w, r, page)
		return
	}
	name := calendarNameForPath(page.Calendars, form.Calendar)
	events, parseErr := calendar.ParseCalendar(object.Data, name)
	if parseErr != nil {
		page.Warning = "Some events could not be read and are hidden."
	}
	master, ok := masterEvent(events)
	if !ok {
		page.Error = "That event could not be loaded."
		s.renderCalendar(w, r, page)
		return
	}
	page.Form = eventFormFromEvent(form, master)
	page.Form.Recurring = master.RRule != "" || len(master.RDates) > 0
	page.Form.Scope = scopeSeries
	if page.Form.Recurring && form.RecurrenceID != "" {
		original, err := parseRecurrenceID(form.RecurrenceID, master.AllDay, master.Start.Location())
		if err != nil || original.IsZero() {
			page.Error = "That occurrence could not be loaded."
			s.renderCalendar(w, r, page)
			return
		}
		page.Form = eventFormFromEvent(page.Form, occurrenceEvent(master, events, original))
		page.Form.Recurring = true
		page.Form.Scope = scopeOccurrence
		page.Form.RecurrenceID = form.RecurrenceID
		// The instance carries the series' rule, not an override's (empty) one,
		// so switching the scope to the series edits the master's authored rule.
		page.Form.Repeats = master.RRule
	}
	page.Repeats = repeatChoices(page.Form.Repeats)
	page.Notice = ""
	s.renderCalendar(w, r, page)
}

// handleCalendarSave creates a new event or updates the one named by the form's
// path, then re-renders the agenda so the list and form agree.
func (s *Server) handleCalendarSave(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	form := eventFormFromRequest(r)
	page := s.calendarView(r.Context(), user, form, true)
	if page.Unavailable {
		s.renderCalendar(w, r, page)
		return
	}
	actions, ok := s.calendarActions(user)
	if !ok {
		page.Error = "The calendar is unavailable."
		s.renderCalendar(w, r, page)
		return
	}
	if err := s.saveEvent(r.Context(), user, actions, form, page.Calendars); err != nil {
		page.Error = err.Error()
		s.renderCalendar(w, r, page)
		return
	}
	// Rebuild the agenda after the write so the rendered list reflects the
	// mutation; the pre-built page above is only the validation/error echo.
	saved := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
	saved.Notice = "Event saved."
	s.renderCalendar(w, r, saved)
}

// handleCalendarDelete removes the event named by the form's path.
func (s *Server) handleCalendarDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, true)
	if page.Unavailable {
		s.renderCalendar(w, r, page)
		return
	}
	path := strings.TrimSpace(r.FormValue("path"))
	scope := strings.TrimSpace(r.FormValue("scope"))
	recurrenceValue := strings.TrimSpace(r.FormValue("recurrence_id"))
	if path == "" {
		page.Error = "No event was selected."
		s.renderCalendar(w, r, page)
		return
	}
	actions, ok := s.calendarActions(user)
	if !ok {
		page.Error = "The calendar is unavailable."
		s.renderCalendar(w, r, page)
		return
	}
	// A recurring event must state which instances the delete applies to. An
	// empty or unrecognised scope is an error rather than a silent fallback to
	// removing the whole series, which is the broader action (ticket 11 folds in
	// the ticket-10 review note). The resource is loaded first so recurrence is
	// judged from the stored event, not a client-supplied marker.
	object, err := actions.GetObject(r.Context(), path)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "calendar: load event for delete",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "That event could not be deleted. Please try again."
		s.renderCalendar(w, r, page)
		return
	}
	events, parseErr := calendar.ParseCalendar(object.Data, "")
	if parseErr != nil {
		s.logger.WarnContext(r.Context(), "calendar: parsing event for delete",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", parseErr)
	}
	master, ok := masterEvent(events)
	if !ok {
		page.Error = "That event could not be deleted. Please try again."
		s.renderCalendar(w, r, page)
		return
	}
	if recurringEvent(master) && scope != scopeOccurrence && scope != scopeSeries {
		page.Error = "Choose whether to delete this occurrence or the whole series."
		s.renderCalendar(w, r, page)
		return
	}
	if scope == scopeOccurrence {
		if recurrenceValue == "" {
			page.Error = "Choose which occurrence to delete."
			s.renderCalendar(w, r, page)
			return
		}
		if err := s.cancelOccurrence(r.Context(), user, actions, path, master, events, recurrenceValue); err != nil {
			s.logger.ErrorContext(r.Context(), "calendar: cancel occurrence",
				"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
			page.Error = "The event could not be deleted. Please try again."
			s.renderCalendar(w, r, page)
			return
		}
	} else if err := actions.DeleteObject(r.Context(), path); err != nil {
		s.logger.ErrorContext(r.Context(), "calendar: delete event",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "The event could not be deleted. Please try again."
		s.renderCalendar(w, r, page)
		return
	}
	// Rebuild the agenda after the write so the deleted event is gone from the
	// rendered list; the pre-built page above is only the validation/error echo.
	deleted := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
	deleted.Notice = "Event deleted."
	s.renderCalendar(w, r, deleted)
}

// handleCalendarVisibility persists a legend toggle: it records the calendar's
// colour and whether its events are hidden, then re-renders the agenda.
func (s *Server) handleCalendarVisibility(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	if _, ok := s.calendarStore(user); !ok {
		page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
		s.renderCalendar(w, r, page)
		return
	}
	path := strings.TrimSpace(r.FormValue("calendar_path"))
	if path == "" || s.calendarPrefs == nil {
		page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
		page.Error = "Calendar preferences could not be saved."
		s.renderCalendar(w, r, page)
		return
	}
	pref := store.CalendarPref{
		CalendarPath: path,
		Color:        strings.TrimSpace(r.FormValue("color")),
		Visible:      r.FormValue("visible") == "1",
	}
	if err := s.mergeCalendarPref(r.Context(), user.ID, pref); err != nil {
		s.logger.ErrorContext(r.Context(), "calendar: save visibility",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
		page.Error = "Calendar preferences could not be saved."
		s.renderCalendar(w, r, page)
		return
	}
	s.renderCalendar(w, r, s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false))
}

// calendarView builds the agenda: it loads the calendars, the user's
// preferences, and every visible calendar's events over the window, expands
// recurrences, and groups the occurrences by day.
func (s *Server) calendarView(ctx context.Context, user *AuthUser, form eventForm, formOpen bool) agendaPage {
	viewer := user.Location
	if viewer == nil {
		viewer = time.UTC
	}
	page := agendaPage{
		CSRFToken:   user.CSRFToken,
		WindowLabel: "Next 30 days",
		Form:        form,
		FormOpen:    formOpen,
		Timezones:   commonTimezones,
		Repeats:     repeatChoices(form.Repeats),
	}
	calStore, ok := s.calendarStore(user)
	if !ok {
		page.Unavailable = true
		page.Error = "The calendar is unavailable."
		return page
	}
	calendars, err := calStore.ListCalendars(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: list calendars",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		page.Error = "Calendars could not be loaded. Please try again."
		return page
	}
	prefs := s.calendarPrefsByPath(ctx, user.ID)
	legend, colors := legendFor(calendars, prefs)
	page.Calendars = legend
	if page.Form.Calendar == "" && len(calendars) > 0 {
		page.Form.Calendar = calendars[0].Path
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, viewer)
	from, to := today, today.AddDate(0, 0, agendaWindowDays)

	var entries []agendaEntry
	warned := false
	for i, cal := range calendars {
		if !visible(prefs, cal.Path) {
			continue
		}
		objects, err := calStore.QueryObjects(ctx, cal.Path, from, to)
		if err != nil {
			s.logger.ErrorContext(ctx, "calendar: query objects",
				"request_id", RequestID(ctx), "user", user.Username, "calendar", cal.Path, "error", err)
			page.Error = "Some calendars could not be loaded. Please try again."
			continue
		}
		for _, object := range objects {
			// Ticket 08's Parse contract: use the events even when err != nil,
			// surfacing the failure as a warning rather than blanking the view.
			events, parseErr := calendar.ParseCalendar(object.Data, cal.Name)
			if parseErr != nil {
				warned = true
			}
			if len(events) == 0 {
				continue
			}
			occurrences, expandErr := calendar.Expand(events, from, to, viewer)
			if expandErr != nil {
				s.logger.ErrorContext(ctx, "calendar: expand recurrence",
					"request_id", RequestID(ctx), "user", user.Username, "object", object.Path, "error", expandErr)
				warned = true
				continue
			}
			editURL := "/calendar/event?path=" + url.QueryEscape(object.Path) + "&calendar=" + url.QueryEscape(cal.Path)
			for _, occurrence := range occurrences {
				day := occurrenceDay(occurrence, viewer)
				occurrenceURL := editURL
				if !occurrence.RecurrenceID.IsZero() {
					occurrenceURL += "&recurrence_id=" + url.QueryEscape(formatRecurrenceID(occurrence.RecurrenceID, occurrence.AllDay))
				}
				entries = append(entries, agendaEntry{
					day:   day,
					start: occurrence.Start,
					view: agendaEvent{
						TimeLabel: timeLabel(occurrence),
						Title:     occurrenceTitle(occurrence),
						Location:  occurrence.Location,
						Color:     colors[i],
						Recurring: !occurrence.RecurrenceID.IsZero(),
						EditURL:   occurrenceURL,
					},
				})
			}
		}
	}
	page.Days = groupDays(entries, today)
	if warned {
		page.Warning = "Some events could not be read and are hidden."
	}
	return page
}

// saveEvent validates form and writes it as an event. Creating picks a fresh
// UID and derives the resource path. Editing scope "occurrence" writes a
// RECURRENCE-ID override for one instance and leaves the master (and its rule)
// intact; scope "series" replaces the master VEVENT and keeps its overrides.
func (s *Server) saveEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, calendars []calendarLegend) error {
	name := calendarNameForPath(calendars, form.Calendar)
	if name == "" {
		return fmt.Errorf("Choose a calendar.")
	}
	if strings.TrimSpace(form.Title) == "" {
		return fmt.Errorf("Add a title.")
	}
	location, err := calendar.ResolveTimezone(form.Timezone)
	if err != nil {
		return fmt.Errorf("That timezone is not a known IANA location.")
	}
	start, end, err := parseFormWindow(form, location)
	if err != nil {
		return err
	}
	if form.Path == "" {
		return s.createEvent(ctx, user, actions, form, name, start, end)
	}
	return s.updateEvent(ctx, user, actions, form, name, start, end)
}

// createEvent writes a new resource holding a single master VEVENT.
func (s *Server) createEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, start, end time.Time) error {
	if !repeatAllowed(form.Repeats, "") {
		return fmt.Errorf("Choose a valid repeat option.")
	}
	uid := newCalendarUID()
	path := strings.TrimSuffix(form.Calendar, "/") + "/" + url.PathEscape(uid) + ".ics"
	event := eventFromForm(form, name, uid, start, end, form.Repeats)
	return s.putEvents(ctx, user, actions, path, []calendar.Event{event})
}

// updateEvent loads the resource's master and applies the edit according to the
// form's scope.
func (s *Server) updateEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, start, end time.Time) error {
	object, err := actions.GetObject(ctx, form.Path)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load event for update",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return fmt.Errorf("The event could not be saved. Please try again.")
	}
	existing, parseErr := calendar.ParseCalendar(object.Data, name)
	if parseErr != nil {
		s.logger.WarnContext(ctx, "calendar: parsing event for update",
			"request_id", RequestID(ctx), "user", user.Username, "error", parseErr)
	}
	master, ok := masterEvent(existing)
	if !ok {
		return fmt.Errorf("That event could not be saved. Please try again.")
	}
	uid := form.UID
	if uid == "" {
		uid = master.UID
	}
	// A recurring event must state which instances the edit applies to. An
	// empty or unrecognised scope is an error rather than a silent fallback to
	// rewriting the whole series, which is the broader action (ticket 11 folds
	// in the ticket-10 review note).
	if recurringEvent(master) && form.Scope != scopeOccurrence && form.Scope != scopeSeries {
		return fmt.Errorf("Choose whether to change this occurrence or the whole series.")
	}
	if form.Scope == scopeOccurrence {
		return s.saveOccurrence(ctx, user, actions, form, name, master, existing, uid, start, end)
	}

	// Whole-series edit. A form that did not submit a recurrence field at all
	// keeps the master's authored rule rather than silently clearing it, so an
	// unrelated edit cannot drop a COUNT/UNTIL/BYDAY series.
	repeat := form.Repeats
	if !form.repeatsSet {
		repeat = master.RRule
	}
	if !repeatAllowed(repeat, master.RRule) {
		return fmt.Errorf("Choose a valid repeat option.")
	}
	// Apply the form's fields onto the parsed master rather than rebuilding it:
	// the form models only the fields set below, so authored EXDATE/RDATE/STATUS
	// and unmodelled properties such as ORGANIZER survive through the master's
	// retained source component. Rebuilding silently dropped them.
	event := master
	event.UID = uid
	event.Summary = strings.TrimSpace(form.Title)
	event.Description = strings.TrimSpace(form.Notes)
	event.Location = strings.TrimSpace(form.Location)
	event.Start = start
	event.End = end
	event.AllDay = form.AllDay
	event.Calendar = name
	event.TZID = form.Timezone
	event.RRule = repeat
	events := append(replaceMaster(existing, uid), event)
	return s.putEvents(ctx, user, actions, form.Path, events)
}

// saveOccurrence writes a RECURRENCE-ID override for the instance the form was
// opened on, leaving the master's rule and every other instance untouched.
func (s *Server) saveOccurrence(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, master calendar.Event, existing []calendar.Event, uid string, start, end time.Time) error {
	original, err := parseRecurrenceID(form.RecurrenceID, master.AllDay, master.Start.Location())
	if err != nil || original.IsZero() {
		return fmt.Errorf("Choose which occurrence to change.")
	}
	override := eventFromForm(form, name, uid, start, end, "")
	override.RecurrenceID = original
	events := append(replaceOverride(existing, uid, original), override)
	return s.putEvents(ctx, user, actions, form.Path, events)
}

// cancelOccurrence writes a STATUS:CANCELLED override for one instance of a
// series, leaving the master and every other instance intact. The caller
// passes the already-loaded resource (its master and every other event) so a
// delete only fetches the object once. A cancelled override is dropped from
// expansion, so the instance disappears from the agenda while the resource
// stays.
func (s *Server) cancelOccurrence(ctx context.Context, user *AuthUser, actions CalendarActions, path string, master calendar.Event, events []calendar.Event, recurrenceValue string) error {
	original, err := parseRecurrenceID(recurrenceValue, master.AllDay, master.Start.Location())
	if err != nil {
		return fmt.Errorf("calendar: recurrence id %q: %w", recurrenceValue, err)
	}
	if original.IsZero() {
		return fmt.Errorf("calendar: empty recurrence id")
	}
	duration := master.End.Sub(master.Start)
	cancelled := calendar.Event{
		UID:          master.UID,
		Summary:      master.Summary,
		Description:  master.Description,
		Location:     master.Location,
		Calendar:     master.Calendar,
		AllDay:       master.AllDay,
		TZID:         master.TZID,
		Start:        original,
		End:          original.Add(duration),
		RecurrenceID: original,
		Status:       ical.EventCancelled,
	}
	events = append(replaceOverride(events, master.UID, original), cancelled)
	return s.putEvents(ctx, user, actions, path, events)
}

// eventFromForm builds one VEVENT from the submitted form values.
func eventFromForm(form eventForm, name, uid string, start, end time.Time, repeat string) calendar.Event {
	return calendar.Event{
		UID:         uid,
		Summary:     strings.TrimSpace(form.Title),
		Description: strings.TrimSpace(form.Notes),
		Location:    strings.TrimSpace(form.Location),
		Start:       start,
		End:         end,
		AllDay:      form.AllDay,
		Calendar:    name,
		TZID:        form.Timezone,
		RRule:       repeat,
	}
}

// putEvents encodes events and writes them to path as one iCalendar resource.
func (s *Server) putEvents(ctx context.Context, user *AuthUser, actions CalendarActions, path string, events []calendar.Event) error {
	cal, err := encodeCalendar(events)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: encode event",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return fmt.Errorf("The event could not be saved. Please try again.")
	}
	if _, err := actions.PutObject(ctx, path, cal); err != nil {
		s.logger.ErrorContext(ctx, "calendar: put event",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return fmt.Errorf("The event could not be saved. Please try again.")
	}
	return nil
}

// calendarStore resolves the user's calendar store, or reports false when no
// factory is configured.
func (s *Server) calendarStore(user *AuthUser) (CalendarStore, bool) {
	if s.calendar == nil {
		return nil, false
	}
	return s.calendar.ForUser(user.Username, user.Password), true
}

// calendarActions resolves the user's calendar write seam.
func (s *Server) calendarActions(user *AuthUser) (CalendarActions, bool) {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return nil, false
	}
	return calStore, true
}

// calendarPrefsByPath loads the user's calendar preferences keyed by collection
// path. A missing store or a load failure yields no preferences, so the agenda
// degrades to the defaults instead of failing.
func (s *Server) calendarPrefsByPath(ctx context.Context, userID int64) map[string]store.CalendarPref {
	if s.calendarPrefs == nil {
		return nil
	}
	prefs, err := s.calendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load preferences",
			"request_id", RequestID(ctx), "error", err)
		return nil
	}
	byPath := make(map[string]store.CalendarPref, len(prefs))
	for _, p := range prefs {
		byPath[p.CalendarPath] = p
	}
	return byPath
}

// mergeCalendarPref upserts one preference and saves the full set, since the
// store replaces every row for the user.
func (s *Server) mergeCalendarPref(ctx context.Context, userID int64, pref store.CalendarPref) error {
	existing, err := s.calendarPrefs.GetCalendarPrefs(ctx, userID)
	if err != nil {
		return err
	}
	merged := make([]store.CalendarPref, 0, len(existing)+1)
	replaced := false
	for _, p := range existing {
		if p.CalendarPath == pref.CalendarPath {
			merged = append(merged, pref)
			replaced = true
			continue
		}
		merged = append(merged, p)
	}
	if !replaced {
		merged = append(merged, pref)
	}
	return s.calendarPrefs.SaveCalendarPrefs(ctx, userID, merged)
}

// renderCalendar renders the calendar template, logging a render failure rather
// than emitting a half-written response.
func (s *Server) renderCalendar(w http.ResponseWriter, r *http.Request, page agendaPage) {
	if err := s.render.Render(w, r, "calendar", page); err != nil {
		s.logger.ErrorContext(r.Context(), "render calendar",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// legendFor builds the legend rows and the per-calendar colours the agenda
// draws with, applying the user's saved colour and visibility over the
// deterministic palette.
func legendFor(calendars []calendar.Calendar, prefs map[string]store.CalendarPref) ([]calendarLegend, []string) {
	legend := make([]calendarLegend, 0, len(calendars))
	colors := make([]string, 0, len(calendars))
	for i, cal := range calendars {
		color := paletteColor(i)
		visible := true
		if pref, ok := prefs[cal.Path]; ok {
			if pref.Color != "" {
				color = pref.Color
			}
			visible = pref.Visible
		}
		legend = append(legend, calendarLegend{
			Path:    cal.Path,
			Name:    displayCalendarName(cal, i),
			Color:   color,
			Visible: visible,
		})
		colors = append(colors, color)
	}
	return legend, colors
}

// visible reports whether a calendar's events are shown. A calendar with no
// saved preference is visible.
func visible(prefs map[string]store.CalendarPref, path string) bool {
	pref, ok := prefs[path]
	if !ok {
		return true
	}
	return pref.Visible
}

// paletteColor returns the deterministic colour for the calendar at index i.
func paletteColor(i int) string {
	return calendarPalette[i%len(calendarPalette)]
}

// displayCalendarName is a calendar's display name, falling back to the last
// path segment (then a generic label) so a legend row is never blank.
func displayCalendarName(cal calendar.Calendar, index int) string {
	if strings.TrimSpace(cal.Name) != "" {
		return cal.Name
	}
	if segment := lastPathSegment(cal.Path); segment != "" {
		return segment
	}
	return fmt.Sprintf("Calendar %d", index+1)
}

// lastPathSegment returns the final non-empty path segment of a collection
// path.
func lastPathSegment(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	if i := strings.LastIndex(trimmed, "/"); i >= 0 {
		return trimmed[i+1:]
	}
	return trimmed
}

// calendarNameForPath maps a collection path to its discovered display name.
func calendarNameForPath(calendars []calendarLegend, path string) string {
	for _, cal := range calendars {
		if cal.Path == path {
			return cal.Name
		}
	}
	return ""
}

func occurrenceTitle(occurrence calendar.Occurrence) string {
	if strings.TrimSpace(occurrence.Summary) == "" {
		return "(no title)"
	}
	return occurrence.Summary
}

// timeLabel renders an occurrence's time for the agenda row: "All day" for an
// all-day event, "HH:MM–HH:MM" for a timed one, or a single time when the event
// has no positive duration.
func timeLabel(occurrence calendar.Occurrence) string {
	if occurrence.AllDay {
		return "All day"
	}
	start := occurrence.Start.Format("15:04")
	if occurrence.End.IsZero() || !occurrence.End.After(occurrence.Start) {
		return start
	}
	return start + "–" + occurrence.End.Format("15:04")
}

// occurrenceDay is the midnight of the day an occurrence groups under. Timed
// events use the viewer's location; all-day events keep their authored date so
// the day does not shift across a timezone boundary.
func occurrenceDay(occurrence calendar.Occurrence, viewer *time.Location) time.Time {
	t := occurrence.Start
	if !occurrence.AllDay {
		t = t.In(viewer)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// groupDays sorts entries by day and start and groups them into the agenda's
// day sections.
func groupDays(entries []agendaEntry, today time.Time) []agendaDay {
	slices.SortStableFunc(entries, func(a, b agendaEntry) int {
		if !a.day.Equal(b.day) {
			return a.day.Compare(b.day)
		}
		return a.start.Compare(b.start)
	})
	var days []agendaDay
	for _, entry := range entries {
		if len(days) == 0 || !days[len(days)-1].key.Equal(entry.day) {
			days = append(days, agendaDay{key: entry.day, Label: dayLabel(entry.day, today)})
		}
		days[len(days)-1].Events = append(days[len(days)-1].Events, entry.view)
	}
	return days
}

// dayLabel names a day section, prefixing "Today"/"Tomorrow" when it matches.
func dayLabel(day, today time.Time) string {
	label := day.Format("Mon 2 Jan")
	switch {
	case sameDate(day, today):
		return "Today, " + label
	case sameDate(day, today.AddDate(0, 0, 1)):
		return "Tomorrow, " + label
	}
	return label
}

// sameDate reports whether two times fall on the same calendar date, ignoring
// location.
func sameDate(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// defaultTimezone is the location name the event form starts with: the user's
// saved timezone, or UTC.
func defaultTimezone(user *AuthUser) string {
	name := locationName(user.Location)
	if name == "" {
		return "UTC"
	}
	return name
}

// eventFormFromRequest echoes the submitted event form for re-rendering.
func eventFormFromRequest(r *http.Request) eventForm {
	_, repeatsSet := r.Form["repeats"]
	return eventForm{
		Path:         strings.TrimSpace(r.FormValue("path")),
		UID:          strings.TrimSpace(r.FormValue("uid")),
		Calendar:     strings.TrimSpace(r.FormValue("calendar")),
		Title:        strings.TrimSpace(r.FormValue("title")),
		AllDay:       r.FormValue("all_day") == "1",
		From:         strings.TrimSpace(r.FormValue("from")),
		To:           strings.TrimSpace(r.FormValue("to")),
		Repeats:      strings.TrimSpace(r.FormValue("repeats")),
		Timezone:     strings.TrimSpace(r.FormValue("timezone")),
		Location:     strings.TrimSpace(r.FormValue("location")),
		Notes:        strings.TrimSpace(r.FormValue("notes")),
		Recurring:    r.FormValue("recurring") == "1",
		RecurrenceID: strings.TrimSpace(r.FormValue("recurrence_id")),
		Scope:        strings.TrimSpace(r.FormValue("scope")),
		repeatsSet:   repeatsSet,
	}
}

// eventFormFromEvent fills the edit form from a stored event.
func eventFormFromEvent(form eventForm, event calendar.Event) eventForm {
	form.UID = event.UID
	form.Title = event.Summary
	form.AllDay = event.AllDay
	form.Location = event.Location
	form.Notes = event.Description
	form.Repeats = event.RRule
	if event.TZID != "" {
		form.Timezone = event.TZID
	}
	if event.AllDay {
		form.From = event.Start.Format("2006-01-02")
		form.To = event.End.Format("2006-01-02")
		return form
	}
	form.From = event.Start.Format("2006-01-02T15:04")
	form.To = event.End.Format("2006-01-02T15:04")
	return form
}

// recurringEvent reports whether an event is the master of a series: it
// carries an RRULE or at least one RDATE, which is what the scope prompt keys
// off.
func recurringEvent(event calendar.Event) bool {
	return event.RRule != "" || len(event.RDates) > 0
}

// masterEvent returns a resource's master VEVENT (the one with no
// RECURRENCE-ID), which is what the edit form edits. A resource with only
// overrides yields the first event.
func masterEvent(events []calendar.Event) (calendar.Event, bool) {
	for _, event := range events {
		if event.RecurrenceID.IsZero() {
			return event, true
		}
	}
	if len(events) > 0 {
		return events[0], true
	}
	return calendar.Event{}, false
}

// replaceMaster drops the master with the given UID from a resource's events,
// keeping its overrides; the edited event is appended by the caller.
func replaceMaster(events []calendar.Event, uid string) []calendar.Event {
	out := make([]calendar.Event, 0, len(events))
	for _, event := range events {
		if event.RecurrenceID.IsZero() && (uid == "" || event.UID == uid) {
			continue
		}
		out = append(out, event)
	}
	return out
}

// replaceOverride drops any existing override for (uid, recurrenceID) so the
// caller's replacement can be appended.
func replaceOverride(events []calendar.Event, uid string, recurrenceID time.Time) []calendar.Event {
	out := make([]calendar.Event, 0, len(events)+1)
	for _, event := range events {
		if !event.RecurrenceID.IsZero() && event.UID == uid && event.RecurrenceID.Equal(recurrenceID) {
			continue
		}
		out = append(out, event)
	}
	return out
}

// occurrenceEvent returns the event the edit form should show for the instance
// whose original start is recurrenceID: a matching override when one exists,
// otherwise the master with that instance's times.
func occurrenceEvent(master calendar.Event, events []calendar.Event, recurrenceID time.Time) calendar.Event {
	for _, event := range events {
		if !event.RecurrenceID.IsZero() && event.UID == master.UID && event.RecurrenceID.Equal(recurrenceID) {
			return event
		}
	}
	duration := master.End.Sub(master.Start)
	master.Start = recurrenceID
	master.End = recurrenceID.Add(duration)
	master.RecurrenceID = recurrenceID
	return master
}

// The form carries an occurrence's original start as an iCalendar UTC/date
// stamp, which parseRecurrenceID resolves back to the authored location so the
// written RECURRENCE-ID matches the master's generated instance by instant.
const (
	recurrenceIDDateLayout = "20060102"
	recurrenceIDTimeLayout = "20060102T150405Z"
)

// formatRecurrenceID renders an occurrence's original start for the edit link.
func formatRecurrenceID(t time.Time, allDay bool) string {
	if allDay {
		return t.UTC().Format(recurrenceIDDateLayout)
	}
	return t.UTC().Format(recurrenceIDTimeLayout)
}

// parseRecurrenceID parses a value produced by formatRecurrenceID, resolving a
// timed value into loc (the master's authored location) so an encoded override
// carries the same TZID as the master. An empty value yields a zero time.
func parseRecurrenceID(value string, allDay bool, loc *time.Location) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if allDay {
		t, err := time.ParseInLocation(recurrenceIDDateLayout, value, time.UTC)
		if err != nil {
			return time.Time{}, fmt.Errorf("calendar: recurrence id %q: %w", value, err)
		}
		return t, nil
	}
	t, err := time.Parse(recurrenceIDTimeLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("calendar: recurrence id %q: %w", value, err)
	}
	if loc != nil {
		t = t.In(loc)
	}
	return t, nil
}

// dateOnly trims a trailing time from a value bound for a DATE parse. The
// form's all-day checkbox does not change the client-side input type, so a
// freshly rendered datetime-local value arrives carrying a time the DATE
// parser would otherwise reject (ticket 09 residual risk).
func dateOnly(value string) string {
	if i := strings.IndexByte(value, 'T'); i >= 0 {
		return value[:i]
	}
	return value
}

// parseFormWindow parses the form's from/to fields into the absolute instants
// to store. All-day events use date midnights in UTC; timed events are parsed
// in the chosen timezone.
func parseFormWindow(form eventForm, location *time.Location) (time.Time, time.Time, error) {
	if form.AllDay {
		start, err := time.ParseInLocation("2006-01-02", dateOnly(form.From), time.UTC)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("Enter a valid start date.")
		}
		end := start.AddDate(0, 0, 1)
		if form.To != "" {
			end, err = time.ParseInLocation("2006-01-02", dateOnly(form.To), time.UTC)
			if err != nil {
				return time.Time{}, time.Time{}, fmt.Errorf("Enter a valid end date.")
			}
		}
		if !end.After(start) {
			// The all-day toggle leaves a same-day datetime range; treat it as a
			// one-day event rather than rejecting the submission.
			if end.Equal(start) {
				end = start.AddDate(0, 0, 1)
			} else {
				return time.Time{}, time.Time{}, fmt.Errorf("The end must be after the start.")
			}
		}
		return start, end, nil
	}
	start, err := time.ParseInLocation("2006-01-02T15:04", form.From, location)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("Enter a valid start time.")
	}
	end, err := time.ParseInLocation("2006-01-02T15:04", form.To, location)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("Enter a valid end time.")
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, fmt.Errorf("The end must be after the start.")
	}
	return start, end, nil
}

// encodeCalendar serialises events into an iCalendar resource the CalDAV client
// can PUT. It goes through calendar.Encode so the store's serialiser is the one
// exercised, then decodes the result into the library type the store takes.
func encodeCalendar(events []calendar.Event) (*ical.Calendar, error) {
	data, err := calendar.Encode(events)
	if err != nil {
		return nil, err
	}
	cal, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		return nil, fmt.Errorf("calendar: decode encoded events: %w", err)
	}
	return cal, nil
}

// newCalendarUID returns a random event UID. A failure of crypto/rand falls
// back to a clock-derived UID so an event stays creatable.
func newCalendarUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("webmail-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:]) + "@webmail"
}
