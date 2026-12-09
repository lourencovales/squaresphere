package calendar

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"
	gowebdav "github.com/emersion/go-webdav"
	gocaldav "github.com/emersion/go-webdav/caldav"

	"git.assilvestrar.club/lourenco/squaresphere/internal/dav"
)

// Fake server paths, shaped so the library's segment-counting handler classifies
// them: /cal is the principal, /cal/users the calendar home, a child of it a
// calendar, and a child of that a calendar object.
const (
	principalPath = "/cal"
	homeSetPath   = "/cal/users"
	calendarPath  = "/cal/users/calendar/"
)

// fakeBackend is an in-memory CalDAV backend served through the library's own
// server handler, so the client wrapper is exercised against real DAV
// request/response XML rather than a mock of the wrapper's methods.
type fakeBackend struct {
	mu        sync.Mutex
	calendars []gocaldav.Calendar
	objects   map[string]*ical.Calendar
	// queries records every calendar-query REPORT so a test can prove the
	// client sent the agenda window.
	queries []*gocaldav.CalendarQuery
}

func newFakeBackend() *fakeBackend {
	return &fakeBackend{objects: make(map[string]*ical.Calendar)}
}

func (*fakeBackend) CurrentUserPrincipal(context.Context) (string, error) { return principalPath, nil }

func (*fakeBackend) CalendarHomeSetPath(context.Context) (string, error) { return homeSetPath, nil }

func (b *fakeBackend) ListCalendars(context.Context) ([]gocaldav.Calendar, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calendars), nil
}

func (b *fakeBackend) GetCalendar(_ context.Context, path string) (*gocaldav.Calendar, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range b.calendars {
		if b.calendars[i].Path == path {
			c := b.calendars[i]
			return &c, nil
		}
	}
	return nil, gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such calendar"))
}

func (b *fakeBackend) CreateCalendar(_ context.Context, calendar *gocaldav.Calendar) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calendars = append(b.calendars, *calendar)
	return nil
}

func (b *fakeBackend) GetCalendarObject(_ context.Context, path string, _ *gocaldav.CalendarCompRequest) (*gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cal, ok := b.objects[path]
	if !ok {
		return nil, gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such object"))
	}
	return &gocaldav.CalendarObject{Path: path, ETag: etag(cal), Data: cal}, nil
}

func (b *fakeBackend) ListCalendarObjects(_ context.Context, path string, _ *gocaldav.CalendarCompRequest) ([]gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.objectsForCalendar(path), nil
}

func (b *fakeBackend) QueryCalendarObjects(_ context.Context, path string, query *gocaldav.CalendarQuery) ([]gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.queries = append(b.queries, query)
	return b.objectsForCalendar(path), nil
}

// objectsForCalendar returns every stored object under the calendar path.
// Callers hold the lock.
func (b *fakeBackend) objectsForCalendar(path string) []gocaldav.CalendarObject {
	prefix := strings.TrimSuffix(path, "/") + "/"
	out := make([]gocaldav.CalendarObject, 0, len(b.objects))
	for objectPath, cal := range b.objects {
		if !strings.HasPrefix(objectPath, prefix) {
			continue
		}
		out = append(out, gocaldav.CalendarObject{Path: objectPath, ETag: etag(cal), Data: cal})
	}
	return out
}

func (b *fakeBackend) PutCalendarObject(_ context.Context, path string, calendar *ical.Calendar, _ *gocaldav.PutCalendarObjectOptions) (*gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[path] = calendar
	return &gocaldav.CalendarObject{Path: path, ETag: etag(calendar), Data: calendar}, nil
}

func (b *fakeBackend) DeleteCalendarObject(_ context.Context, path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.objects[path]; !ok {
		// Radicale answers 404 for a DELETE of an object it does not have.
		return gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such object"))
	}
	delete(b.objects, path)
	return nil
}

// lastQuery returns the most recent calendar-query, or nil.
func (b *fakeBackend) lastQuery() *gocaldav.CalendarQuery {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.queries) == 0 {
		return nil
	}
	return b.queries[len(b.queries)-1]
}

func (b *fakeBackend) seed(t *testing.T, path string, cal *ical.Calendar) {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[path] = cal
}

func (b *fakeBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.objects)
}

// etag derives a stable, content-dependent ETag for the fake server.
func etag(cal *ical.Calendar) string {
	for _, event := range cal.Events() {
		if prop := event.Props.Get(ical.PropUID); prop != nil {
			return `"` + prop.Value + `"`
		}
	}
	return `""`
}

