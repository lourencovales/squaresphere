// This file is the calendar counterpart to fakeimap_test.go: an in-memory
// CalDAV server, served by go-webdav's own CalDAV handler, that the real
// internal/calendar client drives with no external service. The internal/calendar
// unit tests already exercise the client against the same library handler; this
// tier is where the discover → create → query → get → put → delete flow runs as
// the CI replacement for the live Radicale integration test.
package faketier

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	ical "github.com/emersion/go-ical"
	gowebdav "github.com/emersion/go-webdav"
	gocaldav "github.com/emersion/go-webdav/caldav"
)

// The fake server paths are shaped so go-webdav's segment-counting handler
// classifies them: /cal is the principal, /cal/users the calendar home, its
// child a calendar, and a child of that a calendar object.
const (
	fakeCalPrincipal = "/cal"
	fakeCalHome      = "/cal/users"
	fakeCalCalendar  = "/cal/users/calendar/"
)

// fakeCalBackend is an in-memory gocaldav.Backend. It is safe for concurrent
// use.
type fakeCalBackend struct {
	mu        sync.Mutex
	calendars []gocaldav.Calendar
	objects   map[string]*ical.Calendar
}

// newFakeCalBackend returns an empty CalDAV backend: no calendars, no objects.
func newFakeCalBackend() *fakeCalBackend {
	return &fakeCalBackend{objects: make(map[string]*ical.Calendar)}
}

func (*fakeCalBackend) CurrentUserPrincipal(context.Context) (string, error) {
	return fakeCalPrincipal, nil
}

func (*fakeCalBackend) CalendarHomeSetPath(context.Context) (string, error) {
	return fakeCalHome, nil
}

func (b *fakeCalBackend) ListCalendars(context.Context) ([]gocaldav.Calendar, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.calendars), nil
}

func (b *fakeCalBackend) GetCalendar(_ context.Context, path string) (*gocaldav.Calendar, error) {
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

func (b *fakeCalBackend) CreateCalendar(_ context.Context, calendar *gocaldav.Calendar) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calendars = append(b.calendars, *calendar)
	return nil
}

func (b *fakeCalBackend) GetCalendarObject(_ context.Context, path string, _ *gocaldav.CalendarCompRequest) (*gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	cal, ok := b.objects[path]
	if !ok {
		return nil, gowebdav.NewHTTPError(http.StatusNotFound, errors.New("no such object"))
	}
	return &gocaldav.CalendarObject{Path: path, ETag: fakeCalETag(cal), Data: cal}, nil
}

func (b *fakeCalBackend) ListCalendarObjects(_ context.Context, path string, _ *gocaldav.CalendarCompRequest) ([]gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.objectsUnder(path), nil
}

func (b *fakeCalBackend) QueryCalendarObjects(_ context.Context, path string, _ *gocaldav.CalendarQuery) ([]gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.objectsUnder(path), nil
}

// objectsUnder returns every stored object under a calendar path. Callers hold
// the lock.
func (b *fakeCalBackend) objectsUnder(path string) []gocaldav.CalendarObject {
	prefix := strings.TrimSuffix(path, "/") + "/"
	out := make([]gocaldav.CalendarObject, 0, len(b.objects))
	for objectPath, cal := range b.objects {
		if !strings.HasPrefix(objectPath, prefix) {
			continue
		}
		out = append(out, gocaldav.CalendarObject{Path: objectPath, ETag: fakeCalETag(cal), Data: cal})
	}
	return out
}

func (b *fakeCalBackend) PutCalendarObject(_ context.Context, path string, calendar *ical.Calendar, _ *gocaldav.PutCalendarObjectOptions) (*gocaldav.CalendarObject, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[path] = calendar
	return &gocaldav.CalendarObject{Path: path, ETag: fakeCalETag(calendar), Data: calendar}, nil
}

func (b *fakeCalBackend) DeleteCalendarObject(_ context.Context, path string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.objects, path)
	return nil
}

// count returns the number of stored objects, for a test's assertions.
func (b *fakeCalBackend) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.objects)
}

// fakeCalETag derives a stable, content-dependent ETag from the first event's
// UID, mirroring how a real server identifies a resource by its UID.
func fakeCalETag(cal *ical.Calendar) string {
	for _, event := range cal.Events() {
		if prop := event.Props.Get(ical.PropUID); prop != nil {
			return `"` + prop.Value + `"`
		}
	}
	return `""`
}

// startFakeCalDAV serves a fresh in-memory CalDAV backend over loopback HTTP and
// returns it with the base URL the calendar client is pointed at.
func startFakeCalDAV(t *testing.T) (*fakeCalBackend, string) {
	t.Helper()
	backend := newFakeCalBackend()
	srv := httptest.NewServer(&gocaldav.Handler{Backend: backend})
	t.Cleanup(srv.Close)
	return backend, srv.URL
}
