package server

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeCalendar is the CalendarStore/CalendarActions seam stand-in: an in-memory
// CalDAV store that records writes, so the handlers are tested without a CalDAV
// server.
type fakeCalendar struct {
	calendars []calendar.Calendar
	objects   map[string][]calendar.Object // keyed by collection path

	listErr   error
	queryErr  error
	getErr    error
	putErr    error
	deleteErr error

	queryPaths []string
	windows    []queryWindow
	put        []putCall
	deleted    []string
}

type putCall struct {
	path string
	cal  *ical.Calendar
}

// queryWindow records a QueryObjects call so a test can assert the live agenda
// range the view asked for.
type queryWindow struct {
	path string
	from time.Time
	to   time.Time
}

func newFakeCalendar() *fakeCalendar {
	return &fakeCalendar{objects: make(map[string][]calendar.Object)}
}

func (f *fakeCalendar) ListCalendars(context.Context) ([]calendar.Calendar, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.calendars, nil
}

func (f *fakeCalendar) QueryObjects(_ context.Context, calendarPath string, from, to time.Time) ([]calendar.Object, error) {
	f.queryPaths = append(f.queryPaths, calendarPath)
	f.windows = append(f.windows, queryWindow{path: calendarPath, from: from, to: to})
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	return f.objects[calendarPath], nil
}

func (f *fakeCalendar) GetObject(_ context.Context, path string) (calendar.Object, error) {
	if f.getErr != nil {
		return calendar.Object{}, f.getErr
	}
	for _, objects := range f.objects {
		for _, object := range objects {
			if object.Path == path {
				return object, nil
			}
		}
	}
	return calendar.Object{}, errors.New("object not found")
}

func (f *fakeCalendar) PutObject(_ context.Context, path string, cal *ical.Calendar) (calendar.Object, error) {
	if f.putErr != nil {
		return calendar.Object{}, f.putErr
	}
	f.put = append(f.put, putCall{path: path, cal: cal})
	object := calendar.Object{Path: path, Data: cal}
	// Keep the in-memory store consistent with the write so a re-rendered
	// agenda reflects the mutation, mirroring the real CalDAV server.
	for _, c := range f.calendars {
		collection := strings.TrimSuffix(c.Path, "/")
		if path != collection && !strings.HasPrefix(path, collection+"/") {
			continue
		}
		objects := f.objects[c.Path]
		replaced := false
		for i := range objects {
			if objects[i].Path == path {
				objects[i] = object
				replaced = true
				break
			}
		}
		if !replaced {
			objects = append(objects, object)
		}
		f.objects[c.Path] = objects
		break
	}
	return object, nil
}

func (f *fakeCalendar) DeleteObject(_ context.Context, path string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, path)
	for collection, objects := range f.objects {
		kept := objects[:0]
		for _, object := range objects {
			if object.Path != path {
				kept = append(kept, object)
			}
		}
		if len(kept) == 0 {
			delete(f.objects, collection)
			continue
		}
		f.objects[collection] = kept
	}
	return nil
}

// fakeCalendarFactory records the credentials it was handed and returns one
// fake store, so a test can assert the session password reached the seam.
type fakeCalendarFactory struct {
	store    CalendarStore
	username string
	password string
}

func (f *fakeCalendarFactory) ForUser(username, password string) CalendarStore {
	f.username = username
	f.password = password
	return f.store
}

// fakeCalendarPrefs is the CalendarPrefStore seam stand-in.
type fakeCalendarPrefs struct {
	prefs     []store.CalendarPref
	getErr    error
	saveErr   error
	saved     []store.CalendarPref
	saveCalls int
}

func (f *fakeCalendarPrefs) GetCalendarPrefs(context.Context, int64) ([]store.CalendarPref, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.prefs, nil
}

func (f *fakeCalendarPrefs) SaveCalendarPref(_ context.Context, _ int64, pref store.CalendarPref) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saveCalls++
	f.saved = []store.CalendarPref{pref}
	merged := make([]store.CalendarPref, 0, len(f.prefs)+1)
	for _, p := range f.prefs {
		if p.CalendarPath != pref.CalendarPath {
			merged = append(merged, p)
		}
	}
	f.prefs = append(merged, pref)
	return nil
}

// calendarTestServer builds the real templates over the calendar seams. Nil
// factories leave the corresponding seam unwired.
func calendarTestServer(t *testing.T, f CalendarStoreFactory, prefs CalendarPrefStore) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var opts []Option
	if f != nil {
		opts = append(opts, WithCalendar(f))
	}
	if prefs != nil {
		opts = append(opts, WithCalendarPrefs(prefs))
	}
	return New(logger, ren, nil, opts...)
}

// calendarUser is an authenticated user with a fixed CSRF token and UTC
// viewing location.
func calendarUser() *AuthUser {
	return &AuthUser{ID: 9, Username: "alice@example.org", Password: "s3cret", CSRFToken: "csrf-1"}
}

// calendarRequest drives a handler with the authenticated user in context.
func calendarRequest(t *testing.T, method, target string, form url.Values, user *AuthUser, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// icsVEvent builds one VEVENT component block, so a fixture can combine
// several events (a master and its overrides) into one resource.
func icsVEvent(uid, summary string, start, end time.Time, extra string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VEVENT\r\n")
	fmt.Fprintf(&b, "UID:%s\r\n", uid)
	fmt.Fprintf(&b, "DTSTAMP:%s\r\n", time.Now().UTC().Format("20060102T150405Z"))
	fmt.Fprintf(&b, "DTSTART:%s\r\n", start.UTC().Format("20060102T150405Z"))
	fmt.Fprintf(&b, "DTEND:%s\r\n", end.UTC().Format("20060102T150405Z"))
	fmt.Fprintf(&b, "SUMMARY:%s\r\n", summary)
	b.WriteString(extra)
	b.WriteString("END:VEVENT\r\n")
	return b.String()
}

// icsEvent wraps one VEVENT (plus optional extra properties) in a VCALENDAR.
func icsEvent(uid, summary string, start, end time.Time, extra string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		icsVEvent(uid, summary, start, end, extra) + "END:VCALENDAR\r\n"
}

// icsAllDayEvent builds a one-resource all-day VEVENT with DATE values.
func icsAllDayEvent(uid, summary, start, end string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:" + uid + "\r\n" +
		"DTSTAMP:" + time.Now().UTC().Format("20060102T150405Z") + "\r\n" +
		"DTSTART;VALUE=DATE:" + start + "\r\n" +
		"DTEND;VALUE=DATE:" + end + "\r\n" +
		"SUMMARY:" + summary + "\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
}

// vevents returns the VEVENT components of a decoded calendar.
func vevents(cal *ical.Calendar) []*ical.Component {
	var out []*ical.Component
	for _, comp := range cal.Children {
		if comp.Name == ical.CompEvent {
			out = append(out, comp)
		}
	}
	return out
}

// mustObject decodes an iCalendar document into the store's object type.
func mustObject(t *testing.T, path, ics string) calendar.Object {
	t.Helper()
	cal, err := ical.NewDecoder(strings.NewReader(ics)).Decode()
	if err != nil {
		t.Fatalf("decode ics: %v", err)
	}
	return calendar.Object{Path: path, Data: cal}
}

// workCalendar and personalCalendar are the two calendars the fixtures use.
func workCalendar() calendar.Calendar { return calendar.Calendar{Path: "/cal/work", Name: "Work"} }
func personalCalendar() calendar.Calendar {
	return calendar.Calendar{Path: "/cal/home", Name: "Personal"}
}

// withinWindow returns a start time inside the default 30-day agenda window,
// anchored well clear of the current minute so the day grouping is stable.
func withinWindow(daysFromNow int, hour int) time.Time {
	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, time.UTC).AddDate(0, 0, daysFromNow)
	return day
}

func TestCalendarAgendaGroupsEventsByDay(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	first := withinWindow(1, 9)
	// Two events on different days, built as one two-VEVENT resource.
	multi := icsEvent("a", "Standup", first, first.Add(time.Hour), "")
	multi = strings.TrimSuffix(multi, "END:VCALENDAR\r\n") + "BEGIN:VEVENT\r\nUID:b\r\nDTSTART:" +
		first.Add(25*time.Hour).UTC().Format("20060102T150405Z") + "\r\nDTEND:" +
		first.Add(26*time.Hour).UTC().Format("20060102T150405Z") + "\r\nSUMMARY:Dentist\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/a.ics", multi)}

	factory := &fakeCalendarFactory{store: fc}
	s := calendarTestServer(t, factory, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Standup", "Dentist", "Tomorrow,", "09:00", "10:00"} {
		if !strings.Contains(body, want) {
			t.Errorf("agenda missing %q:\n%s", want, body)
		}
	}
	if strings.Count(body, `class="calendar-day"`) != 2 {
		t.Errorf("expected two day sections:\n%s", body)
	}
	if factory.username != "alice@example.org" || factory.password != "s3cret" {
		t.Errorf("factory got (%q, %q), want the session credentials", factory.username, factory.password)
	}
}

