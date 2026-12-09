package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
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
	SaveCalendarPref(ctx context.Context, userID int64, pref store.CalendarPref) error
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

// calendarColorPattern is the one shape a saved calendar colour may take: a full
// #rrggbb hex triple. The legend writes the value into the inline `--dot` custom
// property, and html/template rewrites a style value it cannot vouch for to
// ZgotmplZ, which paints nothing — so a stored colour that is not a hex triple
// has to be refused before it reaches the template, not discovered in the DOM.
var calendarColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// validCalendarColor reports whether colour is a value the legend can paint.
func validCalendarColor(color string) bool {
	return calendarColorPattern.MatchString(color)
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

// reminderHorizon is how far ahead the calendar page collects pending alarms
// for the open-tab notifier: the next 24 hours.
const reminderHorizon = 24 * time.Hour

// reminderView is one pending alarm the client-side scheduler reads: the fire
// time as RFC3339 and the reminder text. It is rendered as a hidden element's
// data attributes, never as script or user HTML.
type reminderView struct {
	At          string
	Title       string
	Description string

	// fireAt is the parsed fire time, used to order reminders. At is the rendered
	// RFC3339 string, which is not chronologically ordered across a viewer-side
	// UTC-offset change (DST), so sorting on it would be wrong.
	fireAt time.Time
}

// agendaDay is one day's group of occurrences. key is the day's midnight in the
// location the day was computed in; it is unexported because it is only used to
// group and sort, never rendered. The remaining fields are display metadata a
// grid cell (or a day heading) needs, filled in by decorateDays.
type agendaDay struct {
	key    time.Time
	Label  string
	Events []agendaEvent

	Date      string // YYYY-MM-DD
	Number    int    // day of the month
	Outside   bool   // a leading/trailing day in the month grid
	Today     bool
	CreateURL string // opens the create form for this day

	// The day and week views render an hour grid instead of the event list:
	// GridBlocks are the timed occurrences positioned in the day's column,
	// AllDay the all-day occurrences for the day's all-day band, Marks the
	// hour lines, and DayStartISO/DayEndISO the local-midnight window the
	// client's drag maths measures against. Filled by layoutGrid, so they are
	// empty for the agenda and month views.
	GridBlocks  []gridBlock
	AllDay      []agendaEvent
	Marks       []gridHourMark
	Weekday     string // short weekday name ("Mon") for the hour-grid header
	DayStartISO string
	DayEndISO   string
}

// monthCellEvents is how many of a day's events a wide month cell shows. The
// cell's pitch is 5rem, which leaves about 71px of content box once the 1px
// border and the padding ladder's first rung are out: the day-number line takes
// about 22px, one 0.8rem event row about 22px and the "+M more" line about 19px.
// One row and the count come to roughly 63px and fit with room to spare; a
// second row would put the cell near 85px and stretch its whole week row, which
// is the defect ticket 09 fixed. The wide grid's stylesheet hides the rows past
// this number and the phone gives them back, so the number is stated here once
// and the sheet's rule (`.calendar-event:nth-child(n+2)`) names its limit.
const monthCellEvents = 1

// HiddenEvents is how many of the day's events a wide month cell does not show:
// the cell renders monthCellEvents rows, so this is the rest. It counts the
// day's own event list rather than inferring a number from the cell's clip, so a
// clipped cell says how much it is hiding instead of being silently short. A day
// at or under the limit hides nothing. The phone lists every event, so its cells
// carry no count — the sheet drops the control below the one breakpoint.
func (d agendaDay) HiddenEvents() int { return max(len(d.Events)-monthCellEvents, 0) }

// MoreURL is where a month cell's "+M more" control leads: the day view
// anchored on this day, which lays out every event of the day rather than the
// month cell's one row.
func (d agendaDay) MoreURL() string { return calendarHref(viewDay, d.key) }

// agendaEntry is one occurrence paired with the day it sorts and groups under.
type agendaEntry struct {
	day    time.Time
	start  time.Time
	end    time.Time
	allDay bool
	view   agendaEvent

	// The remaining fields carry what a grid drag needs to reuse the edit
	// form's save path: the resource it writes back to and the form fields the
	// event contributes (its own timezone, and the invitees already stored, so
	// a time change still follows the ticket-07/08 invitation rules).
	path         string
	calendarPath string
	uid          string
	timezone     string
	recurrenceID string
	scope        string
	attendees    string
	organizer    string
}

// gridHourMark is one hour line on an hour grid's time axis: its local clock
// label and its position as a percentage of the day's real duration.
type gridHourMark struct {
	Label  string
	TopPct float64
}

// Top renders the mark's position as a CSS length for the template.
func (m gridHourMark) Top() string { return gridPercent(m.TopPct) }

// gridBlock is one timed occurrence placed in a day column: its absolute
// start/end (for a drag to persist), the vertical position and height as
// percentages of the day's real duration, and its horizontal split against
// other overlapping events. It embeds agendaEvent for the title, colour and
// edit link the block renders.
type gridBlock struct {
	agendaEvent

	Start, End       time.Time
	StartISO, EndISO string
	TopPct           float64
	HeightPct        float64
	LeftPct          float64
	WidthPct         float64

	// Persistence fields the drag handler posts back through /calendar/save.
	Path         string
	CalendarPath string
	UID          string
	Timezone     string
	RecurrenceID string
	Scope        string
	Attendees    string
	Organizer    string
}

// gridSnapMinutes is the increment a drag or a keyboard move/resize snaps to.
const gridSnapMinutes = 15

// gridPercent formats a position as a CSS percentage. The template actions are
// single values so html/template's style context and the app's CSS tooling both
// read a well-formed declaration.
func gridPercent(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64) + "%"
}

// Top, Height, Left and Width render the block's geometry as CSS lengths.
func (b gridBlock) Top() string    { return gridPercent(b.TopPct) }
func (b gridBlock) Height() string { return gridPercent(b.HeightPct) }
func (b gridBlock) Left() string   { return gridPercent(b.LeftPct) }
func (b gridBlock) Width() string  { return gridPercent(b.WidthPct) }

// shortEventMinutes is the duration under which a block is too short for the
// two lines its title and time occupy. Measured in the week grid, one line of
// the block's type is 14.4px with 3.2px of vertical padding: 45 minutes is the
// first duration whose box clears both lines, so anything shorter is marked
// for the one-line variant.
const shortEventMinutes = 45

// Short reports whether the occurrence is too brief to draw its title and time
// as two lines. The template sets the block's class from it rather than
// measuring the rendered box in script, so the variant is decided where the
// geometry is, and the block's accessible label still names the full time.
func (b gridBlock) Short() bool {
	return b.End.Sub(b.Start) < shortEventMinutes*time.Minute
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

	// Attendees is the raw comma/space-separated attendee addresses the form
	// submitted, and Organizer is the selected send-as identity address. They
	// apply only when attendeesSet is true, so an edit that omits the attendees
	// field keeps the event's authored organizer and attendees.
	Attendees string
	Organizer string

	// InviteRetry marks a form re-rendered when a message this event still owes
	// could not be delivered: either an invitation send failed, or a removal
	// CANCEL is still outstanding. A submission carrying it flushes the pending
	// CANCELs and resends the already-stored invitation with the stored SEQUENCE
	// instead of saving the event again, so the page renders a read-only retry
	// panel rather than the editable form. The page's error line names which
	// trigger fired. For a create the form also carries the written resource's
	// path, so the retry edits it rather than making a duplicate.
	InviteRetry bool

	// DeleteRetry marks the form re-rendered after a cancellation send failed:
	// the event still exists, so only the Delete control is offered and Save is
	// hidden — a Save would resend an invitation the user meant to cancel.
	DeleteRetry bool

	// OccurrenceRetry marks the read-only form re-rendered after an occurrence
	// delete left a removal CANCEL undelivered. It offers only a retry scoped to
	// that occurrence (scopeOccurrence), so flushing the CANCEL never deletes the
	// whole series the user did not ask to remove.
	OccurrenceRetry bool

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
	// attendeesSet records whether the submitted form carried an attendees
	// field at all, so an edit that omits it keeps the authored invitees
	// instead of clearing them.
	attendeesSet bool
}

