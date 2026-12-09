package store_test

import (
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
)

// TestPoolLimitsFollowsAccountCount pins the derivation: the pool grows with
// the accounts the instance serves, and stops at MaxDerivedConns so one replica
// cannot exhaust Postgres's max_connections.
func TestPoolLimitsFollowsAccountCount(t *testing.T) {
	for _, tc := range []struct {
		accounts  int
		wantMax   int32
		wantMin   int32
		reasoning string
	}{
		{accounts: 1, wantMax: 6, wantMin: 1, reasoning: "base 4 + 2 per account; one warm connection per account"},
		{accounts: 5, wantMax: 14, wantMin: 5, reasoning: "base 4 + 10"},
		{accounts: 20, wantMax: 40, wantMin: 20, reasoning: "44 derived, capped at MaxDerivedConns 40"},
	} {
		gotMax, gotMin := store.PoolLimits(tc.accounts, 0, 0)
		if gotMax != tc.wantMax {
			t.Errorf("%d accounts: MaxConns = %d, want %d (%s)", tc.accounts, gotMax, tc.wantMax, tc.reasoning)
		}
		if gotMin != tc.wantMin {
			t.Errorf("%d accounts: MinConns = %d, want %d (%s)", tc.accounts, gotMin, tc.wantMin, tc.reasoning)
		}
	}
}

// TestPoolLimitsConfiguredBoundsWin proves the configured values bound the
// derivation rather than being overridden by it: max_conns is a ceiling an
// operator sets, and min_conns caps the warm count.
func TestPoolLimitsConfiguredBoundsWin(t *testing.T) {
	gotMax, gotMin := store.PoolLimits(20, 10, 1)
	if gotMax != 10 {
		t.Errorf("MaxConns = %d, want 10 (the configured ceiling, under a derived 40)", gotMax)
	}
	if gotMin != 1 {
		t.Errorf("MinConns = %d, want 1 (the configured cap on the warm count, under a derived 20)", gotMin)
	}

	// A configured minimum above the derived warm count does not raise it, and a
	// configured maximum above the derived size does not either.
	gotMax, gotMin = store.PoolLimits(1, 25, 3)
	if gotMax != 6 || gotMin != 1 {
		t.Errorf("for 1 account with bounds 25/3: MaxConns, MinConns = %d, %d, want 6, 1", gotMax, gotMin)
	}
}

// TestPoolLimitsWithoutAccountSignalKeepsConfigured proves a caller with no
// account count keeps exactly the limits it configured, which is the behaviour
// every deployment had before the derivation existed.
func TestPoolLimitsWithoutAccountSignalKeepsConfigured(t *testing.T) {
	for _, accounts := range []int{0, -1} {
		gotMax, gotMin := store.PoolLimits(accounts, 7, 2)
		if gotMax != 7 || gotMin != 2 {
			t.Errorf("for %d accounts: MaxConns, MinConns = %d, %d, want the configured 7, 2", accounts, gotMax, gotMin)
		}
	}
	if gotMax, gotMin := store.PoolLimits(0, 0, 0); gotMax != 0 || gotMin != 0 {
		t.Errorf("with no signal and no settings: MaxConns, MinConns = %d, %d, want 0, 0 (pgx defaults)", gotMax, gotMin)
	}
}

// TestPoolLimitsIsAFixedPoint proves a re-tune is idempotent: re-deriving from
// the limits an earlier derivation produced yields the same pair, so reopening
// the pool on an account change cannot drift it.
func TestPoolLimitsIsAFixedPoint(t *testing.T) {
	for _, tc := range []struct {
		accounts int
		max      int32
		min      int32
	}{
		{accounts: 1},
		{accounts: 5},
		{accounts: 20},
		{accounts: 20, max: 10, min: 1},
		{accounts: 5, max: 7, min: 2},
	} {
		firstMax, firstMin := store.PoolLimits(tc.accounts, tc.max, tc.min)
		secondMax, secondMin := store.PoolLimits(tc.accounts, firstMax, firstMin)
		if secondMax != firstMax || secondMin != firstMin {
			t.Errorf("re-deriving %d accounts from (%d, %d) gave (%d, %d), want the same pair",
				tc.accounts, firstMax, firstMin, secondMax, secondMin)
		}
	}
}
