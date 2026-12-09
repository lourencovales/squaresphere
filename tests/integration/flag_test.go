// This file exercises the star toggle (internal/imap/flag.go) end to end against
// the provided mail server and the local Postgres cluster: it syncs a mailbox
// cold, sets \Flagged on one message through UID STORE, and asserts the flag
// shows both on the server (FETCH FLAGS) and in the envelope cache, then clears
// it again.
//
// It reuses the shared dev-environment loaders and cache adapters in
// sync_test.go and skips cleanly when the dev environment is absent. It uses the
// test2 lane that sync_test.go already reserves.
package integration

import (
	"context"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// flagMailbox is a scratch mailbox this test creates and removes, so it never
// depends on INBOX being empty nor disturbs another lane.
var flagMailbox = scratchName("FlagTest")

// TestFlaggedStoredAndCached proves a star toggle reaches both the server and
// the envelope cache: after UID STORE \Flagged the message's FETCH FLAGS carry
// \Flagged and the cached bitmask has the bit set, and clearing it reverses
// both.
func TestFlaggedStoredAndCached(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()
	userID := syncCreateUser(t, pool, "flag")

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	store := expungeEnvelopeStore{syncEnvelopeStore{repo: envelopes}}
	syncer := imap.NewSyncer(store, syncIndexStore{repo: index})

	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	seedClient := syncDial(t, host, port, user, pass)
	uids := syncSeedMailbox(t, seedClient, flagMailbox, base, 3)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, flagMailbox) })

	registry, err := imap.NewRegistry(imap.Config{Host: host, Port: port}, imap.RegistryOptions{
		Pool: imap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := registry.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})

	coldLease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire for cold sync: %v", err)
	}
	cold, err := syncer.Sync(ctx, coldLease, userID, flagMailbox, 50)
	coldLease.Release()
	if err != nil {
		t.Fatalf("cold Sync: %v", err)
	}
	if cold.Branch != imap.BranchRebuild || cold.Cached != 3 {
		t.Fatalf("cold sync = %+v, want rebuild caching 3", cold)
	}

	target := uids[1] // the middle message
	setFlagged(t, registry, envelopes, userID, target, true, user, pass)

	// The server reports \Flagged on the message.
	checkClient := syncDial(t, host, port, user, pass)
	if _, err := checkClient.Select(flagMailbox, nil).Wait(); err != nil {
		t.Fatalf("select to check flags: %v", err)
	}
	if !hasFlag(fetchFlags(t, checkClient, target), goimap.FlagFlagged) {
		t.Errorf("FETCH FLAGS for uid %d missing \\Flagged", target)
	}
	// The cache bitmask has the flagged bit set, and only for the target.
	assertCachedFlag(t, envelopes, userID, cold.UIDValidity, uids, target, true)

	// Clearing the star reverses both.
	setFlagged(t, registry, envelopes, userID, target, false, user, pass)
	if hasFlag(fetchFlags(t, checkClient, target), goimap.FlagFlagged) {
		t.Errorf("FETCH FLAGS for uid %d still has \\Flagged after clearing", target)
	}
	assertCachedFlag(t, envelopes, userID, cold.UIDValidity, uids, target, false)
}

// setFlagged borrows a pooled connection and toggles \Flagged on uid.
func setFlagged(t *testing.T, registry *imap.Registry, envelopes *cache.EnvelopeRepository, userID int64, uid goimap.UID, flagged bool, user, pass string) {
	t.Helper()
	lease, err := registry.Acquire(t.Context(), user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	if err := imap.NewFlagger(envelopes).SetFlagged(t.Context(), lease, userID, flagMailbox, uint32(uid), flagged); err != nil {
		t.Fatalf("SetFlagged(%v): %v", flagged, err)
	}
}

// assertCachedFlag checks that exactly the target row's \Flagged bit matches
// want across every cached UID.
func assertCachedFlag(t *testing.T, envelopes *cache.EnvelopeRepository, userID int64, uidValidity uint32, uids []goimap.UID, target goimap.UID, want bool) {
	t.Helper()
	rows, err := envelopes.List(context.Background(), userID, flagMailbox, uidValidity, 10, 0)
	if err != nil {
		t.Fatalf("list cache: %v", err)
	}
	if len(rows) != len(uids) {
		t.Fatalf("cache holds %d rows, want %d", len(rows), len(uids))
	}
	for _, row := range rows {
		got := row.Flags&imap.FlagFlagged != 0
		wantRow := got
		if goimap.UID(row.UID) == target {
			wantRow = want
		}
		if got != wantRow {
			t.Errorf("cached uid %d flagged = %v, want %v", row.UID, got, wantRow)
		}
	}
}
