package store

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

// windowStart is a fixed instant so the tests exercise one rate-limit window
// without depending on the wall clock.
var testWindowStart = time.Date(2026, time.July, 1, 12, 0, 0, 0, time.UTC)

// TestIncrementFailureAccumulatesWithinWindow pins the counter semantics: each
// failure in the same (key, window) advances the count.
func TestIncrementFailureAccumulatesWithinWindow(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	for want := 1; want <= 3; want++ {
		got, err := st.IncrementFailure(ctx, "login:ip:192.0.2.1", testWindowStart)
		if err != nil {
			t.Fatalf("IncrementFailure #%d: %v", want, err)
		}
		if got != want {
			t.Errorf("count = %d, want %d", got, want)
		}
	}

	// A different window starts its own counter.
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
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	const calls = 12
	var wg sync.WaitGroup
	errs := make([]error, calls)
	for i := range calls {
		wg.Go(func() {
			_, errs[i] = st.IncrementFailure(ctx, "login:ip:198.51.100.9", testWindowStart)
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("IncrementFailure caller %d: %v", i, err)
		}
	}

	var count int
	if err := st.pool.QueryRow(ctx,
		`SELECT count FROM rate_limit WHERE key = $1 AND window_start = $2`,
		"login:ip:198.51.100.9", testWindowStart).Scan(&count); err != nil {
		t.Fatalf("read counter: %v", err)
	}
	if count != calls {
		t.Errorf("count = %d, want %d", count, calls)
	}
}

// TestReleaseFailureUndoesOneReservation pins the release half of the login
// reservation path: one release removes a single reservation, and releasing the
// last one leaves the window reading zero, so an unreachable mail server neither
// counts nor locks a client out. A release on an absent window is a no-op, not
// an error.
func TestReleaseFailureUndoesOneReservation(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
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
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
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

// TestPurgeStaleFailuresKeepsActiveLockout pins the cleanup's boundary: a row
// whose window has long expired is removed, while a row in the window still
// enforcing a lockout survives even though older rows are being swept.
func TestPurgeStaleFailuresKeepsActiveLockout(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now()
	// A lockout that is in force: the window containing now.
	activeWindow := now.Truncate(time.Hour)
	// A window that expired long before the cutoff below.
	staleWindow := activeWindow.Add(-48 * time.Hour)

	if _, err := st.IncrementFailure(ctx, "login:ip:192.0.2.10", activeWindow); err != nil {
		t.Fatalf("IncrementFailure active: %v", err)
	}
	if _, err := st.IncrementFailure(ctx, "login:ip:192.0.2.11", staleWindow); err != nil {
		t.Fatalf("IncrementFailure stale: %v", err)
	}

	// Retain one day, so the active window is inside retention and the stale
	// window is not.
	deleted, err := st.PurgeStaleFailures(ctx, now.Add(-24*time.Hour), 100)
	if err != nil {
		t.Fatalf("PurgeStaleFailures: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1 (only the expired window)", deleted)
	}

	if got, err := st.FailureCount(ctx, "login:ip:192.0.2.10", activeWindow); err != nil || got != 1 {
		t.Errorf("active lockout counter = (%d, %v), want (1, nil) after purge", got, err)
	}
	if got, err := st.FailureCount(ctx, "login:ip:192.0.2.11", staleWindow); err != nil || got != 0 {
		t.Errorf("stale counter = (%d, %v), want (0, nil) after purge", got, err)
	}
}

// TestPurgeStaleFailuresIsBounded proves one call deletes at most limit rows,
// so cleanup can never become an unbounded, lock-heavy delete.
func TestPurgeStaleFailuresIsBounded(t *testing.T) {
	st := testStore(t)
	ctx := t.Context()
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	now := time.Now()
	staleWindow := now.Add(-48 * time.Hour)
	for i := range 5 {
		key := "login:ip:198.51.100." + strconv.Itoa(i)
		if _, err := st.IncrementFailure(ctx, key, staleWindow); err != nil {
			t.Fatalf("IncrementFailure %s: %v", key, err)
		}
	}

	deleted, err := st.PurgeStaleFailures(ctx, now.Add(-24*time.Hour), 2)
	if err != nil {
		t.Fatalf("PurgeStaleFailures: %v", err)
	}
	if deleted != 2 {
		t.Errorf("first bounded delete = %d, want 2", deleted)
	}

	// Repeating in a loop drains the backlog without a single unbounded delete.
	total := deleted
	for deleted == 2 {
		deleted, err = st.PurgeStaleFailures(ctx, now.Add(-24*time.Hour), 2)
		if err != nil {
			t.Fatalf("PurgeStaleFailures repeat: %v", err)
		}
		total += deleted
	}
	if total != 5 {
		t.Errorf("drained %d rows, want 5", total)
	}
}
