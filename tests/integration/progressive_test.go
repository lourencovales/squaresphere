// This file exercises the progressive cold sync (internal/imap/sync.go's
// StartColdSync/FillColdSync) end to end against the provided mail server and
// the local Postgres cluster: it seeds a mailbox larger than one page, paints
// the newest page first, then fills the older pages one at a time, asserting
// the cache grows monotonically and the mailbox index flips from "syncing" to
// complete.
//
// It reuses the shared dev-environment loaders and cache adapters in
// sync_test.go and skips cleanly when the dev environment is absent. It uses
// the test2 lane that sync_test.go already reserves.
package integration

import (
	"context"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// progressiveMailbox is a scratch mailbox this test creates and removes, so it
// never depends on INBOX being empty nor disturbs another lane.
var progressiveMailbox = scratchName("ProgressiveTest")

const (
	// progressiveMessages seeds more than two pages at the progressive page
	// size, so StartColdSync paints page 1 and FillColdSync writes at least two
	// older pages.
	progressiveMessages = 7
	// progressivePageSize forces several pages from a small seed.
	progressivePageSize = 3
)

// TestProgressiveColdSyncPaintsNewestPageThenFills drives the first-paint path:
// StartColdSync writes only the newest page and marks the folder syncing, then
// repeated FillColdSync calls write the older pages and complete the index.
func TestProgressiveColdSyncPaintsNewestPageThenFills(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()
	userID := syncCreateUser(t, pool, "progressive")

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	syncer := imap.NewSyncer(syncEnvelopeStore{repo: envelopes}, syncIndexStore{repo: index})

	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	seed := syncDial(t, host, port, user, pass)
	uids := syncSeedMailbox(t, seed, progressiveMailbox, base, progressiveMessages)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, progressiveMailbox) })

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

	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()

	cs, err := syncer.StartColdSync(ctx, lease, userID, progressiveMailbox, progressivePageSize, imap.BranchRebuild)
	if err != nil {
		t.Fatalf("StartColdSync: %v", err)
	}

	// Page 1 is the newest page: the cache holds only those rows and the index
	// is marked syncing, so a list would show a progress signal, not empty.
	if cs.Exists() != progressiveMessages {
		t.Errorf("Exists after page 1 = %d, want %d", cs.Exists(), progressiveMessages)
	}
	if cs.Cached() != progressivePageSize {
		t.Errorf("Cached after page 1 = %d, want the newest page's %d", cs.Cached(), progressivePageSize)
	}
	if cs.Done() {
		t.Fatal("Done after page 1 = true, want false with older pages still to fill")
	}
	state := progressiveIndex(t, index, ctx, userID)
	if !state.Syncing {
		t.Error("index Syncing = false after page 1; a list would treat the partial cache as complete")
	}
	if state.Exists != progressiveMessages {
		t.Errorf("index Exists = %d, want %d", state.Exists, progressiveMessages)
	}
	progressiveAssertNewestPage(t, envelopes, ctx, userID, state.UIDValidity, uids)

	// Fill the older pages newest-to-oldest until the mailbox is complete.
	for fills := 0; !cs.Done(); fills++ {
		if fills > progressiveMessages {
			t.Fatal("FillColdSync did not finish within a page per message; loop guard hit")
		}
		if _, done, err := syncer.FillColdSync(ctx, lease, cs); err != nil {
			t.Fatalf("FillColdSync: %v", err)
		} else if done != cs.Done() {
			t.Errorf("FillColdSync done = %v, cs.Done() = %v", done, cs.Done())
		}
	}

	if cs.Cached() != progressiveMessages {
		t.Errorf("Cached after fill = %d, want all %d", cs.Cached(), progressiveMessages)
	}
	final := progressiveIndex(t, index, ctx, userID)
	if final.Syncing {
		t.Error("index Syncing = true after fill; the mailbox must be marked complete")
	}
	if final.Exists != progressiveMessages {
		t.Errorf("index Exists = %d, want %d", final.Exists, progressiveMessages)
	}
	progressiveAssertAllCached(t, envelopes, ctx, userID, final.UIDValidity, uids)
}

// progressiveIndex reads the mailbox index the progressive sync maintains.
func progressiveIndex(t *testing.T, index *cache.IndexRepository, ctx context.Context, userID int64) cache.MailboxState {
	t.Helper()
	state, err := index.Get(ctx, userID, progressiveMailbox)
	if err != nil {
		t.Fatalf("index Get: %v", err)
	}
	return state
}

// progressiveAssertNewestPage checks the partial cache holds exactly the newest
// page of uids in newest-first order.
func progressiveAssertNewestPage(t *testing.T, envelopes *cache.EnvelopeRepository, ctx context.Context, userID int64, uidValidity uint32, uids []goimap.UID) {
	t.Helper()
	rows, err := envelopes.List(ctx, userID, progressiveMailbox, uidValidity, progressivePageSize, 0)
	if err != nil {
		t.Fatalf("list after page 1: %v", err)
	}
	if len(rows) != progressivePageSize {
		t.Fatalf("cache holds %d rows after page 1, want %d", len(rows), progressivePageSize)
	}
	for i, row := range rows {
		want := uids[len(uids)-1-i] // ListUIDs is newest-first: the tail of append order
		if row.UID != uint32(want) {
			t.Errorf("cache row %d uid = %d, want newest uid %d", i, row.UID, want)
		}
	}
}

// progressiveAssertAllCached checks every seeded uid reached the cache.
func progressiveAssertAllCached(t *testing.T, envelopes *cache.EnvelopeRepository, ctx context.Context, userID int64, uidValidity uint32, uids []goimap.UID) {
	t.Helper()
	rows, err := envelopes.List(ctx, userID, progressiveMailbox, uidValidity, progressiveMessages, 0)
	if err != nil {
		t.Fatalf("list after fill: %v", err)
	}
	if len(rows) != progressiveMessages {
		t.Fatalf("cache holds %d rows after fill, want %d", len(rows), progressiveMessages)
	}
	present := make(map[uint32]bool, len(rows))
	for _, row := range rows {
		present[row.UID] = true
	}
	for _, uid := range uids {
		if !present[uint32(uid)] {
			t.Errorf("uid %d missing from the cache after fill", uid)
		}
	}
}