func TestCalendarAgendaExpandsRecurrencesWithMarker(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		icsEvent("r", "Standup", start, start.Add(30*time.Minute), "RRULE:FREQ=DAILY;COUNT=3\r\n"))}

	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, "recur") {
		t.Errorf("agenda missing the recurrence marker:\n%s", body)
	}
	if got := strings.Count(body, "Standup"); got != 3 {
		t.Errorf("expanded %d occurrences, want 3:\n%s", got, body)
	}
}

func TestCalendarAgendaEmptyState(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	if !strings.Contains(rec.Body.String(), "No events in the next 30 days.") {
		t.Errorf("agenda missing the empty state:\n%s", rec.Body.String())
	}
}

// TestCalendarVisibilityIsASettingsPreferenceNotCalendarChrome proves the
// per-calendar Show toggle is a display preference: the calendar page carries no
// visibility control at all, and the settings page carries one form per calendar
// with the same post target, trigger and values the calendar page used to have.
func TestCalendarVisibilityIsASettingsPreferenceNotCalendarChrome(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar(), personalCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
	user := calendarUser()

	calendarPage := calendarRequest(t, http.MethodGet, "/calendar", nil, user, s.handleCalendar)
	for _, gone := range []string{"/calendar/visibility", "calendar-legend", "Show Work", "Show Personal"} {
		if strings.Contains(calendarPage.Body.String(), gone) {
			t.Errorf("the calendar page still carries the visibility control (%q):\n%s", gone, calendarPage.Body.String())
		}
	}

	settingsPage := calendarRequest(t, http.MethodGet, "/settings", nil, user, s.handleSettings)
	body := settingsPage.Body.String()
	for _, want := range []string{
		`hx-post="/calendar/visibility"`,
		`hx-trigger="change"`,
		`name="calendar_path" value="/cal/work"`,
		`name="calendar_path" value="/cal/home"`,
		`name="visible" value="1"`,
		`style="--dot: #3b82f6"`,
		"Show Work",
		"Show Personal",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings missing %q:\n%s", want, body)
		}
	}
}

func TestCalendarAgendaSurfacesParseWarningAndKeepsEvents(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	good := icsEvent("good", "Visible", start, start.Add(time.Hour), "")
	broken := "BEGIN:VEVENT\r\nUID:broken\r\nSUMMARY:Broken\r\nEND:VEVENT\r\n"
	doc := strings.TrimSuffix(good, "END:VCALENDAR\r\n") + broken + "END:VCALENDAR\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/m.ics", doc)}

	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, "could not be read") {
		t.Errorf("agenda missing the parse warning:\n%s", body)
	}
	if !strings.Contains(body, "Visible") {
		t.Errorf("agenda blanked the view despite parseable events:\n%s", body)
	}
}

func TestCalendarUnavailableWithoutFactory(t *testing.T) {
	s := calendarTestServer(t, nil, nil)
	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	if !strings.Contains(rec.Body.String(), "The calendar is unavailable.") {
		t.Errorf("unwired calendar should say unavailable:\n%s", rec.Body.String())
	}
}

func TestCalendarCreateSavesEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Dentist"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
		"timezone":   {"Europe/Lisbon"},
		"location":   {"Clinic"},
		"notes":      {"Bring card"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	if !strings.HasPrefix(fc.put[0].path, "/cal/work/") || !strings.HasSuffix(fc.put[0].path, ".ics") {
		t.Errorf("put path = %q, want a resource under /cal/work/", fc.put[0].path)
	}
	if !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Errorf("response missing the saved notice:\n%s", rec.Body.String())
	}
}

func TestCalendarCreateRejectsMissingTitle(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
	}, calendarUser(), s.handleCalendarSave)

	if len(fc.put) != 0 {
		t.Errorf("put called %d times, want 0", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "Add a title.") {
		t.Errorf("response missing the validation message:\n%s", rec.Body.String())
	}
}

func TestCalendarCreateRejectsBadWindow(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Backwards"},
		"from":       {"2026-05-01T10:00"},
		"to":         {"2026-05-01T09:00"},
	}, calendarUser(), s.handleCalendarSave)

	if len(fc.put) != 0 {
		t.Errorf("put called %d times, want 0", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "The end must be after the start.") {
		t.Errorf("response missing the window validation message:\n%s", rec.Body.String())
	}
}

func TestCalendarEditUpdatesTheResource(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Original", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Renamed"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
	}, calendarUser(), s.handleCalendarSave)

	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	if fc.put[0].path != "/cal/work/e.ics" {
		t.Errorf("put path = %q, want the existing resource", fc.put[0].path)
	}
	if !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Errorf("response missing the saved notice:\n%s", rec.Body.String())
	}
}

// TestCalendarSeriesEditPreservesAuthoredFields proves a whole-series edit
// applies the form's changes onto the parsed master instead of rebuilding it:
// authored EXDATE, STATUS and an unmodelled ORGANIZER survive the write.
func TestCalendarSeriesEditPreservesAuthoredFields(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	extra := "RRULE:FREQ=WEEKLY\r\n" +
		"EXDATE:" + start.AddDate(0, 0, 7).UTC().Format("20060102T150405Z") + "\r\n" +
		"STATUS:TENTATIVE\r\n" +
		"ORGANIZER;CN=Boss:mailto:boss@example.test\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		icsEvent("series-uid", "Series", start, start.Add(time.Hour), extra))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"series-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Renamed series"},
		"from":       {start.UTC().Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).UTC().Format("2006-01-02T15:04")},
		"repeats":    {"FREQ=WEEKLY"},
		"scope":      {"series"},
		"recurring":  {"1"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	master := findEvent(t, fc.put[0].cal, "")
	if master.Props.Get(ical.PropExceptionDates) == nil {
		t.Error("series edit dropped the authored EXDATE")
	}
	if status, err := master.Props.Text(ical.PropStatus); err != nil || status != "TENTATIVE" {
		t.Errorf("STATUS = %q (err %v), want TENTATIVE (authored status must survive)", status, err)
	}
	if master.Props.Get(ical.PropOrganizer) == nil {
		t.Error("series edit dropped the authored ORGANIZER")
	}
	if summary, err := master.Props.Text(ical.PropSummary); err != nil || summary != "Renamed series" {
		t.Errorf("SUMMARY = %q (err %v), want the form's edit", summary, err)
	}
}

// TestCalendarPostSuccessPushesThePageItRerendered pins the response-header
// half of the history rule: a POST that answers with a rebuilt calendar page
// names that page in HX-Push-Url, because a form has no hx-push-url attribute
// to push with. Without it the address bar keeps naming the edit or
// confirmation page the form was posted from, so Back reopens the form the
// user just left and a reload resurrects it. The expected URL is read out of
// the same response's Today control, so the two agree by construction and the
// test cannot race the handler's own midnight.
func TestCalendarPostSuccessPushesThePageItRerendered(t *testing.T) {
	t.Run("save", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token": {"csrf-1"},
			"calendar":   {"/cal/work"},
			"title":      {"One-off"},
			"from":       {"2026-06-01T15:00"},
			"to":         {"2026-06-01T15:30"},
			"timezone":   {"UTC"},
		}, calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		today := html.UnescapeString(attributes(anchorWithID(rec.Body.String(), "calendar-today"))["href"])
		if got := rec.Header().Get("HX-Push-Url"); got != today {
			t.Errorf("HX-Push-Url = %q, want the page the response renders (%q)", got, today)
		}
	})

	t.Run("save keeps the bar on the grid a drag acted in", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token": {"csrf-1"},
			"calendar":   {"/cal/work"},
			"title":      {"Dragged"},
			"from":       {"2026-06-01T15:00"},
			"to":         {"2026-06-01T15:30"},
			"timezone":   {"UTC"},
			"view":       {"week"},
			"date":       {"2026-06-01"},
		}, calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		if got, want := rec.Header().Get("HX-Push-Url"), "/calendar?view=week&date=2026-06-01"; got != want {
			t.Errorf("HX-Push-Url = %q, want %q", got, want)
		}
	})

	t.Run("delete", func(t *testing.T) {
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		start := withinWindow(1, 9)
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
			icsEvent("e", "One-off", start, start.Add(time.Hour), ""))}
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
			"csrf_token": {"csrf-1"},
			"path":       {"/cal/work/e.ics"},
		}, calendarUser(), s.handleCalendarDelete)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		today := html.UnescapeString(attributes(anchorWithID(rec.Body.String(), "calendar-today"))["href"])
		if got := rec.Header().Get("HX-Push-Url"); got != today {
			t.Errorf("HX-Push-Url = %q, want the page the response renders (%q)", got, today)
		}
	})

	t.Run("a save that reopens the form pushes nothing", func(t *testing.T) {
		// The owed-cancellation path re-renders the saved event as an edit: the
		// bar's URL still names that edit page, so pushing the grid would lie.
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		start := withinWindow(1, 9)
		obj := mustObject(t, "/cal/work/e.ics",
			icsEvent("e", "One-off", start, start.Add(time.Hour), ""))
		// An earlier save left a removal-CANCEL undelivered, so this save's
		// success re-renders the event as an edit that owes it.
		calendar.SetPendingCancels(obj.Data, "e", pendingCancels("carol@example.org"))
		fc.objects["/cal/work"] = []calendar.Object{obj}
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token": {"csrf-1"},
			"path":       {"/cal/work/e.ics"},
			"uid":        {"e"},
			"calendar":   {"/cal/work"},
			"title":      {"One-off"},
			"from":       {"2026-06-01T15:00"},
			"to":         {"2026-06-01T15:30"},
			"timezone":   {"UTC"},
		}, calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "cancellation email is still owed") {
			t.Fatalf("the save did not take the owed-cancellation path:\n%s", rec.Body.String())
		}
		if got := rec.Header().Get("HX-Push-Url"); got != "" {
			t.Errorf("HX-Push-Url = %q, want none while the form is re-opened", got)
		}
	})
}

func TestCalendarDeleteRemovesTheEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e", "One-off", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Fatalf("deleted = %v, want [/cal/work/e.ics]", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "Event deleted.") {
		t.Errorf("response missing the deleted notice:\n%s", rec.Body.String())
	}
}

func TestCalendarSaveRejectsBadCSRF(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"wrong"},
		"calendar":   {"/cal/work"},
		"title":      {"Mallory"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(fc.put) != 0 {
		t.Errorf("put called %d times despite bad CSRF", len(fc.put))
	}
}

func TestCalendarDeleteRejectsBadCSRF(t *testing.T) {
	fc := newFakeCalendar()
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"wrong"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("deleted %v despite bad CSRF", fc.deleted)
	}
}

func TestCalendarVisibilityPersistsAndHidesEvents(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar(), personalCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/home"] = []calendar.Object{mustObject(t, "/cal/home/p.ics",
		icsEvent("p", "Birthday", start, start.Add(time.Hour), ""))}
	prefs := &fakeCalendarPrefs{}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, prefs)

	rec := calendarRequest(t, http.MethodPost, "/calendar/visibility", url.Values{
		"csrf_token":    {"csrf-1"},
		"calendar_path": {"/cal/home"},
		"color":         {"#10b981"},
		"visible":       {"0"},
	}, calendarUser(), s.handleCalendarVisibility)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if prefs.saveCalls != 1 {
		t.Fatalf("SaveCalendarPref calls = %d, want 1", prefs.saveCalls)
	}
	if len(prefs.saved) != 1 || prefs.saved[0].Visible || prefs.saved[0].CalendarPath != "/cal/home" {
		t.Fatalf("saved prefs = %+v", prefs.saved)
	}
	// A hidden calendar is not queried and its events do not render.
	if len(fc.queryPaths) != 1 || fc.queryPaths[0] != "/cal/work" {
		t.Errorf("queried %v, want only the visible calendar", fc.queryPaths)
	}
	if strings.Contains(rec.Body.String(), "Birthday") {
		t.Errorf("hidden calendar's events still rendered:\n%s", rec.Body.String())
	}
}

// TestCalendarVisibilityDropsAMalformedColor proves the legend cannot store a
// value it cannot paint: the colour rides in an inline style, and html/template
// rewrites a style value it cannot vouch for to ZgotmplZ, which renders a dot
// with no colour at all. A malformed submission is dropped so the calendar falls
// back to its palette colour, and the visibility half of the preference is still
// saved — refusing the whole toggle would lose the user's actual intent.
func TestCalendarVisibilityDropsAMalformedColor(t *testing.T) {
	for _, color := range []string{"ZgotmplZ", "rgb(1, 2, 3)", "#12345", "red", "#f59e0b;background:url(x)"} {
		t.Run(color, func(t *testing.T) {
			fc := newFakeCalendar()
			fc.calendars = []calendar.Calendar{workCalendar()}
			prefs := &fakeCalendarPrefs{}
			s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, prefs)

			rec := calendarRequest(t, http.MethodPost, "/calendar/visibility", url.Values{
				"csrf_token":    {"csrf-1"},
				"calendar_path": {"/cal/work"},
				"color":         {color},
				"visible":       {"0"},
			}, calendarUser(), s.handleCalendarVisibility)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if len(prefs.saved) != 1 {
				t.Fatalf("saved prefs = %+v, want one", prefs.saved)
			}
			if got := prefs.saved[0].Color; got != "" {
				t.Errorf("saved colour = %q, want it dropped", got)
			}
			if prefs.saved[0].Visible {
				t.Error("the visibility half of the preference was dropped with the colour")
			}
			if body := rec.Body.String(); strings.Contains(body, "ZgotmplZ") {
				t.Errorf("the page rendered ZgotmplZ for --dot:\n%s", body)
			}
		})
	}
}

// TestLegendIgnoresAMalformedSavedColor proves the second half of the guard: a
// preference written before the validation existed (or by another client of the
// store) cannot put ZgotmplZ in a style attribute, because the legend only paints
// a saved colour that is a #rrggbb triple and otherwise keeps the palette's
// deterministic colour. A well-formed saved colour still wins over the palette.
func TestLegendIgnoresAMalformedSavedColor(t *testing.T) {
	calendars := []calendar.Calendar{workCalendar(), personalCalendar()}
	prefs := map[string]store.CalendarPref{
		"/cal/home": {CalendarPath: "/cal/home", Color: "ZgotmplZ", Visible: true},
		"/cal/work": {CalendarPath: "/cal/work", Color: "#10b981", Visible: true},
	}

	legend, colors := legendFor(calendars, prefs)

	for i, want := range []string{"#10b981", paletteColor(1)} {
		if colors[i] != want {
			t.Errorf("colors[%d] = %q, want %q", i, colors[i], want)
		}
		if legend[i].Color != want {
			t.Errorf("legend[%d].Color = %q, want %q", i, legend[i].Color, want)
		}
	}
}

func TestCalendarEditLoadsTheForm(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Standup", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fe.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(body, `name="path" value="/cal/work/e.ics"`) {
		t.Errorf("edit form missing the resource path:\n%s", body)
	}
	if !strings.Contains(body, `value="Standup"`) {
		t.Errorf("edit form missing the event title:\n%s", body)
	}
	if !strings.Contains(body, "/calendar/delete") {
		t.Errorf("edit form missing the delete control:\n%s", body)
	}
}

func TestCalendarEditKeepsOverrides(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	overrideStart := start.Add(24 * time.Hour)
	doc := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		icsVEvent("series", "Series", start, start.Add(time.Hour), "RRULE:FREQ=DAILY;COUNT=3\r\n") +
		icsVEvent("series", "Override", overrideStart, overrideStart.Add(time.Hour),
			"RECURRENCE-ID:"+overrideStart.UTC().Format("20060102T150405Z")+"\r\n") +
		"END:VCALENDAR\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics", doc)}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"series"},
		"calendar":   {"/cal/work"},
		"title":      {"Renamed"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"scope":      {"series"},
		"repeats":    {"FREQ=DAILY;COUNT=3"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 2 {
		t.Fatalf("encoded %d VEVENTs, want the master and its override", len(comps))
	}
	masters, overrides := 0, 0
	for _, comp := range comps {
		if comp.Props.Get(ical.PropRecurrenceID) != nil {
			overrides++
			continue
		}
		masters++
		if got := comp.Props.Get(ical.PropSummary).Value; got != "Renamed" {
			t.Errorf("master SUMMARY = %q, want Renamed", got)
		}
	}
	if masters != 1 || overrides != 1 {
		t.Errorf("encoded master/override counts = %d/%d, want 1/1", masters, overrides)
	}
}

func TestReplaceMasterKeepsOverrides(t *testing.T) {
	overrideTime := withinWindow(2, 9)
	events := []calendar.Event{
		{UID: "s", Summary: "Master"},
		{UID: "s", Summary: "Override", RecurrenceID: overrideTime},
		{UID: "other", Summary: "Other"},
	}
	got := replaceMaster(events, "s")
	if len(got) != 2 {
		t.Fatalf("replaceMaster returned %d events, want 2", len(got))
	}
	if got[0].Summary != "Override" || !got[0].RecurrenceID.Equal(overrideTime) {
		t.Errorf("first kept event = %+v, want the override", got[0])
	}
	if got[1].UID != "other" {
		t.Errorf("second kept event = %+v, want the unrelated event", got[1])
	}
}

func TestMasterEventPrefersTheMaster(t *testing.T) {
	override := calendar.Event{UID: "s", Summary: "Override", RecurrenceID: withinWindow(2, 9)}
	master := calendar.Event{UID: "s", Summary: "Master"}
	got, ok := masterEvent([]calendar.Event{override, master})
	if !ok || got.Summary != "Master" {
		t.Fatalf("masterEvent = %+v, %v; want the master", got, ok)
	}
	if _, ok := masterEvent(nil); ok {
		t.Error("masterEvent(nil) reported an event")
	}
}

func TestCalendarAgendaQueriesTheLiveWindow(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}

	if len(fc.windows) != 1 {
		t.Fatalf("QueryObjects called %d times, want 1", len(fc.windows))
	}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	got := fc.windows[0]
	if !got.from.Equal(today) {
		t.Errorf("query from = %s, want today's midnight %s", got.from, today)
	}
	if want := today.AddDate(0, 0, agendaWindowDays); !got.to.Equal(want) {
		t.Errorf("query to = %s, want %s", got.to, want)
	}
}

