package sqlite

import (
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/push"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// testWindowStart is a fixed instant so the rate-limit tests exercise one
// window without depending on the wall clock.
var testWindowStart = time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)

// TestEnsureUserIsIdempotent pins the user upsert: a second login for an
// existing account reuses the row rather than failing on the UNIQUE constraint.
func TestEnsureUserIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)

	first := newUser(t, st, "alice@example.org")
	second, err := st.EnsureUser(t.Context(), "alice@example.org")
	if err != nil {
		t.Fatalf("second EnsureUser: %v", err)
	}
	if first != second {
		t.Errorf("id = %d then %d, want the same id", first, second)
	}

	u, err := st.GetUser(t.Context(), first)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.Username != "alice@example.org" {
		t.Errorf("Username = %q, want %q", u.Username, "alice@example.org")
	}
}

// TestGetUserUnknownWrapsErrNoRows pins the not-found contract the seam relies
// on rather than a driver-specific error.
func TestGetUserUnknownWrapsErrNoRows(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)

	if _, err := st.GetUser(t.Context(), 4242); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("GetUser(unknown) error = %v, want it to wrap sql.ErrNoRows", err)
	}
}

// TestIncrementFailureAccumulatesWithinWindow pins the counter semantics.
func TestIncrementFailureAccumulatesWithinWindow(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()

	for want := 1; want <= 3; want++ {
		got, err := st.IncrementFailure(ctx, "login:ip:192.0.2.1", testWindowStart)
		if err != nil {
			t.Fatalf("IncrementFailure #%d: %v", want, err)
		}
		if got != want {
			t.Errorf("count = %d, want %d", got, want)
		}
	}

	got, err := st.IncrementFailure(ctx, "login:ip:192.0.2.1", testWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("IncrementFailure next window: %v", err)
	}
	if got != 1 {
		t.Errorf("next-window count = %d, want 1", got)
	}
}

