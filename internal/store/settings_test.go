package store

import (
	"testing"
)

// TestUserSettingsDefaultWhenAbsent proves a user who has never saved settings
// gets the application defaults rather than an error.
func TestUserSettingsDefaultWhenAbsent(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID, err := st.EnsureUser(ctx, "settings-absent@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	got, err := st.GetUserSettings(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserSettings: %v", err)
	}
	want := DefaultUserSettings(userID)
	if got != want {
		t.Errorf("settings = %+v, want %+v", got, want)
	}
}

// TestUserSettingsRoundTrip proves a save is read back unchanged and a second
// save replaces the row instead of appending.
func TestUserSettingsRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID, err := st.EnsureUser(ctx, "settings-roundtrip@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	first := UserSettings{
		UserID:         userID,
		PageSize:       25,
		BodyPreference: "html",
		RemotePolicy:   "allow",
		Timezone:       "Europe/Lisbon",
		ListDensity:    ListDensityCompact,
		Theme:          ThemeDark,
	}
	if err := st.SaveUserSettings(ctx, first); err != nil {
		t.Fatalf("SaveUserSettings: %v", err)
	}
	got, err := st.GetUserSettings(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserSettings: %v", err)
	}
	if got != first {
		t.Errorf("settings = %+v, want %+v", got, first)
	}

	second := UserSettings{
		UserID:         userID,
		PageSize:       10,
		BodyPreference: "plain",
		RemotePolicy:   "never",
		Timezone:       "",
		ListDensity:    ListDensityComfortable,
	}
	if err := st.SaveUserSettings(ctx, second); err != nil {
		t.Fatalf("second SaveUserSettings: %v", err)
	}
	got, err = st.GetUserSettings(ctx, userID)
	if err != nil {
		t.Fatalf("second GetUserSettings: %v", err)
	}
	if got != second {
		t.Errorf("settings after second save = %+v, want %+v", got, second)
	}

	var rows int
	if err := st.pool.QueryRow(ctx, `SELECT count(*) FROM user_settings WHERE user_id = $1`, userID).Scan(&rows); err != nil {
		t.Fatalf("count settings: %v", err)
	}
	if rows != 1 {
		t.Errorf("settings rows = %d, want 1 (upsert)", rows)
	}
}

// TestCalendarPrefsRoundTrip proves a saved preference set is read back and a
// second save replaces the whole set rather than accumulating rows.
func TestCalendarPrefsRoundTrip(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	userID, err := st.EnsureUser(ctx, "calendar-prefs@example.org")
	if err != nil {
		t.Fatalf("EnsureUser: %v", err)
	}

	if got, err := st.GetCalendarPrefs(ctx, userID); err != nil || len(got) != 0 {
		t.Fatalf("empty prefs = %v, %v; want none", got, err)
	}

	first := []CalendarPref{
		{CalendarPath: "/cal/work", Color: "#3b82f6", Visible: true},
		{CalendarPath: "/cal/home", Color: "#10b981", Visible: false},
	}
	for _, p := range first {
		if err := st.SaveCalendarPref(ctx, userID, p); err != nil {
			t.Fatalf("SaveCalendarPref(%s): %v", p.CalendarPath, err)
		}
	}
	got, err := st.GetCalendarPrefs(ctx, userID)
	if err != nil {
		t.Fatalf("GetCalendarPrefs: %v", err)
	}
	// GetCalendarPrefs orders by calendar_path; compare as a set so the test
	// does not pin an incidental insertion order.
	byPath := make(map[string]CalendarPref, len(got))
	for _, p := range got {
		byPath[p.CalendarPath] = p
	}
	if len(got) != 2 {
		t.Fatalf("prefs = %+v, want 2 entries", got)
	}
	for _, want := range first {
		if byPath[want.CalendarPath] != want {
			t.Fatalf("prefs[%s] = %+v, want %+v", want.CalendarPath, byPath[want.CalendarPath], want)
		}
	}

	// A second write for one calendar replaces that row and leaves the other
	// calendar's row alone.
	second := CalendarPref{CalendarPath: "/cal/work", Color: "#ef4444", Visible: true}
	if err := st.SaveCalendarPref(ctx, userID, second); err != nil {
		t.Fatalf("second SaveCalendarPref: %v", err)
	}
	got, err = st.GetCalendarPrefs(ctx, userID)
	if err != nil {
		t.Fatalf("second GetCalendarPrefs: %v", err)
	}
	if len(got) != 2 || got[0].CalendarPath != "/cal/home" || got[1] != second {
		t.Fatalf("prefs after update = %+v, want the home row plus %+v", got, second)
	}
}