// agendaPage is the calendar view model, shared by the agenda page and the
// event form.
type agendaPage struct {
	CSRFToken   string
	WindowLabel string
	Days        []agendaDay
	Calendars   []calendarLegend

	// View is the active view (agenda|day|week|month); Weeks holds the
	// week/month grid rows (empty for agenda and day). The navigation URLs are
	// htmx hx-get targets that carry view and date.
	View  string
	Weeks [][]agendaDay
	// Grid holds the day/week hour-grid columns (empty for agenda and month).
	// Each column carries its own hour marks, so the axis is built per column and
	// a column crossing a DST transition stays true to itself.
	Grid []agendaDay
	// AnchorDate is the view's anchor date as YYYY-MM-DD. The retry panels post
	// it so a retry re-renders the view it was submitted from — including the
	// month the user was looking at, which has no Grid to read a date from.
	AnchorDate string
	PrevURL    string
	TodayURL   string
	NextURL    string
	AgendaURL  string
	DayURL     string
	WeekURL    string
	MonthURL   string

	// Form holds the event being created or edited; FormOpen shows it.
	Form     eventForm
	FormOpen bool

	// Reminders are pending calendar alarms due within reminderHorizon,
	// rendered as a hidden list the client-side scheduler reads.
	Reminders []reminderView

	Timezones []string
	Repeats   []repeatOption

	// OrganizerOptions is the event form's Organizer select: the session
	// account plus each stored send-as identity.
	OrganizerOptions []identityOption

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

// AgendaCurrent and friends report whether a view's selector link is the active
// one, so the template renders the aria-current marker with an ordinary
// conditional action.
func (p agendaPage) AgendaCurrent() bool { return p.View == string(viewAgenda) }
func (p agendaPage) DayCurrent() bool    { return p.View == string(viewDay) }
func (p agendaPage) WeekCurrent() bool   { return p.View == string(viewWeek) }
func (p agendaPage) MonthCurrent() bool  { return p.View == string(viewMonth) }

// GridSingleDay reports whether the hour grid holds a single day column (the
// day view), which the template marks with the day heading.
func (p agendaPage) GridSingleDay() bool { return len(p.Grid) == 1 }

// handleCalendar renders the calendar for the requested view and anchor date.
func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	viewer := viewerLocation(user)
	view := parseCalendarView(r.URL.Query().Get("view"))
	anchor, _ := parseAnchorDate(r.URL.Query().Get("date"), viewer)
	page := s.calendarPage(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false, view, anchor)
	s.renderCalendar(w, r, page)
}

// handleCalendarNew renders the calendar with an empty event form. A date
// query parameter prefills the form for that day and keeps the current view.
func (s *Server) handleCalendarNew(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	viewer := viewerLocation(user)
	view := parseCalendarView(r.URL.Query().Get("view"))
	anchor, dated := parseAnchorDate(r.URL.Query().Get("date"), viewer)
	form := eventForm{Timezone: defaultTimezone(user)}
	if dated {
		// Prefill a one-hour slot on the clicked day so the new-event form has a
		// sensible starting point.
		form.From = anchor.Format(anchorLayout) + "T09:00"
		form.To = anchor.Format(anchorLayout) + "T10:00"
	}
	page := s.calendarPage(r.Context(), user, form, true, view, anchor)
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

// calendarChoices loads the calendar list and the user's visibility preferences
// and returns the legend, without loading a single event. A write handler
// validates the chosen calendar before it renders, and the chosen calendar needs
// only this list, so the validation costs no event-window query.
func (s *Server) calendarChoices(ctx context.Context, user *AuthUser) ([]calendarLegend, string) {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return nil, "The calendar is unavailable."
	}
	calendars, err := calStore.ListCalendars(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: list calendars",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return nil, "Calendars could not be loaded. Please try again."
	}
	legend, _ := legendFor(calendars, s.calendarPrefsByPath(ctx, user.ID))
	return legend, ""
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
	// A day/week grid drag posts the view and anchor it acted in, so the save
	// re-renders that hour grid; the edit form posts neither and re-renders the
	// agenda. An absent view is not the calendar's default view, so it is read
	// here rather than through parseCalendarView's fallback.
	gridView := viewAgenda
	if posted := strings.TrimSpace(r.FormValue("view")); posted != "" {
		gridView = parseCalendarView(posted)
	}
	gridAnchor, _ := parseAnchorDate(r.FormValue("date"), viewerLocation(user))
	buildPage := func(form eventForm, open bool) agendaPage {
		if gridView == viewAgenda {
			return s.calendarView(r.Context(), user, form, open)
		}
		return s.calendarPage(r.Context(), user, form, open, gridView, gridAnchor)
	}
	// fail renders the agenda with the submitted form open and msg as its
	// message. The page is built here instead of before validation, so a write
	// pays one event-window load rather than two.
	fail := func(form eventForm, msg string) {
		page := buildPage(form, true)
		page.Error = msg
		s.renderCalendar(w, r, page)
	}
	calendars, listErr := s.calendarChoices(r.Context(), user)
	if listErr != "" {
		fail(form, listErr)
		return
	}
	actions, ok := s.calendarActions(user)
	if !ok {
		fail(form, "The calendar is unavailable.")
		return
	}
	// A retry submission resends the invitation stored for the named resource
	// with the stored SEQUENCE and changes nothing else (design §6: a retry is
	// idempotent for the attendee and must not bump the revision).
	if form.InviteRetry {
		if err := s.resendStoredInvitation(r.Context(), user, actions, form); err != nil {
			fail(form, "The invitation email could not be sent. Please try again.")
			return
		}
		sent := buildPage(eventForm{Timezone: defaultTimezone(user)}, false)
		sent.Notice = "Invitation sent."
		setCalendarPushHeader(w, sent, viewerLocation(user))
		s.renderCalendar(w, r, sent)
		return
	}
	result, err := s.saveEvent(r.Context(), user, actions, form, calendars)
	if err != nil {
		if errors.Is(err, errInvitationSend) {
			// The resource was written before the send failed. Re-render the form
			// as an edit of it (path/uid set) carrying invite_retry, so resubmitting
			// resends the stored invitation rather than creating a duplicate.
			retry := form
			retry.Path = result.path
			retry.UID = result.uid
			retry.InviteRetry = true
			fail(retry, "The event was saved, but the invitation email could not be sent. Please try again.")
			return
		}
		fail(form, uerr.PageMessage(err))
		return
	}
	// Build the view after the write so the rendered grid reflects the mutation.
	saved := buildPage(eventForm{Timezone: defaultTimezone(user)}, false)
	if len(result.pending) > 0 {
		// An earlier save left a removal CANCEL undelivered and this save did not
		// flush it. Reporting a plain "Event saved." would rebuild a fresh form
		// with no invite_retry marker, leaving the owed CANCEL with no reachable
		// retry, so re-render the saved event as an edit carrying the same retry
		// affordance the send-failure path renders.
		saved.Form = form
		saved.Form.Path = result.path
		saved.Form.UID = result.uid
		saved.Form.InviteRetry = true
		saved.FormOpen = true
		saved.Error = "The event was saved, but a cancellation email is still owed. Please try again."
		s.renderCalendar(w, r, saved)
		return
	}
	saved.Notice = "Event saved."
	setCalendarPushHeader(w, saved, viewerLocation(user))
	s.renderCalendar(w, r, saved)
}

// calendarDeleteConfirmView is the render model for the calendar delete
// confirmation: which event would go, when it happens, the scope a recurring
// event must state, and the form it returns to on Cancel.
type calendarDeleteConfirmView struct {
	CSRFToken string
	Path      string
	Title     string
	When      string
	// Cancels reports that the event has attendees, who are notified with a
	// cancellation email by the delete the confirmation submits to.
	Cancels      bool
	Recurring    bool
	RecurrenceID string
	Scope        string
	CancelURL    string
}

// OccurrenceScopeSelected and SeriesScopeSelected mark the confirmation's scope
// options, the same way the edit form's do.
func (v calendarDeleteConfirmView) OccurrenceScopeSelected() bool {
	return v.Scope == scopeOccurrence
}

func (v calendarDeleteConfirmView) SeriesScopeSelected() bool { return v.Scope != scopeOccurrence }