func TestCalendarSaveRendersPostMutationAgenda(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	start := withinWindow(1, 9)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Dentist"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
	}, calendarUser(), s.handleCalendarSave)

	body := rec.Body.String()
	if !strings.Contains(body, "Event saved.") {
		t.Fatalf("response missing the saved notice:\n%s", body)
	}
	// The event title alone would also appear in a month grid, so pin the
	// no-view branch to the rendered agenda: its 30-day window label, and no
	// grid table.
	if !strings.Contains(body, "Next 30 days") {
		t.Errorf("save did not render the agenda; the 30-day window label is missing:\n%s", body)
	}
	if strings.Contains(body, `class="calendar-grid" role="table"`) {
		t.Errorf("no-view save rendered the month grid; want the agenda:\n%s", body)
	}
	if !strings.Contains(body, "Dentist") {
		t.Errorf("save rendered the pre-mutation agenda; new event missing:\n%s", body)
	}
}

func TestCalendarDeleteRendersPostMutationAgenda(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Standup", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	body := rec.Body.String()
	if !strings.Contains(body, "Event deleted.") {
		t.Fatalf("response missing the deleted notice:\n%s", body)
	}
	// As for save, absence of the title does not prove the agenda rendered;
	// pin it to the agenda window and off the month grid.
	if !strings.Contains(body, "Next 30 days") {
		t.Errorf("delete did not render the agenda; the 30-day window label is missing:\n%s", body)
	}
	if strings.Contains(body, `class="calendar-grid" role="table"`) {
		t.Errorf("delete rendered the month grid; want the agenda:\n%s", body)
	}
	if strings.Contains(body, "Standup") {
		t.Errorf("delete rendered the pre-mutation agenda; deleted event still present:\n%s", body)
	}
}

func TestCalendarCreateRejectsUnknownRepeat(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Injected"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
		"repeats":    {"FREQ=DAILY\r\nX-INJECTED:1"},
	}, calendarUser(), s.handleCalendarSave)

	if len(fc.put) != 0 {
		t.Errorf("put called %d times, want 0 for an unknown RRULE", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "Choose a valid repeat option.") {
		t.Errorf("response missing the repeat validation message:\n%s", rec.Body.String())
	}
}