// TestIncrementFailureConcurrentCallsSum pins the atomic upsert: N concurrent
// failures yield a final count of N, with no lost update.
func TestIncrementFailureConcurrentCallsSum(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()

	const calls = 8
	var wg sync.WaitGroup
	errs := make([]error, calls)
	for i := range calls {
		wg.Go(func() { _, errs[i] = st.IncrementFailure(ctx, "login:ip:198.51.100.9", testWindowStart) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("IncrementFailure caller %d: %v", i, err)
		}
	}
	if got, err := st.FailureCount(ctx, "login:ip:198.51.100.9", testWindowStart); err != nil || got != calls {
		t.Errorf("count = (%d, %v), want (%d, nil)", got, err, calls)
	}
}

// TestReleaseFailureUndoesOneReservation pins the release half of the login
// reservation path on the SQLite driver: one release removes a single
// reservation, releasing the last one leaves the window reading zero, and a
// release on an absent window is a no-op rather than an error.
func TestReleaseFailureUndoesOneReservation(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	const key = "login:ip:203.0.113.8"

	for range 3 {
		if _, err := st.IncrementFailure(ctx, key, testWindowStart); err != nil {
			t.Fatalf("IncrementFailure: %v", err)
		}
	}
	if err := st.ReleaseFailure(ctx, key, testWindowStart); err != nil {
		t.Fatalf("ReleaseFailure: %v", err)
	}
	if got, err := st.FailureCount(ctx, key, testWindowStart); err != nil || got != 2 {
		t.Fatalf("FailureCount after release = (%d, %v), want (2, nil)", got, err)
	}
	for range 3 {
		if err := st.ReleaseFailure(ctx, key, testWindowStart); err != nil {
			t.Fatalf("ReleaseFailure to empty: %v", err)
		}
	}
	if got, err := st.FailureCount(ctx, key, testWindowStart); err != nil || got != 0 {
		t.Errorf("FailureCount after releasing all = (%d, %v), want (0, nil)", got, err)
	}
}

// TestFailureCountAndClear pins the read/reset halves the login lockout builds
// on: a window's count is reported, an unknown window reads zero, and clearing
// removes every window for the key.
func TestFailureCountAndClear(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	const key = "login:ip:203.0.113.7"

	if got, err := st.FailureCount(ctx, key, testWindowStart); err != nil || got != 0 {
		t.Fatalf("FailureCount on empty window = (%d, %v), want (0, nil)", got, err)
	}
	for range 3 {
		if _, err := st.IncrementFailure(ctx, key, testWindowStart); err != nil {
			t.Fatalf("IncrementFailure: %v", err)
		}
	}
	if _, err := st.IncrementFailure(ctx, key, testWindowStart.Add(time.Hour)); err != nil {
		t.Fatalf("IncrementFailure next window: %v", err)
	}
	if got, err := st.FailureCount(ctx, key, testWindowStart); err != nil || got != 3 {
		t.Errorf("FailureCount = (%d, %v), want (3, nil)", got, err)
	}
	if err := st.ClearFailures(ctx, key); err != nil {
		t.Fatalf("ClearFailures: %v", err)
	}
	for _, start := range []time.Time{testWindowStart, testWindowStart.Add(time.Hour)} {
		if got, err := st.FailureCount(ctx, key, start); err != nil || got != 0 {
			t.Errorf("FailureCount after clear = (%d, %v), want (0, nil)", got, err)
		}
	}
}

// TestPurgeStaleFailuresKeepsActiveWindow pins the boundary: a long-expired
// window is removed, while one still enforcing a lockout survives.
func TestPurgeStaleFailuresKeepsActiveWindow(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()

	old := testWindowStart.Add(-30 * 24 * time.Hour)
	if _, err := st.IncrementFailure(ctx, "old", old); err != nil {
		t.Fatalf("IncrementFailure old: %v", err)
	}
	if _, err := st.IncrementFailure(ctx, "fresh", testWindowStart); err != nil {
		t.Fatalf("IncrementFailure fresh: %v", err)
	}

	n, err := st.PurgeStaleFailures(ctx, testWindowStart.Add(-24*time.Hour), store.DefaultStaleFailureBatch)
	if err != nil {
		t.Fatalf("PurgeStaleFailures: %v", err)
	}
	if n != 1 {
		t.Errorf("purged = %d, want 1", n)
	}
	if got, err := st.FailureCount(ctx, "fresh", testWindowStart); err != nil || got != 1 {
		t.Errorf("fresh window after purge = (%d, %v), want (1, nil)", got, err)
	}
}

// TestUserSettingsRoundTripAndDefault pins the settings upsert and the
// first-visit default.
func TestUserSettingsRoundTripAndDefault(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	userID := newUser(t, st, "settings@example.org")

	def, err := st.GetUserSettings(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserSettings default: %v", err)
	}
	if want := store.DefaultUserSettings(userID); def != want {
		t.Errorf("default settings = %+v, want %+v", def, want)
	}

	saved := store.UserSettings{
		UserID: userID, PageSize: 25, BodyPreference: "html",
		RemotePolicy: "never", Timezone: "Europe/Lisbon",
	}
	if err := st.SaveUserSettings(ctx, saved); err != nil {
		t.Fatalf("SaveUserSettings: %v", err)
	}
	// A second save replaces the row rather than accumulating history.
	saved.PageSize = 100
	if err := st.SaveUserSettings(ctx, saved); err != nil {
		t.Fatalf("SaveUserSettings second: %v", err)
	}
	got, err := st.GetUserSettings(ctx, userID)
	if err != nil {
		t.Fatalf("GetUserSettings: %v", err)
	}
	if got != saved {
		t.Errorf("settings = %+v, want %+v", got, saved)
	}
}

// TestCalendarPrefUpsert pins that a save writes one row: a second write for a
// calendar replaces that row and leaves every other calendar's row alone.
func TestCalendarPrefUpsert(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	userID := newUser(t, st, "cal@example.org")

	prefs := []store.CalendarPref{
		{CalendarPath: "/cal/a", Color: "#ff0000", Visible: true},
		{CalendarPath: "/cal/b", Color: "", Visible: false},
	}
	for _, p := range prefs {
		if err := st.SaveCalendarPref(ctx, userID, p); err != nil {
			t.Fatalf("SaveCalendarPref(%s): %v", p.CalendarPath, err)
		}
	}
	got, err := st.GetCalendarPrefs(ctx, userID)
	if err != nil {
		t.Fatalf("GetCalendarPrefs: %v", err)
	}
	if len(got) != 2 || got[0] != prefs[0] || got[1] != prefs[1] {
		t.Fatalf("prefs = %+v, want %+v (ordered by path)", got, prefs)
	}

	// A second write for one calendar replaces that row only.
	updated := store.CalendarPref{CalendarPath: "/cal/a", Color: "#00ff00", Visible: false}
	if err := st.SaveCalendarPref(ctx, userID, updated); err != nil {
		t.Fatalf("SaveCalendarPref second: %v", err)
	}
	got, err = st.GetCalendarPrefs(ctx, userID)
	if err != nil {
		t.Fatalf("GetCalendarPrefs second: %v", err)
	}
	if len(got) != 2 || got[0] != updated || got[1] != prefs[1] {
		t.Fatalf("prefs after update = %+v, want the updated first row plus the second", got)
	}
}

// TestIdentitiesRoundTrip pins insert, list, update, and delete scoped to the
// user.
func TestIdentitiesRoundTrip(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	userID := newUser(t, st, "id@example.org")

	inserted, err := st.SaveIdentity(ctx, store.Identity{
		UserID: userID, DisplayName: "Alias", Address: "alias@example.org", ReplyTo: "replies@example.org",
	})
	if err != nil {
		t.Fatalf("SaveIdentity insert: %v", err)
	}
	if inserted.ID == 0 {
		t.Fatalf("SaveIdentity returned id 0")
	}

	updated, err := st.SaveIdentity(ctx, store.Identity{
		ID: inserted.ID, UserID: userID, DisplayName: "Alias 2", Address: "alias@example.org",
	})
	if err != nil {
		t.Fatalf("SaveIdentity update: %v", err)
	}
	if updated.ID != inserted.ID {
		t.Errorf("updated id = %d, want %d", updated.ID, inserted.ID)
	}

	list, err := st.ListIdentities(ctx, userID)
	if err != nil {
		t.Fatalf("ListIdentities: %v", err)
	}
	if len(list) != 1 || list[0].DisplayName != "Alias 2" {
		t.Fatalf("identities = %+v, want the updated row", list)
	}

	if err := st.DeleteIdentity(ctx, userID, inserted.ID); err != nil {
		t.Fatalf("DeleteIdentity: %v", err)
	}
	list, err = st.ListIdentities(ctx, userID)
	if err != nil {
		t.Fatalf("ListIdentities after delete: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("identities after delete = %+v, want none", list)
	}
}

// TestPushSubscribeConflictIsScopedToUser pins the endpoint conflict rule: an
// owner renewing its own endpoint updates the row in place (even with unchanged
// values), while another account naming the same endpoint is refused with
// push.ErrEndpointTaken and leaves the owner's row intact.
func TestPushSubscribeConflictIsScopedToUser(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	ctx := t.Context()
	alice := newUser(t, st, "alice@example.org")
	bob := newUser(t, st, "bob@example.org")

	sub := push.Subscription{
		Endpoint: "https://push.example.org/s/1", P256dh: "k1", Auth: "a1", UserAgent: "ua",
	}
	if err := st.Subscribe(ctx, alice, sub); err != nil {
		t.Fatalf("Subscribe alice: %v", err)
	}
	renewed := sub
	renewed.P256dh, renewed.Auth = "k2", "a2"
	if err := st.Subscribe(ctx, alice, renewed); err != nil {
		t.Fatalf("Subscribe alice renewal: %v", err)
	}
	if err := st.Subscribe(ctx, alice, renewed); err != nil {
		t.Fatalf("Subscribe alice identical renewal: %v", err)
	}

	bobSub := sub
	bobSub.P256dh, bobSub.Auth = "k3", "a3"
	if err := st.Subscribe(ctx, bob, bobSub); !errors.Is(err, push.ErrEndpointTaken) {
		t.Fatalf("Subscribe bob on alice's endpoint error = %v, want ErrEndpointTaken", err)
	}

	aliceSubs, err := st.Subscriptions(ctx, alice)
	if err != nil {
		t.Fatalf("Subscriptions alice: %v", err)
	}
	if len(aliceSubs) != 1 || aliceSubs[0].UserID != alice || aliceSubs[0].P256dh != "k2" {
		t.Errorf("alice subscriptions = %+v, want the renewed row under alice", aliceSubs)
	}
	bobSubs, err := st.Subscriptions(ctx, bob)
	if err != nil {
		t.Fatalf("Subscriptions bob: %v", err)
	}
	if len(bobSubs) != 0 {
		t.Errorf("bob subscriptions = %+v, want none", bobSubs)
	}
}

// TestIdentityDuplicateAddressIsUniqueViolation lives in the external test
// package (sqlite_test) so it can call storage.IsUniqueViolation without an
// import cycle through internal/storage.
