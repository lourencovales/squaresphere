package server

import (
	"context"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// toggledCalendarPrefs is a CalendarPrefStore that writes one row per call, the
// way both dialects' upsert does, so the test reads back the set the two
// toggles actually left behind.
type toggledCalendarPrefs struct {
	stored []store.CalendarPref
}

func (f *toggledCalendarPrefs) GetCalendarPrefs(context.Context, int64) ([]store.CalendarPref, error) {
	return f.stored, nil
}

func (f *toggledCalendarPrefs) SaveCalendarPref(_ context.Context, _ int64, pref store.CalendarPref) error {
	for i, p := range f.stored {
		if p.CalendarPath == pref.CalendarPath {
			f.stored[i] = pref
			return nil
		}
	}
	f.stored = append(f.stored, pref)
	return nil
}

// TestTwoCalendarTogglesDoNotLoseEachOther is the reproduction for ticket 15:
// two tabs toggle two different calendars, each starting from the same read of
// the preference set. Replacing the whole set on write makes the later toggle
// resurrect the earlier calendar's old value; one row's write must not touch
// another row.
func TestTwoCalendarTogglesDoNotLoseEachOther(t *testing.T) {
	prefs := &toggledCalendarPrefs{stored: []store.CalendarPref{
		{CalendarPath: "/cal/work", Color: "#3b82f6", Visible: true},
		{CalendarPath: "/cal/home", Color: "#10b981", Visible: true},
	}}
	s := calendarTestServer(t, nil, prefs)
	ctx := t.Context()

	// Tab 1 hides the work calendar; tab 2 hides the home calendar. Each toggle
	// is one row's write, so neither can resurrect the other's old value.
	if err := s.mergeCalendarPref(ctx, 1, store.CalendarPref{CalendarPath: "/cal/work", Color: "#3b82f6"}); err != nil {
		t.Fatalf("first mergeCalendarPref: %v", err)
	}
	if err := s.mergeCalendarPref(ctx, 1, store.CalendarPref{CalendarPath: "/cal/home", Color: "#10b981"}); err != nil {
		t.Fatalf("second mergeCalendarPref: %v", err)
	}

	byPath := map[string]store.CalendarPref{}
	for _, p := range prefs.stored {
		byPath[p.CalendarPath] = p
	}
	for _, path := range []string{"/cal/work", "/cal/home"} {
		p, ok := byPath[path]
		if !ok {
			t.Fatalf("%s vanished from the store: %+v", path, prefs.stored)
		}
		if p.Visible {
			t.Errorf("%s is visible after its toggle was hidden; the other toggle's write replaced the set: %+v", path, prefs.stored)
		}
	}
}