func TestCalendarCreateAcceptsOfferedRepeat(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Weekly"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
		"timezone":   {"UTC"},
		"repeats":    {"FREQ=WEEKLY"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || len(fc.put) != 1 {
		t.Fatalf("offered repeat rejected: code=%d puts=%d\n%s", rec.Code, len(fc.put), rec.Body.String())
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 1 || comps[0].Props.Get(ical.PropRecurrenceRule).Value != "FREQ=WEEKLY" {
		t.Errorf("encoded VEVENTs = %+v, want RRULE FREQ=WEEKLY", comps)
	}
}

func TestCalendarEditShowsAuthoredRepeatOption(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		icsEvent("r", "Standup", start, start.Add(time.Hour), "RRULE:FREQ=DAILY;COUNT=3\r\n"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fr.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	if !strings.Contains(rec.Body.String(), `value="FREQ=DAILY;COUNT=3" selected`) {
		t.Errorf("edit form did not keep the authored RRULE as a selected option:\n%s", rec.Body.String())
	}
}

func TestCalendarAllDayEventRoundTrips(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/h.ics",
		icsAllDayEvent("h-uid", "Holiday", "20260501", "20260502"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fh.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	body := rec.Body.String()
	if !strings.Contains(body, `type="date" name="from" value="2026-05-01"`) {
		t.Errorf("all-day edit form did not render a date input:\n%s", body)
	}
	if strings.Contains(body, `type="datetime-local" name="from"`) {
		t.Errorf("all-day edit form still uses datetime-local:\n%s", body)
	}

	rec = calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/h.ics"},
		"uid":        {"h-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Holiday"},
		"all_day":    {"1"},
		"from":       {"2026-05-01"},
		"to":         {"2026-05-02"},
		"timezone":   {"UTC"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("all-day save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 1 {
		t.Fatalf("encoded %d VEVENTs, want 1", len(comps))
	}
	startProp := comps[0].Props.Get(ical.PropDateTimeStart)
	if startProp == nil || startProp.ValueType() != ical.ValueDate || startProp.Value != "20260501" {
		t.Errorf("encoded DTSTART = %+v, want a DATE 20260501", startProp)
	}
}

// recurrenceStamp renders an occurrence's original start the way the agenda
// link and the form carry it.
func recurrenceStamp(t time.Time) string { return t.UTC().Format("20060102T150405Z") }

// recurringResource builds a one-resource series (a master with the given
// RRULE) plus any extra VEVENT blocks.
func recurringResource(uid, summary string, start time.Time, rrule string, extra ...string) string {
	doc := icsEvent(uid, summary, start, start.Add(time.Hour), "RRULE:"+rrule+"\r\n")
	doc = strings.TrimSuffix(doc, "END:VCALENDAR\r\n") + strings.Join(extra, "") + "END:VCALENDAR\r\n"
	return doc
}

// icsAllDayRecurring builds a one-resource all-day series whose instances are
// DATE values, so the recurrence-id round-trip can be exercised on the date
// encoding rather than a UTC stamp.
func icsAllDayRecurring(uid, summary, start, end, rrule string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:" + uid + "\r\n" +
		"DTSTAMP:" + time.Now().UTC().Format("20060102T150405Z") + "\r\n" +
		"DTSTART;VALUE=DATE:" + start + "\r\n" +
		"DTEND;VALUE=DATE:" + end + "\r\n" +
		"SUMMARY:" + summary + "\r\n" +
		"RRULE:" + rrule + "\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n"
}

// findEvent returns the VEVENT component whose RECURRENCE-ID matches want, or
// the master when want is "".
func findEvent(t *testing.T, cal *ical.Calendar, want string) *ical.Component {
	t.Helper()
	for _, comp := range vevents(cal) {
		id := comp.Props.Get(ical.PropRecurrenceID)
		if want == "" {
			if id == nil {
				return comp
			}
			continue
		}
		if id != nil && id.Value == want {
			return comp
		}
	}
	t.Fatalf("no VEVENT with RECURRENCE-ID %q in %d components", want, len(vevents(cal)))
	return nil
}

func TestCalendarEditFormShowsScopePrompt(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fr.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	body := rec.Body.String()
	for _, want := range []string{`name="scope"`, "this occurrence only", "the whole series"} {
		if !strings.Contains(body, want) {
			t.Errorf("recurring edit form missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `name="scope"`) && !strings.Contains(body, `value="series" selected`) {
		t.Errorf("a series-less edit should default to the whole series:\n%s", body)
	}
}

func TestCalendarEditFormHidesScopeForNonRecurring(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e", "One-off", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fe.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	if strings.Contains(rec.Body.String(), `name="scope"`) {
		t.Errorf("non-recurring edit form should not show the scope prompt:\n%s", rec.Body.String())
	}
}

func TestCalendarAgendaLinksOccurrencesToTheirInstance(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	want := "recurrence_id=" + url.QueryEscape(recurrenceStamp(start))
	if !strings.Contains(body, want) {
		t.Errorf("agenda occurrence link missing its instance id %q:\n%s", want, body)
	}
}

func TestCalendarEditOccurrenceFormPrefillsInstance(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	second := start.AddDate(0, 0, 1)
	rec := calendarRequest(t, http.MethodGet,
		"/calendar/event?path=%2Fcal%2Fwork%2Fr.ics&calendar=%2Fcal%2Fwork&recurrence_id="+url.QueryEscape(recurrenceStamp(second)),
		nil, calendarUser(), s.handleCalendarEvent)
	body := rec.Body.String()
	if !strings.Contains(body, `value="occurrence" selected`) {
		t.Errorf("occurrence edit should default to this occurrence:\n%s", body)
	}
	if !strings.Contains(body, `name="recurrence_id" value="`+recurrenceStamp(second)+`"`) {
		t.Errorf("occurrence edit form missing the instance id:\n%s", body)
	}
	if !strings.Contains(body, `name="from" value="`+second.Format("2006-01-02T15:04")+`"`) {
		t.Errorf("occurrence edit form did not prefill the instance time:\n%s", body)
	}
	// The instance carries the series' authored rule in the Recurrence select,
	// so switching the scope to the series edits that rule rather than clearing
	// it.
	if !strings.Contains(body, `value="FREQ=DAILY;COUNT=3" selected`) {
		t.Errorf("occurrence edit form lost the series' authored rule:\n%s", body)
	}
}

func TestCalendarSaveOccurrenceWritesOverride(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	moved := start.Add(2 * time.Hour)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/r.ics"},
		"uid":           {"r"},
		"calendar":      {"/cal/work"},
		"title":         {"Standup (moved)"},
		"from":          {moved.Format("2006-01-02T15:04")},
		"to":            {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":      {"UTC"},
		"recurring":     {"1"},
		"recurrence_id": {recurrenceStamp(start)},
		"scope":         {"occurrence"},
		"repeats":       {"FREQ=DAILY;COUNT=3"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("occurrence save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 2 {
		t.Fatalf("encoded %d VEVENTs, want the master and its override", len(comps))
	}
	master := findEvent(t, fc.put[0].cal, "")
	if got := master.Props.Get(ical.PropSummary).Value; got != "Standup" {
		t.Errorf("master SUMMARY = %q, want the untouched series", got)
	}
	if got := master.Props.Get(ical.PropRecurrenceRule).Value; got != "FREQ=DAILY;COUNT=3" {
		t.Errorf("master RRULE = %q, want the authored rule", got)
	}
	override := findEvent(t, fc.put[0].cal, recurrenceStamp(start))
	if got := override.Props.Get(ical.PropSummary).Value; got != "Standup (moved)" {
		t.Errorf("override SUMMARY = %q", got)
	}
	if override.Props.Get(ical.PropRecurrenceRule) != nil {
		t.Errorf("override should not carry an RRULE")
	}
}

func TestCalendarSaveSeriesRewritesMasterKeepsOverrides(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	overrideStart := start.AddDate(0, 0, 1)
	override := icsVEvent("series", "Override", overrideStart, overrideStart.Add(time.Hour),
		"RECURRENCE-ID:"+recurrenceStamp(overrideStart)+"\r\n")
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		recurringResource("series", "Series", start, "FREQ=DAILY;COUNT=3", override))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"series"},
		"calendar":   {"/cal/work"},
		"title":      {"Series renamed"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"recurring":  {"1"},
		"scope":      {"series"},
		"repeats":    {"FREQ=WEEKLY"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	master := findEvent(t, fc.put[0].cal, "")
	if got := master.Props.Get(ical.PropSummary).Value; got != "Series renamed" {
		t.Errorf("master SUMMARY = %q", got)
	}
	if got := master.Props.Get(ical.PropRecurrenceRule).Value; got != "FREQ=WEEKLY" {
		t.Errorf("master RRULE = %q, want the submitted rule", got)
	}
	findEvent(t, fc.put[0].cal, recurrenceStamp(overrideStart))
}

func TestCalendarDeleteOccurrenceCancelsOnlyThatInstance(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/r.ics"},
		"scope":         {"occurrence"},
		"recurrence_id": {recurrenceStamp(start)},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.deleted) != 0 {
		t.Fatalf("deleting one occurrence removed the resource: %v", fc.deleted)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 2 {
		t.Fatalf("encoded %d VEVENTs, want the master and a cancellation", len(comps))
	}
	cancelled := findEvent(t, fc.put[0].cal, recurrenceStamp(start))
	if got := cancelled.Props.Get(ical.PropStatus); got == nil || got.Value != string(ical.EventCancelled) {
		t.Errorf("override STATUS = %v, want CANCELLED", got)
	}
	if findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropRecurrenceRule) == nil {
		t.Errorf("master lost its RRULE cancelling one occurrence")
	}
}

func TestCalendarDeleteSeriesRemovesResource(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/r.ics"},
		"scope":      {"series"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/r.ics" {
		t.Fatalf("deleted = %v, want the resource", fc.deleted)
	}
	if len(fc.put) != 0 {
		t.Errorf("series delete should remove the resource, not write it")
	}
}

// TestCalendarRepeatedOccurrenceSaveIsIdempotent edits the same instance twice:
// the second save replaces the first override instead of appending a duplicate,
// so the resource holds exactly the master and one override.
func TestCalendarRepeatedOccurrenceSaveIsIdempotent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	save := func(title string) {
		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token":    {"csrf-1"},
			"path":          {"/cal/work/r.ics"},
			"uid":           {"r"},
			"calendar":      {"/cal/work"},
			"title":         {title},
			"from":          {start.Format("2006-01-02T15:04")},
			"to":            {start.Add(time.Hour).Format("2006-01-02T15:04")},
			"timezone":      {"UTC"},
			"recurring":     {"1"},
			"recurrence_id": {recurrenceStamp(start)},
			"scope":         {"occurrence"},
			"repeats":       {"FREQ=DAILY;COUNT=3"},
		}, calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
			t.Fatalf("occurrence save failed: code=%d\n%s", rec.Code, rec.Body.String())
		}
	}
	save("Standup (moved)")
	save("Standup (moved again)")

	if len(fc.put) != 2 {
		t.Fatalf("put called %d times, want 2", len(fc.put))
	}
	comps := vevents(fc.put[1].cal)
	if len(comps) != 2 {
		t.Fatalf("encoded %d VEVENTs after the second save, want the master and one override", len(comps))
	}
	override := findEvent(t, fc.put[1].cal, recurrenceStamp(start))
	if got := override.Props.Get(ical.PropSummary).Value; got != "Standup (moved again)" {
		t.Errorf("override SUMMARY = %q, want the latest edit", got)
	}
}

// TestCalendarDeleteOccurrenceReplacesExistingOverride deletes an instance that
// already carries an override: the override is replaced by a cancellation, not
// duplicated alongside it.
func TestCalendarDeleteOccurrenceReplacesExistingOverride(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	overrideStart := start.AddDate(0, 0, 1)
	override := icsVEvent("r", "Standup (moved)", overrideStart, overrideStart.Add(time.Hour),
		"RECURRENCE-ID:"+recurrenceStamp(overrideStart)+"\r\n")
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3", override))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/r.ics"},
		"scope":         {"occurrence"},
		"recurrence_id": {recurrenceStamp(overrideStart)},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event deleted.") {
		t.Fatalf("delete failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	comps := vevents(fc.put[0].cal)
	if len(comps) != 2 {
		t.Fatalf("encoded %d VEVENTs, want the master and the cancellation", len(comps))
	}
	cancelled := findEvent(t, fc.put[0].cal, recurrenceStamp(overrideStart))
	if got := cancelled.Props.Get(ical.PropStatus); got == nil || got.Value != string(ical.EventCancelled) {
		t.Errorf("override STATUS = %v, want CANCELLED", got)
	}
}

// TestCalendarSeriesEditRejectsMissingScope rejects an edit of a recurring
// event that does not state which instances it applies to, rather than silently
// rewriting the whole series.
func TestCalendarSeriesEditRejectsMissingScope(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/r.ics"},
		"uid":        {"r"},
		"calendar":   {"/cal/work"},
		"title":      {"Standup renamed"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"recurring":  {"1"},
		"repeats":    {"FREQ=DAILY;COUNT=3"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.put) != 0 {
		t.Errorf("put called %d times, want 0 (the edit must be rejected)", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "Choose whether to change") {
		t.Errorf("response missing the scope error:\n%s", rec.Body.String())
	}
}

// TestCalendarDeleteSeriesRejectsMissingScope rejects a delete of a recurring
// event that does not state which instances it applies to, rather than silently
// removing the whole series.
func TestCalendarDeleteSeriesRejectsMissingScope(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/r.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("deleted %v, want none (the delete must be rejected)", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "Choose whether to delete") {
		t.Errorf("response missing the scope error:\n%s", rec.Body.String())
	}
}

// TestCalendarScopeSelectOffersTwoOptions guards against a "this and future"
// regression: an edit on a series offers exactly two scopes.
func TestCalendarScopeSelectOffersTwoOptions(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/event?path=%2Fcal%2Fwork%2Fr.ics&calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarEvent)
	body := rec.Body.String()
	startIdx := strings.Index(body, `name="scope"`)
	if startIdx < 0 {
		t.Fatalf("recurring edit form has no scope select:\n%s", body)
	}
	endIdx := strings.Index(body[startIdx:], "</select>")
	if endIdx < 0 {
		t.Fatalf("scope select is not closed:\n%s", body)
	}
	selectMarkup := body[startIdx : startIdx+endIdx]
	if got := strings.Count(selectMarkup, "<option"); got != 2 {
		t.Errorf("scope select has %d options, want exactly 2:\n%s", got, selectMarkup)
	}
	if !strings.Contains(selectMarkup, `value="occurrence"`) || !strings.Contains(selectMarkup, `value="series"`) {
		t.Errorf("scope select missing the occurrence/series options:\n%s", selectMarkup)
	}
	if strings.Contains(strings.ToLower(selectMarkup), "future") {
		t.Errorf("scope select mentions a future option, which ticket 04 keeps out of scope:\n%s", selectMarkup)
	}
}

// TestCalendarAllDayOccurrenceRoundTrips carries an all-day series' instance
// through the agenda link, the edit form and the override write, checking the
// recurrence id stays a DATE rather than a UTC datetime stamp.
func TestCalendarAllDayOccurrenceRoundTrips(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	first := withinWindow(1, 0)
	firstDate := first.Format("20060102")
	second := first.AddDate(0, 0, 1)
	secondDate := second.Format("20060102")
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/ad.ics",
		icsAllDayRecurring("ad", "Holiday", firstDate, second.Format("20060102"), "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	// The agenda links the second instance with a date recurrence id.
	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, "recurrence_id="+url.QueryEscape(secondDate)) {
		t.Errorf("agenda link missing the all-day recurrence id %q:\n%s", secondDate, body)
	}
	if strings.Contains(body, "recurrence_id="+url.QueryEscape(second.Format(recurrenceIDTimeLayout))) {
		t.Errorf("all-day instance linked with a datetime recurrence id:\n%s", body)
	}

	// The edit form opens the instance and carries the date id back.
	rec = calendarRequest(t, http.MethodGet,
		"/calendar/event?path=%2Fcal%2Fwork%2Fad.ics&calendar=%2Fcal%2Fwork&recurrence_id="+url.QueryEscape(secondDate),
		nil, calendarUser(), s.handleCalendarEvent)
	body = rec.Body.String()
	if !strings.Contains(body, `value="occurrence" selected`) {
		t.Errorf("all-day occurrence edit should default to this occurrence:\n%s", body)
	}
	if !strings.Contains(body, `name="recurrence_id" value="`+secondDate+`"`) {
		t.Errorf("all-day edit form missing the date recurrence id:\n%s", body)
	}
	if !strings.Contains(body, `type="date" name="from" value="`+second.Format("2006-01-02")+`"`) {
		t.Errorf("all-day edit form did not prefill the instance date:\n%s", body)
	}

	// Saving the instance writes a DATE-valued override for that instance.
	rec = calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/ad.ics"},
		"uid":           {"ad"},
		"calendar":      {"/cal/work"},
		"title":         {"Holiday (shifted)"},
		"all_day":       {"1"},
		"from":          {second.Format("2006-01-02")},
		"to":            {second.AddDate(0, 0, 1).Format("2006-01-02")},
		"timezone":      {"UTC"},
		"recurring":     {"1"},
		"recurrence_id": {secondDate},
		"scope":         {"occurrence"},
		"repeats":       {"FREQ=DAILY;COUNT=3"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("all-day occurrence save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	override := findEvent(t, fc.put[0].cal, secondDate)
	idProp := override.Props.Get(ical.PropRecurrenceID)
	if idProp == nil || idProp.ValueType() != ical.ValueDate || idProp.Value != secondDate {
		t.Errorf("encoded RECURRENCE-ID = %+v, want a DATE %s", idProp, secondDate)
	}
	if rule := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropRecurrenceRule); rule == nil || rule.Value != "FREQ=DAILY;COUNT=3" {
		t.Errorf("master lost its RRULE writing an all-day override")
	}
}

func TestCalendarSeriesEditWithoutRepeatsKeepsAuthoredRule(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		recurringResource("s", "Standup", start, "FREQ=WEEKLY;BYDAY=MO;COUNT=5"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	// An unrelated edit: the form does not submit a repeats field at all.
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"s"},
		"calendar":   {"/cal/work"},
		"title":      {"Standup renamed"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"recurring":  {"1"},
		"scope":      {"series"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	rule := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropRecurrenceRule)
	if rule == nil || rule.Value != "FREQ=WEEKLY;BYDAY=MO;COUNT=5" {
		t.Errorf("authored rule dropped on an unrelated edit: %v", rule)
	}
}

func TestCalendarSeriesEditClearsRuleWhenChosen(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		recurringResource("s", "Standup", start, "FREQ=WEEKLY;BYDAY=MO;COUNT=5"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	// The user explicitly picks "does not repeat", which submits repeats="".
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"s"},
		"calendar":   {"/cal/work"},
		"title":      {"Standup"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"recurring":  {"1"},
		"scope":      {"series"},
		"repeats":    {""},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("status = %d\n%s", rec.Code, rec.Body.String())
	}
	if rule := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropRecurrenceRule); rule != nil {
		t.Errorf("choosing \"does not repeat\" should clear the rule, got %q", rule.Value)
	}
}

func TestCalendarCreateAllDayFromDatetimeInputs(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	// A freshly rendered new-event form still uses datetime-local inputs, so
	// checking "All day" submits values carrying a time.
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Holiday"},
		"all_day":    {"1"},
		"from":       {"2026-05-01T09:00"},
		"to":         {"2026-05-01T10:00"},
		"timezone":   {"UTC"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("all-day toggle save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	startProp := vevents(fc.put[0].cal)[0].Props.Get(ical.PropDateTimeStart)
	if startProp == nil || startProp.ValueType() != ical.ValueDate || startProp.Value != "20260501" {
		t.Errorf("encoded DTSTART = %+v, want a DATE 20260501", startProp)
	}
}

func TestRepeatLabelNamesAuthoredRule(t *testing.T) {
	cases := map[string]string{
		"FREQ=WEEKLY;BYDAY=MO":            "weekly on Mon",
		"FREQ=DAILY;COUNT=3":              "daily (3 times)",
		"FREQ=WEEKLY;BYDAY=MO,WE;COUNT=4": "weekly on Mon, Wed (4 times)",
	}
	for rule, want := range cases {
		if got := repeatLabel(rule); got != want {
			t.Errorf("repeatLabel(%q) = %q, want %q", rule, got, want)
		}
	}
}

// TestCalendarAgendaRendersPendingReminders verifies the page exposes pending
// alarms within the 24h horizon as hidden scheduler elements (data-at/title/
// description), and that an alarm outside the horizon is not rendered. The
// consent control lives on the settings page since v1.3, so the calendar ships
// the pending list alone.
func TestCalendarAgendaRendersPendingReminders(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	alarm := "BEGIN:VALARM\r\nACTION:DISPLAY\r\nTRIGGER:-PT15M\r\nDESCRIPTION:Starts soon\r\nEND:VALARM\r\n"

	start := time.Now().UTC().Add(2 * time.Hour).Truncate(time.Minute)
	inside := icsEvent("inside", "Team sync", start, start.Add(time.Hour), alarm)

	far := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)
	outside := icsVEvent("outside", "Far away", far, far.Add(time.Hour), alarm)
	doc := strings.TrimSuffix(inside, "END:VCALENDAR\r\n") + outside + "END:VCALENDAR\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics", doc)}

	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	wantAt := start.Add(-15 * time.Minute).Format(time.RFC3339)
	if !strings.Contains(body, `data-at="`+wantAt+`"`) {
		t.Errorf("reminder element missing data-at=%q:\n%s", wantAt, body)
	}
	if !strings.Contains(body, `data-title="Team sync"`) {
		t.Errorf("reminder element missing its title:\n%s", body)
	}
	if !strings.Contains(body, `data-description="Starts soon"`) {
		t.Errorf("reminder element missing its description:\n%s", body)
	}
	if !strings.Contains(body, "data-reminders") {
		t.Errorf("calendar missing the reminder scheduling container:\n%s", body)
	}
	if !strings.Contains(body, "data-reminders-list") {
		t.Errorf("calendar missing the pending reminder list:\n%s", body)
	}
	if strings.Contains(body, "data-reminders-enable") {
		t.Errorf("calendar should not carry the reminder consent control; it lives in settings:\n%s", body)
	}
	outsideAt := far.Add(-15 * time.Minute).Format(time.RFC3339)
	if strings.Contains(body, `data-at="`+outsideAt+`"`) {
		t.Errorf("alarm outside the 24h horizon was rendered:\n%s", body)
	}
}

// TestSettingsRendersReminderConsent proves the reminder consent control moved
// to the settings page in v1.3: the permission request and its state line are
// settings markup, and the script wires them without a scheduling container
// beside them. It lives here rather than in settings_internal_test.go because
// the reminder split belongs to this ticket.
func TestSettingsRendersReminderConsent(t *testing.T) {
	s := settingsTestServer(t, &fakeSettingsStore{})
	body := settingsGetBody(t, s, settingsUser())

	section := settingsMarkupBetween(t, body, `<section class="settings-reminders panel"`, "</section>")
	for _, want := range []string{
		`aria-labelledby="reminders-title"`,
		`<h2 id="reminders-title">`,
		"Reminders fire while a Squaresphere tab or the installed app is open.",
		`<button type="button" data-reminders-enable hidden>Enable reminders</button>`,
		`<p data-reminders-state hidden></p>`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("settings reminder section missing %q:\n%s", want, section)
		}
	}
	// The state is browser-owned: no form posts it and no scheduling container
	// sits beside it, so the settings page has nothing to schedule.
	for _, unwanted := range []string{"data-reminders-list", `name="reminders`} {
		if strings.Contains(section, unwanted) {
			t.Errorf("settings reminder section carries %q:\n%s", unwanted, section)
		}
	}
}

// TestPendingRemindersHorizonAndOrder pins the (now, now+24h] window and the
// fire-time ordering: an alarm exactly now is excluded, one exactly at the
// horizon is included, and reminders order by fire time rather than by the
// rendered RFC3339 string.
func TestPendingRemindersHorizonAndOrder(t *testing.T) {
	now := time.Date(2026, 3, 15, 8, 0, 0, 0, time.UTC)
	horizon := now.Add(reminderHorizon)
	occurrence := func(at time.Time, title string) calendar.Occurrence {
		return calendar.Occurrence{
			Summary: title,
			Alarms:  []calendar.OccurrenceAlarm{{FireTime: at, Description: title}},
		}
	}

	if got := pendingReminders(occurrence(now, "exactly-now"), now, horizon); len(got) != 0 {
		t.Errorf("alarm exactly at now was included: %+v", got)
	}
	if got := pendingReminders(occurrence(horizon.Add(time.Second), "beyond"), now, horizon); len(got) != 0 {
		t.Errorf("alarm beyond the horizon was included: %+v", got)
	}
	soon := pendingReminders(occurrence(now.Add(time.Hour), "soon"), now, horizon)
	atHorizon := pendingReminders(occurrence(horizon, "at-horizon"), now, horizon)
	if len(soon) != 1 || len(atHorizon) != 1 {
		t.Fatalf("in-window reminders = %d/%d, want 1/1", len(soon), len(atHorizon))
	}

	reminders := append(soon, atHorizon...)
	slices.SortStableFunc(reminders, func(a, b reminderView) int { return a.fireAt.Compare(b.fireAt) })
	if reminders[0].Title != "soon" || reminders[1].Title != "at-horizon" {
		t.Errorf("order = [%s, %s], want [soon, at-horizon]", reminders[0].Title, reminders[1].Title)
	}
}

// TestCalendarOccurrenceWritesKeepReplyLedger proves the RECURRENCE-ID override
// write paths — an occurrence edit and an occurrence delete, both of which
// rebuild the resource from the model — preserve the stored per-attendee reply
// ledger on the master.
func TestCalendarOccurrenceWritesKeepReplyLedger(t *testing.T) {
	start := withinWindow(1, 9)
	applied := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	seed := func(t *testing.T) *fakeCalendar {
		t.Helper()
		fc := newFakeCalendar()
		fc.calendars = []calendar.Calendar{workCalendar()}
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
			icsEvent("r", "Standup", start, start.Add(time.Hour),
				"RRULE:FREQ=DAILY;COUNT=3\r\n"+
					"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
					"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED:mailto:bob@example.net\r\n"+
					"SEQUENCE:2\r\n"))}
		calendar.SetAttendeeResponseRevision(fc.objects["/cal/work"][0].Data, "r", "bob@example.net", 2, applied)
		return fc
	}
	assertKept := func(t *testing.T, fc *fakeCalendar) {
		t.Helper()
		if len(fc.put) == 0 {
			t.Fatal("no write to inspect")
		}
		seq, got, ok := calendar.AttendeeResponseRevision(fc.put[len(fc.put)-1].cal, "r", "bob@example.net")
		if !ok || seq != 2 || !got.Equal(applied) {
			t.Fatalf("reply ledger after the write = (%d, %s, %v), want (2, %s, true)", seq, got, ok, applied)
		}
	}

	t.Run("occurrence save", func(t *testing.T) {
		fc := seed(t)
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
		moved := start.Add(2 * time.Hour)
		rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
			"csrf_token":    {"csrf-1"},
			"path":          {"/cal/work/r.ics"},
			"uid":           {"r"},
			"calendar":      {"/cal/work"},
			"title":         {"Standup (moved)"},
			"from":          {moved.Format("2006-01-02T15:04")},
			"to":            {moved.Add(time.Hour).Format("2006-01-02T15:04")},
			"timezone":      {"UTC"},
			"recurring":     {"1"},
			"recurrence_id": {recurrenceStamp(start)},
			"scope":         {"occurrence"},
			"repeats":       {"FREQ=DAILY;COUNT=3"},
		}, calendarUser(), s.handleCalendarSave)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
			t.Fatalf("occurrence save failed: code=%d\n%s", rec.Code, rec.Body.String())
		}
		assertKept(t, fc)
	})

	t.Run("occurrence delete", func(t *testing.T) {
		fc := seed(t)
		s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
		rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
			"csrf_token":    {"csrf-1"},
			"path":          {"/cal/work/r.ics"},
			"scope":         {"occurrence"},
			"recurrence_id": {recurrenceStamp(start)},
		}, calendarUser(), s.handleCalendarDelete)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event deleted.") {
			t.Fatalf("occurrence delete failed: code=%d\n%s", rec.Code, rec.Body.String())
		}
		assertKept(t, fc)
	})
}