// eventLocationValues is the query an event's edit form and its delete
// confirmation both carry: the resource, the calendar that names it, and the
// occurrence the form was opened on.
func eventLocationValues(path, calendarPath, recurrenceID string) url.Values {
	v := url.Values{}
	v.Set("path", path)
	if calendarPath != "" {
		v.Set("calendar", calendarPath)
	}
	if recurrenceID != "" {
		v.Set("recurrence_id", recurrenceID)
	}
	return v
}

// calendarDeleteConfirmURL is the GET confirmation endpoint for one event.
func calendarDeleteConfirmURL(path, calendarPath, recurrenceID string) string {
	return "/calendar/delete/confirm?" + eventLocationValues(path, calendarPath, recurrenceID).Encode()
}

// calendarEventURL is the edit form for one event, the confirmation's Cancel
// target, so cancelling restores the form the delete was started from.
func calendarEventURL(path, calendarPath, recurrenceID string) string {
	return "/calendar/event?" + eventLocationValues(path, calendarPath, recurrenceID).Encode()
}

// DeleteConfirmURL is the GET confirmation the event form's Delete control
// opens: the resource, the calendar that names it, and the occurrence the form
// was opened on. A recurring event's live scope select is deliberately not in
// the link, because a server-rendered link cannot follow it; the confirmation
// states the scope again so the destructive choice is explicit where it is made.
func (p agendaPage) DeleteConfirmURL() string {
	return calendarDeleteConfirmURL(p.Form.Path, p.Form.Calendar, p.Form.RecurrenceID)
}

// deleteWhenLabel names an event's date and time for the delete confirmation,
// so the object it identifies is recognisable at a glance.
func deleteWhenLabel(event calendar.Event) string {
	date := event.Start.Format("Mon 2 Jan 2006")
	if event.AllDay {
		return date + " (all day)"
	}
	return date + ", " + timeLabel(calendar.Occurrence{Start: event.Start, End: event.End})
}