// newEventCalendar builds a one-hour VEVENT.
func newEventCalendar(uid, summary string, start time.Time) *ical.Calendar {
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, "-//webmail//test//EN")
	event := ical.NewEvent()
	event.Props.SetText(ical.PropUID, uid)
	event.Props.SetText(ical.PropSummary, summary)
	event.Props.SetDateTime(ical.PropDateTimeStamp, start)
	event.Props.SetDateTime(ical.PropDateTimeStart, start)
	event.Props.SetDateTime(ical.PropDateTimeEnd, start.Add(time.Hour))
	cal.Children = append(cal.Children, event.Component)
	return cal
}

// request records one DAV request a test server handled.
type request struct {
	method string
	path   string
	auth   string
	body   string
}

// fakeServer starts an httptest server for the backend and records the
// requests it received.
type fakeServer struct {
	*httptest.Server
	mu       sync.Mutex
	requests []request
}

// startFakeServer starts a fake CalDAV server. When intercept is non-nil it
// handles every request instead of the library handler, so a test can force
// discovery to fail.
func startFakeServer(t *testing.T, backend *fakeBackend, intercept http.HandlerFunc) *fakeServer {
	t.Helper()
	handler := &gocaldav.Handler{Backend: backend}
	fs := &fakeServer{}
	fs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		// Restore the body for the handler: reading it above would otherwise
		// leave PROPFIND/PUT/REPORT requests with an empty body.
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		fs.mu.Lock()
		fs.requests = append(fs.requests, request{
			method: r.Method,
			path:   r.URL.Path,
			auth:   r.Header.Get("Authorization"),
			body:   string(body),
		})
		fs.mu.Unlock()
		if intercept != nil {
			intercept(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(fs.Close)
	return fs
}

func (fs *fakeServer) bodyFor(method, path string) string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	for _, req := range fs.requests {
		if req.method == method && req.path == path {
			return req.body
		}
	}
	return ""
}

func (fs *fakeServer) lastAuth() string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.requests) == 0 {
		return ""
	}
	return fs.requests[len(fs.requests)-1].auth
}

// TestListCalendarsDiscoversCalendarsWithBasicAuth proves discovery reaches the
// calendar home and that ListCalendars returns the server's calendars,
// authenticating with the session's mail credentials.
func TestListCalendarsDiscoversCalendarsWithBasicAuth(t *testing.T) {
	backend := newFakeBackend()
	backend.calendars = []gocaldav.Calendar{{
		Path: calendarPath, Name: "Default", SupportedComponentSet: []string{ical.CompEvent},
	}}
	fs := startFakeServer(t, backend, nil)

	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	got, err := store.ListCalendars(t.Context())
	if err != nil {
		t.Fatalf("ListCalendars: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("ListCalendars returned %d calendars, want 1", len(got))
	}
	if got[0].Path != calendarPath || got[0].Name != "Default" {
		t.Errorf("calendar = %+v", got[0])
	}
	if !slices.Contains(got[0].SupportedComponentSet, ical.CompEvent) {
		t.Errorf("SupportedComponentSet = %v, want VEVENT", got[0].SupportedComponentSet)
	}

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret"))
	if auth := fs.lastAuth(); auth != wantAuth {
		t.Errorf("Authorization = %q, want %q", auth, wantAuth)
	}
}

// TestListCalendarsCreatesDefaultWhenMissing proves that when no calendar
// exists, ListCalendars creates one with an Extended MKCOL carrying the
// collection + calendar resourcetype and a VEVENT component set, then returns
// it.
func TestListCalendarsCreatesDefaultWhenMissing(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend, nil)

	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	got, err := store.ListCalendars(t.Context())
	if err != nil {
		t.Fatalf("ListCalendars: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("ListCalendars returned %d calendars, want the created default", len(got))
	}
	if got[0].Path != calendarPath {
		t.Errorf("created calendar path = %q, want %q", got[0].Path, calendarPath)
	}

	body := fs.bodyFor("MKCOL", calendarPath)
	if !strings.Contains(body, "collection") || !strings.Contains(body, "calendar") {
		t.Errorf("Extended MKCOL body lacks collection/calendar resourcetype: %s", body)
	}
	if !strings.Contains(body, "supported-calendar-component-set") || !strings.Contains(body, "VEVENT") {
		t.Errorf("Extended MKCOL body lacks the VEVENT component set: %s", body)
	}
	if !strings.Contains(body, "<d:displayname>calendar</d:displayname>") {
		t.Errorf("Extended MKCOL body lacks displayname: %s", body)
	}
}

// TestListCalendarsUsesConfiguredName proves the created collection name comes
// from config rather than the built-in default.
func TestListCalendarsUsesConfiguredName(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend, nil)

	store := NewFactory(fs.URL).WithCalendarName("agenda").ForUser("alice", "s3cret")
	if _, err := store.ListCalendars(t.Context()); err != nil {
		t.Fatalf("ListCalendars: %v", err)
	}
	want := homeSetPath + "/agenda/"
	if body := fs.bodyFor("MKCOL", want); !strings.Contains(body, "<d:displayname>agenda</d:displayname>") {
		t.Errorf("MKCOL body = %q, want displayname agenda", body)
	}
}