// calendarNavIDs are the seven controls that change the calendar's view or
// period. Each is a history entry of its own, so a test can name them once.
var calendarNavIDs = []string{
	"calendar-prev",
	"calendar-today",
	"calendar-next",
	"calendar-view-agenda",
	"calendar-view-day",
	"calendar-view-week",
	"calendar-view-month",
}

// TestCalendarSwapsTakeFocusAndPushTheirURL proves a calendar period or view
// swap does not drop focus to <body> — the section is marked and each nav
// control carries a stable id, so htmx can restore focus to the equivalent
// control in the new render — and that each control also names its own page in
// history. Without the push the address bar kept the mail page the user
// arrived from, so Back from the calendar fell through to the mailbox.
func TestCalendarSwapsTakeFocusAndPushTheirURL(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if want := `id="calendar" aria-labelledby="calendar-title" data-focus-after-swap`; !strings.Contains(body, want) {
		t.Errorf("calendar missing %q:\n%s", want, body)
	}

	for _, id := range calendarNavIDs {
		anchor := anchorWithID(body, id)
		if anchor == "" {
			t.Fatalf("calendar renders no control with id %q:\n%s", id, body)
		}
		// htmx takes a bare "true" as the URL it requested, so the request and
		// the no-JS href have to be the same page for the pushed entry to be
		// one: /calendar?view=…&amp;date=…, never a fragment route.
		if !strings.Contains(anchor, `hx-push-url="true"`) {
			t.Errorf("calendar control %q does not push a history entry: %s", id, anchor)
		}
		attrs := attributes(anchor)
		href, get := attrs["href"], attrs["hx-get"]
		if href != get {
			t.Errorf("calendar control %q pushes what it requests, so href %q and hx-get %q must agree", id, href, get)
		}
		if !strings.HasPrefix(href, "/calendar?view=") || !strings.Contains(href, "&amp;date=") {
			t.Errorf("calendar control %q does not name a calendar page URL: %q", id, href)
		}
	}
}

