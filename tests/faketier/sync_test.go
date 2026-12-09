// This file exercises the cold initial sync (internal/imap/sync.go) against the
// in-process fake server, with in-memory envelope/index stores in place of the
// Postgres repositories. It seeds a mailbox with more than two pages of
// messages, syncs it cold, and asserts every message is cached newest-first
// with the mailbox bookkeeping recorded.
package faketier

import (
	"fmt"
	"testing"
	"time"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// syncMessageCount seeds more than two pages at syncPageSize so the paging
// cursor is exercised across a page boundary.
const (
	syncMessageCount = 120
	syncPageSize     = 50
)

// TestInitialSyncPaginates syncs a seeded mailbox cold and checks the cache
// holds every message in newest-first order with the index marked complete.
func TestInitialSyncPaginates(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, "SyncTest")
	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	uids := make([]uint32, 0, syncMessageCount)
	for i := range syncMessageCount {
		raw := syncMessage(i, base.Add(time.Duration(i)*time.Minute))
		uids = append(uids, uint32(fake.appendMessage(t, seed, "SyncTest", base.Add(time.Duration(i)*time.Minute), raw)))
	}

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	envelopes := newMemEnvelopes()
	index := newMemIndex()
	syncer := webimap.NewSyncer(envelopes, index)

	const userID = 1
	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	result, err := syncer.Sync(ctx, lease, userID, "SyncTest", syncPageSize)
	lease.Release()
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if result.Branch != webimap.BranchRebuild {
		t.Errorf("branch = %s, want rebuild", result.Branch)
	}
	if result.Exists != syncMessageCount || result.Cached != syncMessageCount {
		t.Errorf("result = %+v, want exists and cached %d", result, syncMessageCount)
	}

	rows := envelopes.list(userID, "SyncTest")
	if len(rows) != syncMessageCount {
		t.Fatalf("cached %d envelopes, want %d", len(rows), syncMessageCount)
	}
	// APPEND assigns ascending UIDs; newest-first is their reverse.
	for i, row := range rows {
		want := uids[syncMessageCount-1-i]
		if row.UID != want {
			t.Fatalf("row %d uid = %d, want %d (newest-first order)", i, row.UID, want)
		}
	}

	state, err := index.Get(ctx, userID, "SyncTest")
	if err != nil {
		t.Fatalf("index Get: %v", err)
	}
	if state.UIDValidity != result.UIDValidity || state.Exists != syncMessageCount || state.Syncing {
		t.Errorf("index = %+v, want uidvalidity %d, exists %d, not syncing", state, result.UIDValidity, syncMessageCount)
	}
}

// syncMessage builds a deterministic message with subject "Sync message %03d".
func syncMessage(i int, when time.Time) []byte {
	return fmt.Appendf(nil,
		"From: Sender %d <sender%d@example.test>\r\n"+
			"To: %s\r\n"+
			"Subject: Sync message %03d\r\n"+
			"Date: %s\r\n"+
			"Message-ID: <sync-%03d@example.test>\r\n"+
			"\r\n"+
			"body %d\r\n",
		i, i, fakeUser, i, when.Format(time.RFC1123Z), i, i)
}