// handleCalendarDeleteConfirm renders the delete confirmation for one event, so
// Delete asks before it removes it. It names the event, names the permanent
// effect, and states the occurrence-or-series scope a recurring event's delete
// must carry through to the POST. Nothing here writes.
func (s *Server) handleCalendarDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	query := r.URL.Query()
	path := strings.TrimSpace(query.Get("path"))
	calendarPath := strings.TrimSpace(query.Get("calendar"))
	recurrenceValue := strings.TrimSpace(query.Get("recurrence_id"))
	page := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
	if page.Unavailable {
		s.renderCalendar(w, r, page)
		return
	}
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
	object, err := actions.GetObject(r.Context(), path)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "calendar: load event for delete confirmation",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "That event could not be loaded."
		s.renderCalendar(w, r, page)
		return
	}
	events, parseErr := calendar.ParseCalendar(object.Data, "")
	if parseErr != nil {
		s.logger.WarnContext(r.Context(), "calendar: parsing event for delete confirmation",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", parseErr)
		page.Warning = "Some events could not be read and are hidden."
	}
	master, ok := masterEvent(events)
	if !ok {
		page.Error = "That event could not be loaded."
		s.renderCalendar(w, r, page)
		return
	}
	view := calendarDeleteConfirmView{
		CSRFToken:    user.CSRFToken,
		Path:         path,
		Title:        occurrenceTitle(calendar.Occurrence{Summary: master.Summary}),
		When:         deleteWhenLabel(master),
		Cancels:      len(master.Attendees) > 0,
		Recurring:    recurringEvent(master),
		RecurrenceID: recurrenceValue,
		Scope:        scopeSeries,
		CancelURL:    calendarEventURL(path, calendarPath, recurrenceValue),
	}
	if view.Recurring && recurrenceValue != "" {
		original, err := parseRecurrenceID(recurrenceValue, master.AllDay, master.Start.Location())
		if err != nil || original.IsZero() {
			page.Error = "That occurrence could not be loaded."
			s.renderCalendar(w, r, page)
			return
		}
		// The instance the form was opened on is what the confirmation names, so a
		// delete scoped to one occurrence shows that occurrence's time.
		view.When = deleteWhenLabel(occurrenceEvent(master, events, original))
		view.Scope = scopeOccurrence
	}
	if err := s.render.Render(w, r, "calendar-delete-confirm", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render calendar delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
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
	// buildPage renders the agenda with the form open. It is called on the paths
	// that render rather than before the write, so a delete that succeeds pays
	// one event-window load instead of two; the unavailable store answers without
	// loading a window either way.
	buildPage := func() agendaPage {
		return s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, true)
	}
	// fail renders the agenda with msg as its message, optionally replacing the
	// form the page echoes so a failed delete offers its retry.
	fail := func(form *eventForm, msg string) {
		page := buildPage()
		if form != nil {
			page.Form = *form
			page.FormOpen = true
		}
		page.Error = msg
		s.renderCalendar(w, r, page)
	}
	if _, ok := s.calendarStore(user); !ok {
		s.renderCalendar(w, r, buildPage())
		return
	}
	path := strings.TrimSpace(r.FormValue("path"))
	scope := strings.TrimSpace(r.FormValue("scope"))
	recurrenceValue := strings.TrimSpace(r.FormValue("recurrence_id"))
	if path == "" {
		fail(nil, "No event was selected.")
		return
	}
	actions, ok := s.calendarActions(user)
	if !ok {
		fail(nil, "The calendar is unavailable.")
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
		fail(nil, "That event could not be deleted. Please try again.")
		return
	}
	events, parseErr := calendar.ParseCalendar(object.Data, "")
	if parseErr != nil {
		s.logger.WarnContext(r.Context(), "calendar: parsing event for delete",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", parseErr)
	}
	master, ok := masterEvent(events)
	if !ok {
		fail(nil, "That event could not be deleted. Please try again.")
		return
	}
	if recurringEvent(master) && scope != scopeOccurrence && scope != scopeSeries {
		fail(nil, "Choose whether to delete this occurrence or the whole series.")
		return
	}
	if scope == scopeOccurrence {
		if recurrenceValue == "" {
			fail(nil, "Choose which occurrence to delete.")
			return
		}
		// Preserve any undelivered removal-CANCEL ledger this resource still owes
		// across the override write (the model rebuild drops the property).
		priorPending := calendar.PendingCancels(object.Data, master.UID)
		if err := s.cancelOccurrence(r.Context(), user, actions, path, master, events, recurrenceValue, priorPending, object.Data); err != nil {
			s.logger.ErrorContext(r.Context(), "calendar: cancel occurrence",
				"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
			fail(nil, "The event could not be deleted. Please try again.")
			return
		}
		// The override write preserved the resource's outstanding removal-CANCEL
		// ledger. Flush it now, so an undelivered CANCEL stays reachable without a
		// later whole-series delete; on failure re-render a retry scoped to this
		// occurrence, so retrying flushes the CANCEL without deleting the series.
		if len(priorPending) > 0 {
			if err := s.resendPendingCancels(r.Context(), user, actions, path, master, priorPending); err != nil {
				s.logger.ErrorContext(r.Context(), "calendar: send pending cancellation",
					"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
				retry := occurrenceDeleteRetryForm(path, user, master, recurrenceValue)
				fail(&retry, "The occurrence was deleted, but the cancellation email could not be sent. Please try again.")
				return
			}
		}
	} else {
		// Whole-series delete. A scheduled event notifies its attendees with
		// method=CANCEL before the resource is removed, so a send failure leaves
		// the event in place and the delete can be retried.
		//
		// A prior save may have left a removal CANCEL undelivered in the resource's
		// ledger; deleting the resource would destroy that debt, so flush the
		// ledger first (clearing each entry as it is delivered). A failure here
		// again leaves the event in place for a retry.
		if pending := calendar.PendingCancels(object.Data, master.UID); len(pending) > 0 {
			if err := s.resendPendingCancels(r.Context(), user, actions, path, master, pending); err != nil {
				s.logger.ErrorContext(r.Context(), "calendar: send pending cancellation",
					"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
				retry := deleteRetryForm(path, user, master)
				fail(&retry, "The event was not deleted because the cancellation email could not be sent. Please try again.")
				return
			}
		}
		if len(master.Attendees) > 0 {
			identity, err := s.organizerIdentity(r.Context(), user, master.Organizer)
			if err != nil {
				fail(nil, uerr.PageMessage(err))
				return
			}
			cancelled := master
			cancelled.Status = ical.EventCancelled
			cancelled.Sequence = master.Sequence + 1
			if err := s.sendInvitations(r.Context(), user, identity, cancelled, calendar.MethodCancel); err != nil {
				s.logger.ErrorContext(r.Context(), "calendar: send cancellation",
					"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
				// Nothing was deleted, so re-render the stored event's form so the
				// Delete control is available to retry the cancellation.
				retry := deleteRetryForm(path, user, master)
				fail(&retry, "The event was not deleted because the cancellation email could not be sent. Please try again.")
				return
			}
		}
		if err := actions.DeleteObject(r.Context(), path); err != nil {
			s.logger.ErrorContext(r.Context(), "calendar: delete event",
				"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
			fail(nil, "The event could not be deleted. Please try again.")
			return
		}
	}
	// Build the agenda after the write so the deleted event is gone from the
	// rendered list.
	deleted := s.calendarView(r.Context(), user, eventForm{Timezone: defaultTimezone(user)}, false)
	deleted.Notice = "Event deleted."
	setCalendarPushHeader(w, deleted, viewerLocation(user))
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
	// A colour that is not a #rrggbb triple is dropped rather than stored: an
	// unusable value would paint nothing and would outlive the request that
	// submitted it, whereas dropping it falls back to the calendar's palette
	// colour.
	color := strings.TrimSpace(r.FormValue("color"))
	if !validCalendarColor(color) {
		color = ""
	}
	pref := store.CalendarPref{
		CalendarPath: path,
		Color:        color,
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

// viewerLocation is the location the calendar computes days and windows in,
// falling back to UTC when the user has none.
func viewerLocation(user *AuthUser) *time.Location {
	if user.Location == nil {
		return time.UTC
	}
	return user.Location
}

// calendarView builds the agenda page for the default window. It is the
// view=agenda case of calendarPage.
func (s *Server) calendarView(ctx context.Context, user *AuthUser, form eventForm, formOpen bool) agendaPage {
	return s.calendarPage(ctx, user, form, formOpen, viewAgenda, time.Time{})
}

// calendarPage builds the calendar view: it loads the calendars, the user's
// preferences, and every visible calendar's events over the view's window,
// expands recurrences, and places the occurrences into the view's days. An
// anchor of the zero time defaults to today.
func (s *Server) calendarPage(ctx context.Context, user *AuthUser, form eventForm, formOpen bool, view calendarView, anchor time.Time) agendaPage {
	viewer := viewerLocation(user)
	now := time.Now()
	today := dayStart(now.Year(), now.Month(), now.Day(), viewer)
	if anchor.IsZero() {
		anchor = today
	}
	from, to := viewWindow(view, anchor)
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
	}
	page := agendaPage{
		CSRFToken:   user.CSRFToken,
		View:        string(view),
		AnchorDate:  anchor.Format(anchorLayout),
		WindowLabel: windowLabel(view, anchor, from, to, today),
		PrevURL:     calendarHref(view, shiftAnchor(view, anchor, -1)),
		TodayURL:    calendarHref(view, today),
		NextURL:     calendarHref(view, shiftAnchor(view, anchor, 1)),
		AgendaURL:   calendarHref(viewAgenda, anchor),
		DayURL:      calendarHref(viewDay, anchor),
		WeekURL:     calendarHref(viewWeek, anchor),
		MonthURL:    calendarHref(viewMonth, anchor),
		Form:        form,
		FormOpen:    formOpen,
		Timezones:   commonTimezones,
		Repeats:     repeatChoices(form.Repeats),

		OrganizerOptions: identityOptions(user.Username, identities, form.Organizer),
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

	var entries []agendaEntry
	var reminders []reminderView
	horizon := now.Add(reminderHorizon)
	// Reminders are collected from the occurrences of the rendered view, so a
	// view anchored away from today can omit a reminder that fires within the
	// horizon (ticket-04 review P2). The default month grid covers a calendar
	// month, not the 30-day agenda horizon, so only the agenda view spans it;
	// collecting the horizon independently of the view is a follow-up.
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
			// The master carries the invitees a drag must resubmit so a time
			// change still sends an updated invitation (design §4.1).
			attendees, organizer := "", ""
			if master, ok := masterEvent(events); ok {
				attendees = formatAttendeeAddresses(master.Attendees)
				if master.Organizer != nil {
					organizer = master.Organizer.Address
				}
			}
			for _, occurrence := range occurrences {
				day := occurrenceDay(occurrence, viewer)
				occurrenceURL := editURL
				if !occurrence.RecurrenceID.IsZero() {
					occurrenceURL += "&recurrence_id=" + url.QueryEscape(formatRecurrenceID(occurrence.RecurrenceID, occurrence.AllDay))
				}
				entry := agendaEntry{
					day:          day,
					start:        occurrence.Start,
					end:          occurrence.End,
					allDay:       occurrence.AllDay,
					path:         object.Path,
					calendarPath: cal.Path,
					uid:          occurrence.UID,
					timezone:     occurrence.TZID,
					attendees:    attendees,
					organizer:    organizer,
					view: agendaEvent{
						TimeLabel: timeLabel(occurrence),
						Title:     occurrenceTitle(occurrence),
						Location:  occurrence.Location,
						Color:     colors[i],
						Recurring: !occurrence.RecurrenceID.IsZero(),
						EditURL:   occurrenceURL,
					},
				}
				// The grid's drag maths formats wall-clock times in the event's
				// own timezone; an event authored without a TZID is stored as the
				// viewer's default timezone (occurrence times are already
				// displayed there).
				if entry.timezone == "" {
					entry.timezone = defaultTimezone(user)
				}
				if !occurrence.RecurrenceID.IsZero() {
					entry.recurrenceID = formatRecurrenceID(occurrence.RecurrenceID, occurrence.AllDay)
					entry.scope = scopeOccurrence
				}
				entries = append(entries, entry)
				reminders = append(reminders, pendingReminders(occurrence, now, horizon)...)
			}
		}
	}
	switch view {
	case viewAgenda:
		page.Days = groupDays(entries, today)
	case viewDay, viewWeek:
		days := materializeDays(entries, from, to, true)
		decorateDays(days, view, today, anchor)
		page.Grid = layoutGrid(days)
	default: // month
		days := materializeDays(entries, from, to, false)
		decorateDays(days, view, today, anchor)
		page.Weeks = weeksOf(days, 7)
	}
	if warned {
		page.Warning = "Some events could not be read and are hidden."
	}
	slices.SortStableFunc(reminders, func(a, b reminderView) int {
		return a.fireAt.Compare(b.fireAt)
	})
	page.Reminders = reminders
	return page
}

// pendingReminders returns an occurrence's alarms due in (now, horizon], ready
// for the client-side scheduler. The reminder text is the alarm's DESCRIPTION,
// falling back to the event title.
func pendingReminders(occurrence calendar.Occurrence, now, horizon time.Time) []reminderView {
	var out []reminderView
	for _, alarm := range occurrence.Alarms {
		if !alarm.FireTime.After(now) || alarm.FireTime.After(horizon) {
			continue
		}
		description := alarm.Description
		if strings.TrimSpace(description) == "" {
			description = occurrenceTitle(occurrence)
		}
		out = append(out, reminderView{
			At:          alarm.FireTime.Format(time.RFC3339),
			Title:       occurrenceTitle(occurrence),
			Description: description,
			fireAt:      alarm.FireTime,
		})
	}
	return out
}

// saveResult identifies the resource a save wrote, so a failed invitation send
// can re-render the form as an edit of what was already written (a create that
// failed to send must not be saved again as a duplicate). pending is the
// removal-CANCEL ledger the written resource still owes, so a successful save
// can surface the retry affordance when an earlier undelivered CANCEL survives.
type saveResult struct {
	path    string
	uid     string
	pending []calendar.PendingCancel
}

// saveEvent validates form and writes it as an event. Creating picks a fresh
// UID and derives the resource path. Editing scope "occurrence" writes a
// RECURRENCE-ID override for one instance and leaves the master (and its rule)
// intact; scope "series" replaces the master VEVENT and keeps its overrides.
func (s *Server) saveEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, calendars []calendarLegend) (saveResult, error) {
	name := calendarNameForPath(calendars, form.Calendar)
	if name == "" {
		return saveResult{}, &uerr.Message{Text: "Choose a calendar."}
	}
	if strings.TrimSpace(form.Title) == "" {
		return saveResult{}, &uerr.Message{Text: "Add a title."}
	}
	location, err := calendar.ResolveTimezone(form.Timezone)
	if err != nil {
		return saveResult{}, uerr.WithMessage(err, "That timezone is not a known IANA location.")
	}
	start, end, err := parseFormWindow(form, location)
	if err != nil {
		return saveResult{}, err
	}
	invite, err := s.resolveInvitees(ctx, user, form)
	if err != nil {
		return saveResult{}, err
	}
	if form.Path == "" {
		return s.createEvent(ctx, user, actions, form, name, start, end, invite)
	}
	return s.updateEvent(ctx, user, actions, form, name, start, end, invite)
}

// createEvent writes a new resource holding a single master VEVENT.
func (s *Server) createEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, start, end time.Time, invite inviteeInput) (saveResult, error) {
	if !repeatAllowed(form.Repeats, "") {
		return saveResult{}, &uerr.Message{Text: "Choose a valid repeat option."}
	}
	uid := newCalendarUID()
	path := strings.TrimSuffix(form.Calendar, "/") + "/" + url.PathEscape(uid) + ".ics"
	result := saveResult{path: path, uid: uid}
	event := eventFromForm(form, name, uid, start, end, form.Repeats)
	if invite.active() {
		event.Organizer = invite.organizerFor(nil)
		event.Attendees = invite.attendees(nil)
	}
	// Write the DAV resource first, then send, so a send failure never loses
	// the organizer's event (design §6). The result names the written resource
	// even on a send failure, so a retry edits it instead of creating a second.
	if err := s.putEvents(ctx, user, actions, path, []calendar.Event{event}); err != nil {
		return saveResult{}, err
	}
	if !invite.active() {
		return result, nil
	}
	return result, s.sendInvitations(ctx, user, invite.identity, event, calendar.MethodRequest)
}

// updateEvent loads the resource's master and applies the edit according to the
// form's scope.
func (s *Server) updateEvent(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, start, end time.Time, invite inviteeInput) (saveResult, error) {
	object, err := actions.GetObject(ctx, form.Path)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: load event for update",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return saveResult{}, uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	existing, parseErr := calendar.ParseCalendar(object.Data, name)
	if parseErr != nil {
		s.logger.WarnContext(ctx, "calendar: parsing event for update",
			"request_id", RequestID(ctx), "user", user.Username, "error", parseErr)
	}
	master, ok := masterEvent(existing)
	if !ok {
		return saveResult{}, &uerr.Message{Text: "That event could not be saved. Please try again."}
	}
	uid := form.UID
	if uid == "" {
		uid = master.UID
	}
	// A previous save may have failed after writing the resource but before
	// delivering every removal CANCEL. Its ledger must survive this write: the
	// model rebuild in component() drops the X-WEBMAIL-CANCEL-PENDING property, so
	// read it up front and re-apply it below. Otherwise a later, unrelated save
	// would silently destroy an outstanding CANCEL (ticket 04 review).
	priorPending := calendar.PendingCancels(object.Data, uid)
	// A recurring event must state which instances the edit applies to. An
	// empty or unrecognised scope is an error rather than a silent fallback to
	// rewriting the whole series, which is the broader action (ticket 11 folds
	// in the ticket-10 review note).
	if recurringEvent(master) && form.Scope != scopeOccurrence && form.Scope != scopeSeries {
		return saveResult{}, &uerr.Message{Text: "Choose whether to change this occurrence or the whole series."}
	}
	if form.Scope == scopeOccurrence {
		pending, err := s.saveOccurrence(ctx, user, actions, form, name, master, existing, uid, start, end, priorPending, object.Data)
		if err != nil {
			return saveResult{}, err
		}
		return saveResult{path: form.Path, uid: uid, pending: pending}, nil
	}

	// Whole-series edit. A form that did not submit a recurrence field at all
	// keeps the master's authored rule rather than silently clearing it, so an
	// unrelated edit cannot drop a COUNT/UNTIL/BYDAY series.
	repeat := form.Repeats
	if !form.repeatsSet {
		repeat = master.RRule
	}
	if !repeatAllowed(repeat, master.RRule) {
		return saveResult{}, &uerr.Message{Text: "Choose a valid repeat option."}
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

	// Apply the invitees and compute the outgoing SEQUENCE and whether an
	// invitation is due (design §4.1): a first invitation sends with the stored
	// SEQUENCE; a significant revision bumps it and resends; a cosmetic save
	// sends nothing and keeps the stored value. An edit that omits the attendees
	// field leaves the authored organizer/attendees untouched.
	//
	// Removing an attendee (including clearing them all) always cancels that
	// attendee (design §4.2.10): the removal changes the attendee list, so
	// RevisedSequence bumps, and the CANCEL carries the bumped SEQUENCE with
	// STATUS omitted and only the removed attendee listed.
	sendInvite := false
	var removed []calendar.Attendee
	if form.attendeesSet {
		event.Organizer = invite.organizerFor(master.Organizer)
		event.Attendees = invite.attendees(master.Attendees)
		removed = removedAttendees(master.Attendees, event.Attendees)
		switch {
		case len(master.Attendees) == 0 && invite.active():
			// First invitation for a previously personal event: no bump.
			sendInvite = true
		default:
			if bumped := calendar.RevisedSequence(master, event); bumped != master.Sequence {
				event.Sequence = bumped
				sendInvite = true
			}
		}
		// A removal is always a change to the attendee list, so the switch above
		// bumps; this guard keeps the CANCEL correct if that ever stops holding.
		if len(removed) > 0 && event.Sequence == master.Sequence {
			event.Sequence = master.Sequence + 1
		}
	}

	events := append(replaceMaster(existing, uid), event)
	// Persist the ledger as the union of what was already outstanding and what
	// this edit removes, minus anyone who is still an attendee. A later removal
	// must not overwrite an earlier undelivered CANCEL, and a save that does not
	// touch the attendees must not drop it either (ticket 04 review). Each new
	// entry records the stored organizer the first attempt's CANCEL carries, so a
	// retry reproduces its ORGANIZER (with CN) and From (ticket 03).
	pending := mergePendingCancels(priorPending, pendingCancelsFor(removed, master.Organizer), event.Attendees)
	if err := s.putEventsPendingCancels(ctx, user, actions, form.Path, events, uid, pending, object.Data); err != nil {
		return saveResult{}, err
	}
	result := saveResult{path: form.Path, uid: uid}
	if !sendInvite && len(removed) == 0 {
		result.pending = pending
		return result, nil
	}
	if err := s.sendUpdateInvitations(ctx, user, actions, form.Path, invite, master, event, removed, pending, sendInvite); err != nil {
		// The resource is already written. Return the populated result so the
		// handler's errInvitationSend branch re-renders the form as an edit of
		// it (path/uid set) carrying invite_retry; a zero result would leave
		// the retry form's hidden fields empty and loop on the same error.
		return result, err
	}
	// sendUpdateInvitations clears each delivered CANCEL from the ledger, so what
	// remains is still owed (a CANCEL from an earlier save this edit did not
	// touch) and the handler can surface the retry affordance for it.
	result.pending = pendingMinusDelivered(pending, attendeeAddressList(removed))
	return result, nil
}

// mergePendingCancels is the removal-CANCEL ledger to persist with a resource
// write: the CANCELs already outstanding plus the ones this edit newly removes,
// minus any address that is still an attendee (being back on the list clears the
// debt). Preserving the outstanding entries is what lets an undelivered CANCEL
// survive an unrelated save, and preserving each entry's send identity is what
// lets a clear-all retry send what the first attempt would have sent (ticket 03).
func mergePendingCancels(outstanding, removed []calendar.PendingCancel, attendees []calendar.Attendee) []calendar.PendingCancel {
	current := make(map[string]bool, len(attendees))
	for _, att := range attendees {
		current[strings.ToLower(strings.TrimSpace(att.Address))] = true
	}
	seen := make(map[string]bool, len(outstanding)+len(removed))
	out := make([]calendar.PendingCancel, 0, len(outstanding)+len(removed))
	for _, entry := range slices.Concat(outstanding, removed) {
		key := strings.ToLower(strings.TrimSpace(entry.Address))
		if key == "" || current[key] || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, entry)
	}
	return out
}

// pendingCancelsFor records the removal CANCELs a save newly owes for removed,
// carrying the organizer identity the first attempt's CANCELs use so a retry
// reproduces their ORGANIZER and From (ticket 03). A nil organizer leaves the
// entries without one, matching a CANCEL sent with no ORGANIZER.
func pendingCancelsFor(removed []calendar.Attendee, organizer *calendar.Organizer) []calendar.PendingCancel {
	out := make([]calendar.PendingCancel, 0, len(removed))
	for _, att := range removed {
		address := strings.TrimSpace(att.Address)
		if address == "" {
			continue
		}
		entry := calendar.PendingCancel{Address: address}
		if organizer != nil {
			entry.Organizer = strings.TrimSpace(organizer.Address)
			entry.OrganizerCN = organizer.CN
		}
		out = append(out, entry)
	}
	return out
}

// pendingMinusDelivered returns pending without the addresses already delivered,
// preserving order and comparing case-insensitively, so an interrupted send
// leaves exactly the still-owed CANCELs in the ledger.
func pendingMinusDelivered(pending []calendar.PendingCancel, delivered []string) []calendar.PendingCancel {
	drop := make(map[string]bool, len(delivered))
	for _, address := range delivered {
		drop[strings.ToLower(strings.TrimSpace(address))] = true
	}
	out := make([]calendar.PendingCancel, 0, len(pending))
	for _, entry := range pending {
		key := strings.ToLower(strings.TrimSpace(entry.Address))
		if key == "" || drop[key] {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// putEventsPendingCancels writes the resource and, in the same PUT, records the
// removal-CANCEL ledger (the attendees whose CANCEL the send path still owes).
// Storing the ledger with the event makes the outstanding CANCELs re-derivable
// if the send fails; the send path clears each entry as it delivers. prior is
// the resource body as stored before this write: its per-attendee reply ledger
// is re-applied onto the rebuilt master so an edit cannot destroy it.
func (s *Server) putEventsPendingCancels(ctx context.Context, user *AuthUser, actions CalendarActions, path string, events []calendar.Event, uid string, pending []calendar.PendingCancel, prior *ical.Calendar) error {
	cal, err := encodeCalendar(events)
	if err != nil {
		s.logger.ErrorContext(ctx, "calendar: encode event",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	calendar.SetPendingCancels(cal, uid, pending)
	calendar.ReapplyAttendeeResponseRevisions(prior, cal, uid)
	if _, err := actions.PutObject(ctx, path, cal); err != nil {
		s.logger.ErrorContext(ctx, "calendar: put event",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	return nil
}

// sendUpdateInvitations sends a whole-series update's mail: a CANCEL to each
// removed attendee (STATUS omitted, only that attendee listed) and, when the
// change warrants it, one REQUEST per remaining attendee. The resource is
// already written, so a failure leaves the stored revision in place for a retry.
// Each delivered CANCEL is dropped from the resource's pending-CANCEL ledger
// before the next send, so a retry resends only the outstanding CANCELs.
func (s *Server) sendUpdateInvitations(ctx context.Context, user *AuthUser, actions CalendarActions, path string, invite inviteeInput, master, event calendar.Event, removed []calendar.Attendee, pending []calendar.PendingCancel, sendInvite bool) error {
	if len(removed) > 0 {
		identity, err := s.organizerIdentity(ctx, user, master.Organizer)
		if err != nil {
			return err
		}
		for i, attendee := range removed {
			cancel := event
			if master.Organizer != nil {
				// The CANCEL's ORGANIZER must match the identity it is sent From
				// (organizerIdentity resolved the stored organizer), and clearing
				// every attendee makes event personal, so event may have no
				// organizer at all.
				cancel.Organizer = master.Organizer
			}
			cancel.Status = "" // uninviting one attendee omits STATUS
			cancel.Attendees = []calendar.Attendee{attendee}
			if err := s.sendInvitations(ctx, user, identity, cancel, calendar.MethodCancel); err != nil {
				return err
			}
			// Clear only the CANCELs delivered so far: anything else in the ledger
			// — another edit's still-outstanding CANCEL included — stays owed.
			if err := s.setPendingCancels(ctx, user, actions, path, master.UID,
				pendingMinusDelivered(pending, attendeeAddressList(removed[:i+1]))); err != nil {
				return err
			}
		}
	}
	if sendInvite && len(event.Attendees) > 0 {
		return s.sendInvitations(ctx, user, invite.identity, event, calendar.MethodRequest)
	}
	return nil
}

// saveOccurrence writes a RECURRENCE-ID override for the instance the form was
// opened on, leaving the master's rule and every other instance untouched.
// priorPending carries the resource's outstanding removal-CANCEL ledger, and
// prior the resource body it was read from, so the write drops neither that
// ledger nor the per-attendee reply ledger.
func (s *Server) saveOccurrence(ctx context.Context, user *AuthUser, actions CalendarActions, form eventForm, name string, master calendar.Event, existing []calendar.Event, uid string, start, end time.Time, priorPending []calendar.PendingCancel, prior *ical.Calendar) ([]calendar.PendingCancel, error) {
	original, err := parseRecurrenceID(form.RecurrenceID, master.AllDay, master.Start.Location())
	if err != nil || original.IsZero() {
		return nil, uerr.WithMessage(err, "Choose which occurrence to change.")
	}
	override := eventFromForm(form, name, uid, start, end, "")
	override.RecurrenceID = original
	events := append(replaceOverride(existing, uid, original), override)
	pending := mergePendingCancels(priorPending, nil, master.Attendees)
	return pending, s.putEventsPendingCancels(ctx, user, actions, form.Path, events, uid, pending, prior)
}

// cancelOccurrence writes a STATUS:CANCELLED override for one instance of a
// series, leaving the master and every other instance intact. The caller
// passes the already-loaded resource (its master and every other event) so a
// delete only fetches the object once. A cancelled override is dropped from
// expansion, so the instance disappears from the agenda while the resource
// stays.
func (s *Server) cancelOccurrence(ctx context.Context, user *AuthUser, actions CalendarActions, path string, master calendar.Event, events []calendar.Event, recurrenceValue string, priorPending []calendar.PendingCancel, prior *ical.Calendar) error {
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
	pending := mergePendingCancels(priorPending, nil, master.Attendees)
	return s.putEventsPendingCancels(ctx, user, actions, path, events, master.UID, pending, prior)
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
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
	}
	if _, err := actions.PutObject(ctx, path, cal); err != nil {
		s.logger.ErrorContext(ctx, "calendar: put event",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return uerr.WithMessage(err, "The event could not be saved. Please try again.")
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

// mergeCalendarPref upserts one calendar's preference. The store writes that
// one row, keyed by (user_id, calendar_path), so a toggle in one tab cannot
// replace another tab's toggle reached from the same read.
func (s *Server) mergeCalendarPref(ctx context.Context, userID int64, pref store.CalendarPref) error {
	return s.calendarPrefs.SaveCalendarPref(ctx, userID, pref)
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
			// A stored colour is only painted when it is a #rrggbb triple: the
			// legend's `--dot` is a style value, so anything else would render as
			// ZgotmplZ rather than as a colour, and the palette is the better
			// answer than a dot that paints nothing.
			if validCalendarColor(pref.Color) {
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

// deleteRetryForm builds the edit form re-rendered after a cancellation send
// failed: it names the event resource and carries invite_retry, so the event's
// Delete control can retry the cancellation (its whole-series CANCEL is
// recomputed from the stored attendees, which are still present).
func deleteRetryForm(path string, user *AuthUser, master calendar.Event) eventForm {
	form := eventFormFromEvent(eventForm{Path: path, Timezone: defaultTimezone(user)}, master)
	form.InviteRetry = true
	form.DeleteRetry = true
	form.Recurring = recurringEvent(master)
	if form.Recurring {
		form.Scope = scopeSeries
	}
	return form
}

// occurrenceDeleteRetryForm builds the read-only retry the occurrence-delete
// path renders after the override write left a removal CANCEL undelivered. It
// names the resource and the exact occurrence and carries OccurrenceRetry, so
// the rendered control re-runs the occurrence delete (flushing the CANCEL) and
// never the whole-series delete the user did not ask for.
func occurrenceDeleteRetryForm(path string, user *AuthUser, master calendar.Event, recurrenceValue string) eventForm {
	form := eventFormFromEvent(eventForm{Path: path, Timezone: defaultTimezone(user)}, master)
	form.OccurrenceRetry = true
	form.Recurring = true
	form.Scope = scopeOccurrence
	form.RecurrenceID = recurrenceValue
	return form
}

// eventFormFromRequest echoes the submitted event form for re-rendering.
func eventFormFromRequest(r *http.Request) eventForm {
	_, repeatsSet := r.Form["repeats"]
	_, attendeesSet := r.Form["attendees"]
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
		Attendees:    strings.TrimSpace(r.FormValue("attendees")),
		Organizer:    strings.TrimSpace(r.FormValue("organizer")),
		Recurring:    r.FormValue("recurring") == "1",
		RecurrenceID: strings.TrimSpace(r.FormValue("recurrence_id")),
		Scope:        strings.TrimSpace(r.FormValue("scope")),
		InviteRetry:  r.FormValue("invite_retry") == "1",
		repeatsSet:   repeatsSet,
		attendeesSet: attendeesSet,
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
	form.Attendees = formatAttendeeAddresses(event.Attendees)
	if event.Organizer != nil {
		form.Organizer = event.Organizer.Address
	}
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
			return time.Time{}, time.Time{}, uerr.WithMessage(err, "Enter a valid start date.")
		}
		end := start.AddDate(0, 0, 1)
		if form.To != "" {
			end, err = time.ParseInLocation("2006-01-02", dateOnly(form.To), time.UTC)
			if err != nil {
				return time.Time{}, time.Time{}, uerr.WithMessage(err, "Enter a valid end date.")
			}
		}
		if !end.After(start) {
			// The all-day toggle leaves a same-day datetime range; treat it as a
			// one-day event rather than rejecting the submission.
			if end.Equal(start) {
				end = start.AddDate(0, 0, 1)
			} else {
				return time.Time{}, time.Time{}, &uerr.Message{Text: "The end must be after the start."}
			}
		}
		return start, end, nil
	}
	start, err := time.ParseInLocation("2006-01-02T15:04", form.From, location)
	if err != nil {
		return time.Time{}, time.Time{}, uerr.WithMessage(err, "Enter a valid start time.")
	}
	end, err := time.ParseInLocation("2006-01-02T15:04", form.To, location)
	if err != nil {
		return time.Time{}, time.Time{}, uerr.WithMessage(err, "Enter a valid end time.")
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, &uerr.Message{Text: "The end must be after the start."}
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
		return fmt.Sprintf("squaresphere-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:]) + "@squaresphere"
}

// calendarView names one of the calendar's window modes. An unknown or empty
// query value falls back to viewMonth, the month grid being the view the
// calendar opens on; agenda and the hour grids stay explicit choices.
type calendarView string

const (
	viewAgenda calendarView = "agenda"
	viewDay    calendarView = "day"
	viewWeek   calendarView = "week"
	viewMonth  calendarView = "month"
)

// anchorLayout is the date format the view's anchor travels in the URL.
const anchorLayout = "2006-01-02"

// monthGridDays is the fixed length of the month grid: six weeks, so a month
// always occupies the same number of cells no matter where its first day falls.
const monthGridDays = 42

// parseCalendarView maps a query value to a known view, defaulting to the
// month grid for anything else.
func parseCalendarView(raw string) calendarView {
	switch calendarView(strings.TrimSpace(raw)) {
	case viewDay, viewWeek, viewMonth, viewAgenda:
		return calendarView(strings.TrimSpace(raw))
	default:
		return viewMonth
	}
}

// parseAnchorDate parses a YYYY-MM-DD anchor in the viewer's location. It
// reports false for an empty or malformed value so the caller can fall back to
// today. The date is reconstructed from its components so a missing local
// midnight (America/Havana) does not shift the anchor to the previous day.
func parseAnchorDate(raw string, viewer *time.Location) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	t, err := time.Parse(anchorLayout, raw)
	if err != nil {
		return time.Time{}, false
	}
	y, m, d := t.Date()
	return dayStart(y, m, d, viewer), true
}

// dayStart returns the first instant of the local calendar date y-m-d in loc.
// The components are normalised first (time.Date accepts an out-of-range day or
// month), then a DST transition that removes local midnight (America/Havana,
// 2026-03-08) makes time.Date normalise midnight into the previous day, so this
// steps forward to the first instant that actually falls on the date.
func dayStart(y int, m time.Month, d int, loc *time.Location) time.Time {
	// Noon is never inside a DST gap, so it normalises the components reliably.
	y, m, d = time.Date(y, m, d, 12, 0, 0, 0, loc).Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, loc)
	for {
		sy, sm, sd := start.Date()
		if sy == y && sm == m && sd == d {
			return start
		}
		start = start.Add(time.Minute)
	}
}

// addDays returns the first instant of the local calendar date n days after t.
// It advances by calendar date rather than by AddDate on an instant, which
// would repeat or skip a date where local midnight is missing.
func addDays(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	return dayStart(y, m, d+n, t.Location())
}

// weekStart returns the Monday midnight of the week containing t, in t's
// location. Weeks are Monday-first so a weekend does not straddle two rows.
func weekStart(t time.Time) time.Time {
	weekday := int(t.Weekday()) // Sunday = 0
	if weekday == 0 {
		weekday = 7
	}
	return addDays(t, -(weekday - 1))
}

// firstOfMonth is the anchor month's first day at midnight in its location.
func firstOfMonth(t time.Time) time.Time {
	return dayStart(t.Year(), t.Month(), 1, t.Location())
}

// viewWindow returns the half-open window [from, to) a view expands and queries
// over. Boundaries are local midnights, so each grid cell is one local calendar
// day and a DST transition changes the real duration without shifting the
// grid. The agenda is the fixed today-plus-30-days window.
func viewWindow(view calendarView, anchor time.Time) (from, to time.Time) {
	switch view {
	case viewDay:
		return anchor, addDays(anchor, 1)
	case viewWeek:
		start := weekStart(anchor)
		return start, addDays(start, 7)
	case viewMonth:
		start := weekStart(firstOfMonth(anchor))
		return start, addDays(start, monthGridDays)
	default:
		return anchor, addDays(anchor, agendaWindowDays)
	}
}

// shiftAnchor moves the anchor by one view unit (a day, a week, a month, or the
// agenda's 30-day window) so Previous/Next navigate period by period.
func shiftAnchor(view calendarView, anchor time.Time, steps int) time.Time {
	switch view {
	case viewDay:
		return addDays(anchor, steps)
	case viewWeek:
		return addDays(anchor, 7*steps)
	case viewMonth:
		return dayStart(anchor.Year(), anchor.Month()+time.Month(steps), 1, anchor.Location())
	default:
		return addDays(anchor, agendaWindowDays*steps)
	}
}

// calendarHref builds a bookmarkable link to a view anchored at date.
func calendarHref(view calendarView, date time.Time) string {
	return "/calendar?view=" + string(view) + "&date=" + date.Format(anchorLayout)
}

// setCalendarPushHeader names, in htmx's HX-Push-Url header, the page a POST
// response re-rendered. A swap-in push is an attribute on the requesting
// control, which a form post does not have; without the header the address bar
// keeps naming the edit or confirmation page the form was submitted from while
// the pane shows the rebuilt grid, so Back reopens the form the user just left
// and a reload resurrects it. The page's own View and AnchorDate are the
// canonical location it rendered, so the header is derived from them.
func setCalendarPushHeader(w http.ResponseWriter, page agendaPage, viewer *time.Location) {
	anchor, _ := parseAnchorDate(page.AnchorDate, viewer)
	w.Header().Set("HX-Push-Url", calendarHref(parseCalendarView(page.View), anchor))
}

// newEventHref builds the create-form link a day cell opens, carrying the
// clicked date and the view to return to.
func newEventHref(view calendarView, date time.Time) string {
	return "/calendar/new?date=" + date.Format(anchorLayout) + "&view=" + string(view)
}

// windowLabel names a view's window for the toolbar and grid caption.
func windowLabel(view calendarView, anchor, from, to, today time.Time) string {
	switch view {
	case viewDay:
		return anchor.Format("2 January 2006")
	case viewWeek:
		return weekRangeLabel(from, addDays(to, -1))
	case viewMonth:
		return anchor.Format("January 2006")
	default:
		if sameDate(anchor, today) {
			return "Next 30 days"
		}
		return "30 days from " + anchor.Format("2 January 2006")
	}
}

// weekRangeLabel names a Monday-to-Sunday week, collapsing the repeated month
// or year when the week does not cross a boundary.
func weekRangeLabel(first, last time.Time) string {
	switch {
	case first.Year() != last.Year():
		return first.Format("2 January 2006") + " – " + last.Format("2 January 2006")
	case first.Month() != last.Month():
		return first.Format("2 January") + " – " + last.Format("2 January 2006")
	default:
		return first.Format("2") + "–" + last.Format("2 January 2006")
	}
}

// dateKey is a comparable (year, month, day) triple used to place an occurrence
// into a materialised day regardless of the location the two were computed in.
type dateKey [3]int

// calendarDateKey is the dateKey of a time's calendar date.
func calendarDateKey(t time.Time) dateKey {
	y, m, d := t.Date()
	return dateKey{y, int(m), d}
}

// materializeDays returns every local day in [from, to) as an agendaDay, whether
// or not it holds events, so a grid has a cell for every day. Occurrences are
// placed by calendar date, which keeps an all-day event (authored in UTC) in
// its cell when the viewer is elsewhere. grid gates the hour-grid fields: only
// the day and week views render a column, so the month grid skips building
// GridBlocks and AllDay rather than formatting blocks it never draws.
func materializeDays(entries []agendaEntry, from, to time.Time, grid bool) []agendaDay {
	var days []agendaDay
	index := make(map[dateKey]int)
	loc := from.Location()
	y, m, d := from.Date()
	for i := 0; ; i++ {
		// Advance the cursor at local noon, which never falls in a DST gap, so
		// the calendar date stays exact where local midnight is missing.
		cy, cm, cd := time.Date(y, m, d+i, 12, 0, 0, 0, loc).Date()
		key := dayStart(cy, cm, cd, loc)
		if !key.Before(to) {
			break
		}
		index[calendarDateKey(key)] = len(days)
		days = append(days, agendaDay{key: key})
	}
	for _, entry := range entries {
		i, ok := index[calendarDateKey(entry.day)]
		if !ok {
			continue
		}
		days[i].Events = append(days[i].Events, entry.view)
		if !grid {
			continue
		}
		if entry.allDay {
			days[i].AllDay = append(days[i].AllDay, entry.view)
			continue
		}
		days[i].GridBlocks = append(days[i].GridBlocks, entry.gridBlock(days[i].key))
	}
	return days
}

// gridBlock places one timed occurrence in its day's column. Position and
// height are percentages of the day's real duration, so a 23- or 25-hour DST
// day still maps an event to its true elapsed offset from local midnight.
func (e agendaEntry) gridBlock(dayKey time.Time) gridBlock {
	windowEnd := addDays(dayKey, 1)
	span := windowEnd.Sub(dayKey)
	start, end := e.start, e.end
	if !end.After(start) {
		end = start.Add(gridSnapMinutes * time.Minute)
	}
	top, bottom := start, end
	if top.Before(dayKey) {
		top = dayKey
	}
	if bottom.After(windowEnd) {
		bottom = windowEnd
	}
	block := gridBlock{
		agendaEvent:  e.view,
		Start:        start,
		End:          end,
		StartISO:     start.Format(time.RFC3339),
		EndISO:       end.Format(time.RFC3339),
		WidthPct:     100,
		Path:         e.path,
		CalendarPath: e.calendarPath,
		UID:          e.uid,
		Timezone:     e.timezone,
		RecurrenceID: e.recurrenceID,
		Scope:        e.scope,
		Attendees:    e.attendees,
		Organizer:    e.organizer,
	}
	if span > 0 && bottom.After(top) {
		block.TopPct = float64(top.Sub(dayKey)) / float64(span) * 100
		block.HeightPct = float64(bottom.Sub(top)) / float64(span) * 100
	}
	return block
}

// layoutGrid turns the materialised days into hour-grid columns: it assigns
// each day's overlapping events side by side, computes its hour lines, and
// records the local-midnight window the client's drag maths measures against.
func layoutGrid(days []agendaDay) []agendaDay {
	out := make([]agendaDay, 0, len(days))
	for i := range days {
		day := days[i]
		day.Weekday = day.key.Format("Mon")
		day.DayStartISO = day.key.Format(time.RFC3339)
		day.DayEndISO = addDays(day.key, 1).Format(time.RFC3339)
		day.Marks = gridMarks(day)
		assignLanes(day.GridBlocks)
		out = append(out, day)
	}
	return out
}

// gridMarks lists a day's hour lines. It steps by one real hour from local
// midnight to the next local midnight, so a spring-forward day skips the
// missing 02:00 and a fall-back day repeats 01:00, keeping each mark at its
// true elapsed offset. A day whose local midnight does not exist (America/Havana
// on 2026-03-08) opens at 01:00 and is 23 hours long.
func gridMarks(day agendaDay) []gridHourMark {
	start := day.key
	end := addDays(start, 1)
	span := end.Sub(start)
	var marks []gridHourMark
	for t := start; t.Before(end); t = t.Add(time.Hour) {
		marks = append(marks, gridHourMark{
			Label:  t.Format("15:04"),
			TopPct: float64(t.Sub(start)) / float64(span) * 100,
		})
	}
	return marks
}

// assignLanes splits a day's overlapping events horizontally. Events are swept
// in start order into a cluster of mutually-overlapping events; within a
// cluster each event takes the first free lane and every event gets an equal
// share of the width, so two concurrent events sit side by side and a lone
// event spans the column.
func assignLanes(blocks []gridBlock) {
	order := make([]int, len(blocks))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if c := blocks[a].Start.Compare(blocks[b].Start); c != 0 {
			return c
		}
		// Longer events first, so a long event sits in the left lane.
		return blocks[b].End.Compare(blocks[a].End)
	})
	laneOf := make([]int, len(blocks))
	var group []int
	var laneEnds []time.Time
	var groupEnd time.Time
	flush := func() {
		n := len(laneEnds)
		for _, idx := range group {
			blocks[idx].LeftPct = float64(laneOf[idx]) / float64(n) * 100
			blocks[idx].WidthPct = 100 / float64(n)
		}
		group = group[:0]
		laneEnds = laneEnds[:0]
		groupEnd = time.Time{}
	}
	for _, idx := range order {
		block := blocks[idx]
		if len(group) > 0 && !block.Start.Before(groupEnd) {
			flush()
		}
		lane := -1
		for i := range laneEnds {
			if !block.Start.Before(laneEnds[i]) {
				lane = i
				laneEnds[i] = block.End
				break
			}
		}
		if lane == -1 {
			lane = len(laneEnds)
			laneEnds = append(laneEnds, block.End)
		}
		laneOf[idx] = lane
		group = append(group, idx)
		if block.End.After(groupEnd) {
			groupEnd = block.End
		}
	}
	flush()
}

// decorateDays fills the display fields of materialised days: their date and
// day number, "Today" labelling, create link, and (for the month grid) whether
// they fall outside the anchor month.
func decorateDays(days []agendaDay, view calendarView, today, monthAnchor time.Time) {
	for i := range days {
		day := &days[i]
		day.Date = day.key.Format(anchorLayout)
		day.Number = day.key.Day()
		day.Label = dayLabel(day.key, today)
		day.Today = sameDate(day.key, today)
		day.CreateURL = newEventHref(view, day.key)
		if view == viewMonth && (day.key.Month() != monthAnchor.Month() || day.key.Year() != monthAnchor.Year()) {
			day.Outside = true
		}
	}
}

// weeksOf chunks a flat day list into rows of the given width, dropping no
// days; a partial final row is kept as-is.
func weeksOf(days []agendaDay, columns int) [][]agendaDay {
	weeks := make([][]agendaDay, 0, (len(days)+columns-1)/columns)
	for i := 0; i < len(days); i += columns {
		weeks = append(weeks, days[i:min(i+columns, len(days))])
	}
	return weeks
}