// anchorWithID returns the opening tag of the <a> in body that carries id.
func anchorWithID(body, id string) string {
	for _, tag := range strings.Split(body, "<a ")[1:] {
		opening, _, _ := strings.Cut(tag, ">")
		if strings.Contains(opening, `id="`+id+`"`) {
			return opening
		}
	}
	return ""
}

// TestCalendarDeleteConfirmNamesTheEvent pins the ticket v1.6/04 delete flow
// for calendar events: Delete opens a server-rendered confirmation naming the
// event and the permanent effect, and writes nothing until that form is
// submitted. A one-off event needs no scope, so the confirmation offers none.
func TestCalendarDeleteConfirmNamesTheEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e", "One-off", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fe.ics",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`class="calendar confirm-delete"`,
		"data-focus-after-swap",
		`<h2 id="calendar-delete-title" tabindex="-1">`,
		"&ldquo;One-off&rdquo;",
		"permanently deleted",
		"cannot be undone",
		`action="/calendar/delete"`,
		`name="csrf_token" value="csrf-1"`,
		`name="path" value="/cal/work/e.ics"`,
		`href="/calendar/event?calendar=%2Fcal%2Fwork&amp;path=%2Fcal%2Fwork%2Fe.ics"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("delete confirmation missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `name="scope"`) {
		t.Errorf("a one-off event's confirmation asked for a recurrence scope:\n%s", body)
	}
	if len(fc.deleted) != 0 || len(fc.put) != 0 {
		t.Errorf("the confirmation wrote before it was confirmed: deleted=%v put=%d", fc.deleted, len(fc.put))
	}
}

// TestCalendarDeleteConfirmKeepsOccurrenceScope proves an event opened on one
// occurrence confirms with that scope preselected and the instance carried
// through, so the delete stays scoped to the occurrence the user was looking at.
func TestCalendarDeleteConfirmKeepsOccurrenceScope(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		icsEvent("s", "Standup", start, start.Add(time.Hour), "RRULE:FREQ=WEEKLY\r\n"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
	recurrenceID := formatRecurrenceID(start, false)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fs.ics&recurrence_id="+
			url.QueryEscape(recurrenceID),
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`name="scope"`,
		`<option value="occurrence" selected>`,
		`name="recurrence_id" value="` + recurrenceID + `"`,
		"leaves the rest of the series",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("occurrence confirmation missing %q:\n%s", want, body)
		}
	}
	if len(fc.deleted) != 0 || len(fc.put) != 0 {
		t.Errorf("the confirmation wrote before it was confirmed: deleted=%v put=%d", fc.deleted, len(fc.put))
	}
}

// TestCalendarDeleteConfirmDefaultsToTheWholeSeries proves a confirmation
// reached from the series master preselected the broader scope it will state,
// and that the whole-series effect is named.
func TestCalendarDeleteConfirmDefaultsToTheWholeSeries(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		icsEvent("s", "Standup", start, start.Add(time.Hour), "RRULE:FREQ=WEEKLY\r\n"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?path=%2Fcal%2Fwork%2Fs.ics",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	body := rec.Body.String()
	for _, want := range []string{
		`name="scope"`,
		`<option value="series" selected>`,
		`<option value="occurrence" disabled>`,
		"the whole series",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("series confirmation missing %q:\n%s", want, body)
		}
	}
}

// TestCalendarEventFormDeleteOpensTheConfirmation proves the event form's
// Delete control links to the confirmation instead of posting the delete.
func TestCalendarEventFormDeleteOpensTheConfirmation(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e", "One-off", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/event?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fe.ics",
		nil, calendarUser(), s.handleCalendarEvent)

	body := rec.Body.String()
	if !strings.Contains(body, `href="/calendar/delete/confirm?calendar=%2Fcal%2Fwork&amp;path=%2Fcal%2Fwork%2Fe.ics"`) {
		t.Errorf("event form missing the delete confirmation link:\n%s", body)
	}
	if strings.Contains(body, `formaction="/calendar/delete"`) {
		t.Errorf("event form still deletes without confirming:\n%s", body)
	}
}

// TestCalendarDeleteConfirmReportsAnUnknownEvent proves a confirmation for an
// event that cannot be loaded shows the error on the calendar instead of a
// confirmation that would fail when submitted.
func TestCalendarDeleteConfirmReportsAnUnknownEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?path=%2Fcal%2Fwork%2Fmissing.ics",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "could not be loaded") {
		t.Errorf("unknown event not reported:\n%s", body)
	}
	if strings.Contains(body, `id="calendar-delete-title"`) {
		t.Errorf("unknown event still rendered a confirmation:\n%s", body)
	}
}

// TestCalendarDeleteConfirmSubmitsTheSeriesDelete proves the confirmation's
// form carries what the existing delete needs: submitting the series-scoped
// values it renders removes the stored resource and reports it.
func TestCalendarDeleteConfirmSubmitsTheSeriesDelete(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		icsEvent("s", "Standup", start, start.Add(time.Hour), "RRULE:FREQ=WEEKLY\r\n"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/s.ics"},
		"scope":         {"series"},
		"recurrence_id": {""},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/s.ics" {
		t.Fatalf("deleted = %v, want [/cal/work/s.ics]", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "Event deleted.") {
		t.Errorf("response missing the deleted notice:\n%s", rec.Body.String())
	}
}

// TestCalendarWriteBuildsOnePage is ticket 17's reproduction. A write handler
// built the whole agenda before it validated and again after the write: a
// successful save or delete paid two event-window loads over every visible
// calendar, and a rejected one paid a load that existed only to echo the
// message. Each case pins the load count and the branch's rendered text, so the
// fix must remove the duplicate load without changing what the page says.
func TestCalendarWriteBuildsOnePage(t *testing.T) {
	start := withinWindow(1, 9)
	tests := []struct {
		name string
		post func(*Server) *httptest.ResponseRecorder
		// wantLoads is the number of event-window queries the handler may run.
		wantLoads int
		// wantBody are the fragments the rendered page must carry.
		wantBody []string
	}{
		{
			name: "a save that succeeds",
			post: func(s *Server) *httptest.ResponseRecorder {
				return calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
					"csrf_token": {"csrf-1"},
					"calendar":   {"/cal/work"},
					"title":      {"Project sync"},
					"from":       {start.Format("2006-01-02T15:04")},
					"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
					"timezone":   {"UTC"},
				}, calendarUser(), s.handleCalendarSave)
			},
			wantLoads: 1,
			wantBody:  []string{"Event saved.", "Project sync"},
		},
		{
			name: "a save that is rejected",
			post: func(s *Server) *httptest.ResponseRecorder {
				return calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
					"csrf_token": {"csrf-1"},
					"calendar":   {"/cal/work"},
					"title":      {""},
					"from":       {start.Format("2006-01-02T15:04")},
					"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
					"timezone":   {"UTC"},
				}, calendarUser(), s.handleCalendarSave)
			},
			wantLoads: 1,
			wantBody:  []string{"Add a title.", `name="calendar"`},
		},
		{
			name: "a delete that succeeds",
			post: func(s *Server) *httptest.ResponseRecorder {
				return calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
					"csrf_token": {"csrf-1"},
					"path":       {"/cal/work/e.ics"},
					"scope":      {"series"},
				}, calendarUser(), s.handleCalendarDelete)
			},
			wantLoads: 1,
			wantBody:  []string{"Event deleted.", `<section class="calendar" id="calendar"`},
		},
		{
			name: "a delete that is rejected",
			post: func(s *Server) *httptest.ResponseRecorder {
				return calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
					"csrf_token": {"csrf-1"},
				}, calendarUser(), s.handleCalendarDelete)
			},
			wantLoads: 1,
			wantBody:  []string{"No event was selected.", `<section class="calendar" id="calendar"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fc := newFakeCalendar()
			fc.calendars = []calendar.Calendar{workCalendar()}
			fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
				icsEventStamped("e.ics", "Project sync", start, start.Add(time.Hour), "20260601T120000Z", ""))}
			s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, &fakeCalendarPrefs{})
			fc.queryPaths = nil

			rec := tt.post(s)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
			}
			if got := len(fc.queryPaths); got != tt.wantLoads {
				t.Errorf("the handler loaded the event window %d times, want %d", got, tt.wantLoads)
			}
			body := rec.Body.String()
			for _, want := range tt.wantBody {
				if !strings.Contains(body, want) {
					t.Errorf("the page is missing %q:\n%s", want, body)
				}
			}
		})
	}
}
