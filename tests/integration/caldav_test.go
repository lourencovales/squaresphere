package integration

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
)

// TestCalDAVClientRoundTrip is the one check that runs the internal/calendar
// client against the real Radicale deployment named by WEBMAIL_CALDAV_URL (or
// the config default): it discovers the user's calendar, writes a scratch event,
// queries the agenda window, reads it back, edits one occurrence into an
// override, and deletes it. It is the live counterpart to the hermetic
// tests/faketier calendar flow.
//
// It skips cleanly when the server is unavailable (no dev.env, or a network
// error reaching the endpoint); a protocol or credential error is a failure,
// because the endpoint is expected to be reachable when the suite runs.
func TestCalDAVClientRoundTrip(t *testing.T) {
	loadDevEnv(t)
	endpoint := devEnv("SQUARESPHERE_CALDAV_URL")
	if endpoint == "" {
		t.Skipf("SQUARESPHERE_CALDAV_URL is not set; the DAV lanes run against the endpoint a deployment configures, never the build's placeholder default")
	}
	user := requireEnv(t, "SQUARESPHERE_TEST1_USER")
	pass := requireEnv(t, "SQUARESPHERE_TEST1_PASS")

	store := calendar.NewFactory(endpoint).ForUser(user, pass)
	ctx := t.Context()

	calendars, err := store.ListCalendars(ctx)
	if err != nil {
		if caldavUnavailable(err) {
			t.Skipf("CalDAV server %s unavailable: %v", endpoint, err)
		}
		t.Fatalf("CalDAV discovery against %s failed: %v", endpoint, err)
	}
	if len(calendars) == 0 {
		t.Fatalf("CalDAV server %s exposed no calendar", endpoint)
	}
	calPath := calendars[0].Path
	t.Logf("CalDAV calendar discovered at %s (%s)", calPath, calendars[0].Name)

	uid := scratchName("webmail-it")
	resourcePath := strings.TrimSuffix(calPath, "/") + "/" + uid + ".ics"
	// Remove the scratch resource if the test fails before its own delete; the
	// test's context is canceled by cleanup time, so use a fresh bounded one.
	deleted := false
	t.Cleanup(func() {
		if deleted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := store.DeleteObject(cleanupCtx, resourcePath); err != nil {
			t.Logf("cleanup delete %s: %v", resourcePath, err)
		}
	})

	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Minute)
	master := calendar.Event{
		UID:     uid,
		Summary: "webmail integration event",
		Start:   start,
		End:     start.Add(time.Hour),
		RRule:   "FREQ=DAILY;COUNT=3",
	}

	object, err := store.PutObject(ctx, resourcePath, encodeCalDAV(t, master))
	if err != nil {
		t.Fatalf("PutObject create: %v", err)
	}

	objects, err := store.QueryObjects(ctx, calPath, start.Add(-time.Hour), start.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("QueryObjects: %v", err)
	}
	if !containsResource(objects, object.Path) {
		t.Fatalf("QueryObjects did not return the written resource %q", object.Path)
	}

	got, err := store.GetObject(ctx, object.Path)
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	events, err := calendar.ParseCalendar(got.Data, "")
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	if len(events) != 1 || events[0].Summary != "webmail integration event" {
		t.Fatalf("read back %+v, want the written master", events)
	}

	// Edit one occurrence: Radicale stores the master plus the override.
	override := calendar.Event{
		UID:          uid,
		Summary:      "webmail integration event (moved)",
		Start:        start.Add(2 * time.Hour),
		End:          start.Add(3 * time.Hour),
		RRule:        "FREQ=DAILY;COUNT=3",
		RecurrenceID: start,
	}
	if _, err := store.PutObject(ctx, object.Path, encodeCalDAV(t, master, override)); err != nil {
		t.Fatalf("PutObject override: %v", err)
	}
	got, err = store.GetObject(ctx, object.Path)
	if err != nil {
		t.Fatalf("GetObject after override: %v", err)
	}
	if n := len(got.Data.Events()); n != 2 {
		t.Fatalf("resource holds %d VEVENTs after the occurrence edit, want 2", n)
	}

	if err := store.DeleteObject(ctx, object.Path); err != nil {
		t.Fatalf("DeleteObject: %v", err)
	}
	deleted = true
	if _, err := store.GetObject(ctx, object.Path); err == nil {
		t.Errorf("GetObject after delete succeeded, want the resource gone")
	}
	t.Logf("CalDAV create/edit/read/delete round-trip against %s OK", endpoint)
}

// containsResource reports whether objects holds path.
func containsResource(objects []calendar.Object, path string) bool {
	for _, object := range objects {
		if object.Path == path {
			return true
		}
	}
	return false
}

// encodeCalDAV serialises events into the library calendar the store writes,
// through the calendar package's own encoder.
func encodeCalDAV(t *testing.T, events ...calendar.Event) *ical.Calendar {
	t.Helper()
	data, err := calendar.Encode(events)
	if err != nil {
		t.Fatalf("calendar.Encode: %v", err)
	}
	cal, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		t.Fatalf("decode encoded events: %v", err)
	}
	return cal
}

// caldavUnavailable reports whether err is a transport-level failure (DNS,
// connection, timeout) rather than a protocol or credential rejection, so the
// live test can skip when the server simply is not there.
func caldavUnavailable(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}
