// This file exercises incremental sync (internal/imap/sync.go and
// incremental.go) end to end against the provided mail server and the local
// Postgres cluster: it syncs a mailbox cold, mutates it from a second
// connection (an append plus a flag change), re-syncs, and asserts the second
// sync took the patch branch and fetched only the delta.
//
// It reuses the shared dev-environment loaders and cache adapters in
// sync_test.go and skips cleanly when the dev environment is absent. It uses
// the test2 lane that sync_test.go already reserves.
package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// incSyncMailbox is a scratch mailbox this test creates and removes, so it
// never depends on INBOX being empty nor disturbs another lane.
var incSyncMailbox = scratchName("IncSyncTest")

// incSyncSeeded is the number of messages the cold sync caches. It is large
// enough that a full re-fetch would be visibly more than the two-message delta.
const incSyncSeeded = 5

// TestIncrementalSyncPatchesDelta proves the reopen path patches only what
// changed: after an external append and a flag change, the second sync takes
// the patch branch, caches exactly those two rows, and reflects the new flag.
func TestIncrementalSyncPatchesDelta(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()
	userID := syncCreateUser(t, pool, "incsync")

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	syncer := imap.NewSyncer(syncEnvelopeStore{repo: envelopes}, syncIndexStore{repo: index})

	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	seedClient := syncDial(t, host, port, user, pass)
	initialUIDs := syncSeedMailbox(t, seedClient, incSyncMailbox, base, incSyncSeeded)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, incSyncMailbox) })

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

	// First sync: a cold rebuild of the seeded mailbox.
	cold, err := incSyncRun(ctx, registry, syncer, user, pass, userID)
	if err != nil {
		t.Fatalf("cold Sync: %v", err)
	}
	if cold.Branch != imap.BranchRebuild || cold.Cached != incSyncSeeded {
		t.Fatalf("cold sync = %+v, want rebuild caching %d", cold, incSyncSeeded)
	}

	// Mutate from a second connection: append one message and flag an existing
	// one. Both bump the mailbox's mod-sequence above the cached HIGHESTMODSEQ.
	appendedUID, flaggedUID := incSyncMutate(t, host, port, user, pass, base, initialUIDs[0])

	// Re-sync: only the append and the flag change should be fetched.
	inc, err := incSyncRun(ctx, registry, syncer, user, pass, userID)
	if err != nil {
		t.Fatalf("incremental Sync: %v", err)
	}
	if inc.Branch != imap.BranchPatch {
		t.Fatalf("branch = %v, want patch", inc.Branch)
	}
	if inc.Exists != incSyncSeeded+1 {
		t.Errorf("exists = %d, want %d after the append", inc.Exists, incSyncSeeded+1)
	}
	if inc.Cached != 2 {
		t.Errorf("cached %d rows, want only the 2 changed (append + flag), not the whole mailbox", inc.Cached)
	}

	all, err := envelopes.List(ctx, userID, incSyncMailbox, inc.UIDValidity, incSyncSeeded+1, 0)
	if err != nil {
		t.Fatalf("list cache: %v", err)
	}
	if len(all) != incSyncSeeded+1 {
		t.Fatalf("cache holds %d rows, want %d", len(all), incSyncSeeded+1)
	}

	flagged, ok := incSyncFind(all, flaggedUID)
	if !ok {
		t.Fatalf("flagged uid %d missing from cache", flaggedUID)
	}
	if flagged.Flags&imap.FlagFlagged == 0 {
		t.Errorf("uid %d flags = %d, want \\Flagged reflected", flaggedUID, flagged.Flags)
	}
	if _, ok := incSyncFind(all, appendedUID); !ok {
		t.Errorf("appended uid %d missing from cache", appendedUID)
	}
}

// incSyncRun checks a connection out of the registry, syncs the scratch
// mailbox, and releases the connection.
func incSyncRun(ctx context.Context, registry *imap.Registry, syncer *imap.Syncer, user, pass string, userID int64) (imap.SyncResult, error) {
	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		return imap.SyncResult{}, err
	}
	defer lease.Release()
	return syncer.Sync(ctx, lease, userID, incSyncMailbox, 50)
}

// incSyncMutate APPENDs one message and adds \Flagged to flagUID from a second
// connection, returning the appended message's UID.
func incSyncMutate(t *testing.T, host string, port int, user, pass string, base time.Time, flagUID goimap.UID) (appended, flagged goimap.UID) {
	t.Helper()
	c := syncDial(t, host, port, user, pass)
	if _, err := c.Select(incSyncMailbox, nil).Wait(); err != nil {
		t.Fatalf("select for mutation: %v", err)
	}

	when := base.Add(time.Hour)
	raw := fmt.Appendf(nil,
		"From: Sender <sender@example.test>\r\n"+
			"To: test2@assilvestrar.club\r\n"+
			"Subject: Incremental append\r\n"+
			"Date: %s\r\n"+
			"Message-ID: <incsync-append@example.test>\r\n"+
			"\r\n"+
			"body\r\n", when.Format(time.RFC1123Z))
	cmd := c.Append(incSyncMailbox, int64(len(raw)), &goimap.AppendOptions{Time: when})
	if _, err := cmd.Write(raw); err != nil {
		t.Fatalf("append write: %v", err)
	}
	if err := cmd.Close(); err != nil {
		t.Fatalf("append close: %v", err)
	}
	data, err := cmd.Wait()
	if err != nil {
		t.Fatalf("append wait: %v", err)
	}

	set := goimap.UIDSetNum(flagUID)
	if _, err := c.Store(set, &goimap.StoreFlags{
		Op:     goimap.StoreFlagsAdd,
		Flags:  []goimap.Flag{goimap.FlagFlagged},
		Silent: true,
	}, nil).Collect(); err != nil {
		t.Fatalf("flag uid %d: %v", flagUID, err)
	}
	return data.UID, flagUID
}

// incSyncFind returns the cached envelope for uid.
func incSyncFind(all []cache.Envelope, uid goimap.UID) (cache.Envelope, bool) {
	for _, e := range all {
		if e.UID == uint32(uid) {
			return e, true
		}
	}
	return cache.Envelope{}, false
}