// TestQueryObjectsSendsAgendaWindow proves the calendar-query REPORT carries the
// requested time range on the VEVENT comp-filter, and returns the server's
// objects.
func TestQueryObjectsSendsAgendaWindow(t *testing.T) {
	backend := newFakeBackend()
	backend.calendars = []gocaldav.Calendar{{Path: calendarPath, Name: "Default"}}
	start := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	backend.seed(t, calendarPath+"/uid-1.ics", newEventCalendar("uid-1", "Standup", start))

	fs := startFakeServer(t, backend, nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")

	windowStart := start.Add(-time.Hour)
	windowEnd := start.Add(24 * time.Hour)
	objects, err := store.QueryObjects(t.Context(), calendarPath, windowStart, windowEnd)
	if err != nil {
		t.Fatalf("QueryObjects: %v", err)
	}
	if len(objects) != 1 || objects[0].Path != calendarPath+"/uid-1.ics" {
		t.Fatalf("QueryObjects = %+v, want the seeded object", objects)
	}
	if objects[0].ETag != `"uid-1"` {
		t.Errorf("ETag = %q, want \"uid-1\"", objects[0].ETag)
	}

	query := backend.lastQuery()
	if query == nil {
		t.Fatal("no calendar-query reached the backend")
	}
	if query.CompFilter.Name != ical.CompCalendar || len(query.CompFilter.Comps) != 1 {
		t.Fatalf("comp-filter = %+v, want VCALENDAR > VEVENT", query.CompFilter)
	}
	event := query.CompFilter.Comps[0]
	if event.Name != ical.CompEvent {
		t.Errorf("comp-filter child = %q, want VEVENT", event.Name)
	}
	if !event.Start.Equal(windowStart) || !event.End.Equal(windowEnd) {
		t.Errorf("time range = [%v, %v), want [%v, %v)", event.Start, event.End, windowStart, windowEnd)
	}
}

// TestGetPutDeleteRoundTrip proves the object CRUD path: a PUT stores an event,
// a GET reads it back, and a DELETE removes it via the embedded webdav client.
func TestGetPutDeleteRoundTrip(t *testing.T) {
	backend := newFakeBackend()
	backend.calendars = []gocaldav.Calendar{{Path: calendarPath, Name: "Default"}}
	fs := startFakeServer(t, backend, nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	start := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	path := calendarPath + "uid-1.ics"
	written, err := store.PutObject(ctx, path, newEventCalendar("uid-1", "Standup", start))
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}
	if written.Path != path || written.ETag != `"uid-1"` {
		t.Errorf("PutObject = %+v", written)
	}
	if backend.count() != 1 {
		t.Fatalf("backend holds %d objects, want 1", backend.count())
	}

	fetched, err := store.GetObject(ctx, path)
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	if events := fetched.Data.Events(); len(events) != 1 {
		t.Fatalf("GetObject returned %d events, want 1", len(events))
	}

	if err := store.DeleteObject(ctx, path); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	if backend.count() != 0 {
		t.Errorf("backend holds %d objects after delete, want 0", backend.count())
	}
}

// TestListCalendarsFallsBackObservablyWhenDiscoveryFails proves a deployment
// whose endpoint is a direct collection URL still lists a calendar at the
// configured path, and the fallback is logged rather than silent.
func TestListCalendarsFallsBackObservablyWhenDiscoveryFails(t *testing.T) {
	backend := newFakeBackend()
	intercept := func(w http.ResponseWriter, r *http.Request) {
		// Answer discovery's PROPFINDs without a current-user-principal so the
		// client falls back.
		if r.Method == "PROPFIND" {
			w.Header().Set("Content-Type", `application/xml; charset="utf-8"`)
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:"></d:multistatus>`)
			return
		}
		http.NotFound(w, r)
	}
	fs := startFakeServer(t, backend, intercept)

	var logs strings.Builder
	factory := NewFactory(fs.URL + "/cal/").WithLogger(slog.New(slog.NewTextHandler(&logs, nil)))
	store := factory.ForUser("alice", "s3cret")

	got, err := store.ListCalendars(t.Context())
	if err != nil {
		t.Fatalf("ListCalendars: %v", err)
	}
	if len(got) != 1 || got[0].Path != "/cal/" {
		t.Fatalf("fallback calendars = %+v, want the configured path /cal/", got)
	}
	if !strings.Contains(logs.String(), "falling back") {
		t.Errorf("fallback was not logged: %s", logs.String())
	}
}

func TestQueryObjectsRejectsMissingPath(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend(), nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if _, err := store.QueryObjects(t.Context(), "", time.Time{}, time.Time{}); err == nil {
		t.Fatal("QueryObjects: want error for an empty path, got nil")
	}
}

// TestQueryObjectsRejectsInvertedWindow proves an empty or inverted agenda
// window is rejected before any REPORT is sent, matching Expand's contract.
func TestQueryObjectsRejectsInvertedWindow(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend(), nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	end := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	start := end.Add(time.Hour)
	if _, err := store.QueryObjects(t.Context(), calendarPath, start, end); err == nil {
		t.Fatal("QueryObjects: want error for start after end, got nil")
	}
	if _, err := store.QueryObjects(t.Context(), calendarPath, end, end); err == nil {
		t.Fatal("QueryObjects: want error for an empty window, got nil")
	}
}

func TestPutObjectRejectsMissingArguments(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend(), nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if _, err := store.PutObject(t.Context(), "", newEventCalendar("uid-1", "x", time.Time{})); err == nil {
		t.Fatal("PutObject: want error for an empty path, got nil")
	}
	if _, err := store.PutObject(t.Context(), calendarPath+"x.ics", nil); err == nil {
		t.Fatal("PutObject: want error for nil data, got nil")
	}
}

// TestDeleteObjectAlreadyGoneSucceeds covers the phantom-event row: the object
// calendar.go deletes is no longer on the server (404), so the caller's intent —
// the event should not exist — is already satisfied and the delete settles.
func TestDeleteObjectAlreadyGoneSucceeds(t *testing.T) {
	backend := newFakeBackend()
	fs := startFakeServer(t, backend, nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	path := calendarPath + "/uid-gone.ics"
	backend.seed(t, path, newEventCalendar("uid-gone", "Gone", time.Now()))
	backend.mu.Lock()
	delete(backend.objects, path)
	backend.mu.Unlock()

	if err := store.DeleteObject(ctx, path); err != nil {
		t.Fatalf("DeleteObject of an already-gone object = %v, want nil", err)
	}
}

func TestDeleteObjectRejectsMissingPath(t *testing.T) {
	fs := startFakeServer(t, newFakeBackend(), nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	if err := store.DeleteObject(t.Context(), ""); err == nil {
		t.Fatal("DeleteObject: want error for an empty path, got nil")
	}
}

// TestResourcePathsOutsideTheCalendarsAreRejected covers M1 for CalDAV: a
// resource path taken from the request must not reach the DAV client unless it
// lives inside one of the user's own calendars, because go-webdav resolves a
// leading-slash path against the configured DAV host and would otherwise let an
// authenticated user read, overwrite or delete another principal's events with
// their own credentials.
func TestResourcePathsOutsideTheCalendarsAreRejected(t *testing.T) {
	backend := newFakeBackend()
	backend.calendars = []gocaldav.Calendar{{Path: calendarPath, Name: "Default"}}
	fs := startFakeServer(t, backend, nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()

	start := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)
	const inside = calendarPath + "uid-1.ics"
	const outside = "/cal/users/other/uid-2.ics"
	backend.seed(t, inside, newEventCalendar("uid-1", "Standup", start))
	backend.seed(t, outside, newEventCalendar("uid-2", "Theirs", start))

	outsidePaths := map[string]string{
		"sibling principal":         outside,
		"parent of the calendar":    "/cal/users/uid-2.ics",
		"traversal out":             calendarPath + "../other/uid-2.ics",
		"percent-encoded traversal": calendarPath + "%2e%2e%2fother%2fuid-2.ics",
	}
	for name, path := range outsidePaths {
		if _, err := store.GetObject(ctx, path); err == nil {
			t.Errorf("%s: GetObject(%q) = nil error, want a rejection", name, path)
		}
		if _, err := store.PutObject(ctx, path, newEventCalendar("uid-2", "Overwritten", start)); err == nil {
			t.Errorf("%s: PutObject(%q) = nil error, want a rejection", name, path)
		}
		if err := store.DeleteObject(ctx, path); err == nil {
			t.Errorf("%s: DeleteObject(%q) = nil error, want a rejection", name, path)
		}
	}
	if got := backend.count(); got != 2 {
		t.Errorf("backend holds %d objects, want both still there", got)
	}

	// The check must not cost the legitimate case: an in-calendar path still
	// reads, writes and deletes.
	if _, err := store.GetObject(ctx, inside); err != nil {
		t.Fatalf("GetObject of an in-calendar event = %v, want nil", err)
	}
	if _, err := store.PutObject(ctx, calendarPath+"uid-3.ics", newEventCalendar("uid-3", "Mine", start)); err != nil {
		t.Fatalf("PutObject of an in-calendar event = %v, want nil", err)
	}
	if err := store.DeleteObject(ctx, inside); err != nil {
		t.Fatalf("DeleteObject of an in-calendar event = %v, want nil", err)
	}
}

// TestHostileResourceNamesAreRejected names the exact hostile inputs the M1
// guard exists for, one row per shape, and requires the specific
// dav.ErrResourcePathOutsideCollection for every one of GetObject, PutObject and
// DeleteObject. It is written against go-webdav v0.8's ResolveHref: a
// leading-slash path is still taken as absolute against the configured host and
// never re-escaped or normalised, so the guard — not the library — is what keeps
// a request-supplied name inside the user's own calendars.
func TestHostileResourceNamesAreRejected(t *testing.T) {
	backend := newFakeBackend()
	backend.calendars = []gocaldav.Calendar{{Path: calendarPath, Name: "Default"}}
	fs := startFakeServer(t, backend, nil)
	store := NewFactory(fs.URL).ForUser("alice", "s3cret")
	ctx := t.Context()
	start := time.Date(2026, 10, 10, 9, 0, 0, 0, time.UTC)

	const inside = calendarPath + "uid-1.ics"
	backend.seed(t, inside, newEventCalendar("uid-1", "Standup", start))
	backend.seed(t, "/cal/users/other/uid-2.ics", newEventCalendar("uid-2", "Theirs", start))
	before := backend.count()

	hostile := map[string]string{
		"relative traversal":               "../other/uid-2.ics",
		"relative encoded slash":           "..%2f",
		"percent-encoded traversal":        "%2e%2e%2f",
		"double-encoded traversal":         "%252e%252e%252f",
		"absolute URL":                     "https://evil.example/x",
		"absolute path outside a calendar": "/cal/users/other/uid-2.ics",
		"scheme-relative":                  "//evil.example/x",
		"trailing dot-dot":                 inside + "/..",
		"traversal out of the calendar":    "/cal/users/calendar/../other/uid-2.ics",
		"sibling principal, plain path":    "/cal/users/uid-2.ics",
		"home set itself, not a resource":  homeSetPath,
	}
	for name, path := range hostile {
		_, err := store.GetObject(ctx, path)
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: GetObject(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
		_, err = store.PutObject(ctx, path, newEventCalendar("uid-2", "Overwritten", start))
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: PutObject(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
		err = store.DeleteObject(ctx, path)
		if !errors.Is(err, dav.ErrResourcePathOutsideCollection) {
			t.Errorf("%s: DeleteObject(%q) = %v, want dav.ErrResourcePathOutsideCollection", name, path, err)
		}
	}

	// The empty name is refused before discovery even runs; it has its own error.
	if _, err := store.GetObject(ctx, ""); err == nil || !strings.Contains(err.Error(), "must not be empty") {
		t.Errorf(`GetObject("") = %v, want a "must not be empty" rejection`, err)
	}
	if got := backend.count(); got != before {
		t.Errorf("backend holds %d objects after the hostile pass, want %d", got, before)
	}

	// The guard must not become a blanket refusal: a legitimate name and a
	// legitimate object inside a nested collection under the calendar both work.
	for _, path := range []string{inside, calendarPath + "nested/uid-9.ics"} {
		if _, err := store.PutObject(ctx, path, newEventCalendar("uid-9", "Mine", start)); err != nil {
			t.Fatalf("PutObject(%q) = %v, want nil", path, err)
		}
		if _, err := store.GetObject(ctx, path); err != nil {
			t.Fatalf("GetObject(%q) = %v, want nil", path, err)
		}
		if err := store.DeleteObject(ctx, path); err != nil {
			t.Fatalf("DeleteObject(%q) = %v, want nil", path, err)
		}
	}
}
