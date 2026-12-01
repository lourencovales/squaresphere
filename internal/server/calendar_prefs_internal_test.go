package server

import (
	"context"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// staleReadCalendarPrefs is a CalendarPrefStore whose reads answer from a
// snapshot fixed when the store was built, so two callers that read before
// either write see the same set — the shape two browser tabs toggling two
// calendars have. Writes land in a separate list the test reads back.
type staleReadCalendarPrefs struct {
	snapshot []store.CalendarPref
	written  []store.CalendarPref
}

func (f *staleReadCalendarPrefs) GetCalendarPrefs(context.Context, int64) ([]store.CalendarPref, error) {
	return f.snapshot, nil
}

func (f *staleReadCalendarPrefs) SaveCalendarPrefs(_ context.Context, _ int64, prefs []store.CalendarPref) error {
	f.written = prefs
	return nil
}

// TestTwoCalendarTogglesDoNotLoseEachOther is the reproduction for ticket 15:
// two tabs toggle two different calendars, each starting from the same read of
// the preference set. Replacing the whole set on write makes the later toggle
// resurrect the earlier calendar's old value; one row's write must not touch
// another row.
func TestTwoCalendarTogglesDoNotLoseEachOther(t *testing.T) {
	prefs := &staleReadCalendarPrefs{snapshot: []store.CalendarPref{
		{CalendarPath: "/cal/work", Color: "#3b82f6", Visible: true},
		{CalendarPath: "/cal/home", Color: "#10b981", Visible: true},
	}}
	s := calendarTestServer(t, nil, prefs)
	ctx := t.Context()

	// Tab 1 hides the work calendar; tab 2 hides the home calendar from the
	// same starting set.
	if err := s.mergeCalendarPref(ctx, 1, store.CalendarPref{CalendarPath: "/cal/work", Color: "#3b82f6"}); err != nil {
		t.Fatalf("first mergeCalendarPref: %v", err)
	}
	if err := s.mergeCalendarPref(ctx, 1, store.CalendarPref{CalendarPath: "/cal/home", Color: "#10b981"}); err != nil {
		t.Fatalf("second mergeCalendarPref: %v", err)
	}

	byPath := map[string]store.CalendarPref{}
	for _, p := range prefs.written {
		byPath[p.CalendarPath] = p
	}
	for _, path := range []string{"/cal/work", "/cal/home"} {
		p, ok := byPath[path]
		if !ok {
			t.Fatalf("%s vanished from the store: %+v", path, prefs.written)
		}
		if p.Visible {
			t.Errorf("%s is visible after its toggle was hidden; the other toggle's write replaced the set: %+v", path, prefs.written)
		}
	}
}
