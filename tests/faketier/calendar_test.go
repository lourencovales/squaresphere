// Calendar tests for the fake tier: the real internal/calendar client driven
// against the in-process CalDAV server in fakecaldav_test.go, so CI exercises
// the discover/create/query/get/put/delete paths without Radicale.
package faketier

import (
	"bytes"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
)

// TestCalendarClientRoundTrip drives the calendar client end to end against the
// in-process CalDAV server: it discovers a calendar (creating the default),
// writes an event, queries the agenda window, reads it back, edits one
// occurrence into an override, and deletes the resource.
func TestCalendarClientRoundTrip(t *testing.T) {
	backend, url := startFakeCalDAV(t)
	store := calendar.NewFactory(url).ForUser("alice", "s3cret")
	ctx := t.Context()

	// No calendar exists, so ListCalendars creates the configured default.
	calendars, err := store.ListCalendars(ctx)
	if err != nil {
		t.Fatalf("ListCalendars: %v", err)
	}
	if len(calendars) != 1 {
		t.Fatalf("ListCalendars returned %d calendars, want the created default", len(calendars))
	}
	calPath := calendars[0].Path

	start := time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC)
	master := calendar.Event{
		UID:     "uid-1",
		Summary: "Standup",
		Start:   start,
		End:     start.Add(time.Hour),
		RRule:   "FREQ=DAILY;COUNT=3",
	}
	object, err := store.PutObject(ctx, calPath+"uid-1.ics", encodeCalendar(t, master))
	if err != nil {
		t.Fatalf("PutObject: %v", err)
	}

	objects, err := store.QueryObjects(ctx, calPath, start.Add(-time.Hour), start.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("QueryObjects: %v", err)
	}
	if len(objects) != 1 || objects[0].Path != object.Path {
		t.Fatalf("QueryObjects = %+v, want the written resource %q", objects, object.Path)
	}

	got, err := store.GetObject(ctx, object.Path)
	if err != nil {
		t.Fatalf("GetObject: %v", err)
	}
	events, err := calendar.ParseCalendar(got.Data, "")
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	if len(events) != 1 || events[0].Summary != "Standup" || events[0].RRule != "FREQ=DAILY;COUNT=3" {
		t.Fatalf("read back %+v, want the written master", events)
	}

	// Edit one occurrence: the resource becomes the master plus a
	// RECURRENCE-ID override, and both survive the round-trip.
	override := calendar.Event{
		UID:          "uid-1",
		Summary:      "Standup (moved)",
		Start:        start.Add(2 * time.Hour),
		End:          start.Add(3 * time.Hour),
		RRule:        "FREQ=DAILY;COUNT=3",
		RecurrenceID: start,
	}
	if _, err := store.PutObject(ctx, object.Path, encodeCalendar(t, master, override)); err != nil {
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
	if n := backend.count(); n != 0 {
		t.Errorf("backend holds %d objects after delete, want 0", n)
	}
}

// encodeCalendar serialises events into the library calendar type the store
// takes, going through the calendar package's own encoder so the store's
// serialiser is exercised too.
func encodeCalendar(t *testing.T, events ...calendar.Event) *ical.Calendar {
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
