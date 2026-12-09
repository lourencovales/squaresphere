// This file exercises message deletion (internal/imap/delete.go) end to end
// against the provided mail server and the local Postgres cluster: it syncs a
// mailbox cold, deletes one message through UID EXPUNGE, and asserts the message
// disappears from both the server's SELECT EXISTS and the envelope cache.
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

// expungeMailbox is a scratch mailbox this test creates and removes, so it never
// depends on INBOX being empty nor disturbs another lane.
var expungeMailbox = scratchName("ExpungeTest")

// TestDeleteExpungesAndDropsCacheRow proves a deleted message leaves both the
// mailbox and the envelope cache: after UID EXPUNGE the server reports one fewer
// message and the cached row keyed by that UID is gone.
func TestDeleteExpungesAndDropsCacheRow(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()
	userID := syncCreateUser(t, pool, "expunge")

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	store := expungeEnvelopeStore{syncEnvelopeStore{repo: envelopes}}
	syncer := imap.NewSyncer(store, syncIndexStore{repo: index})

	base := time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC)
	seedClient := syncDial(t, host, port, user, pass)
	uids := syncSeedMailbox(t, seedClient, expungeMailbox, base, 3)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, expungeMailbox) })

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

	seedBase := expungeSeedState{registry: registry, syncer: syncer, user: user, pass: pass, userID: userID}
	cold, err := seedBase.sync(ctx)
	if err != nil {
		t.Fatalf("cold Sync: %v", err)
	}
	if cold.Branch != imap.BranchRebuild || cold.Cached != 3 {
		t.Fatalf("cold sync = %+v, want rebuild caching 3", cold)
	}

	target := uids[1] // the middle message
	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	res, err := imap.NewDeleter(store, index).DeleteMany(ctx, lease, userID, expungeMailbox, []goimap.UID{target})
	lease.Release()
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if res.Path != imap.ExpungeUIDPlus {
		t.Errorf("path = %v, want uidplus (the dev server advertises UIDPLUS)", res.Path)
	}
	if len(res.Expunged) != 1 || res.Expunged[0] != target {
		t.Errorf("expunged = %v, want [%d]", res.Expunged, target)
	}

	// The server now reports one fewer message.
	checkClient := syncDial(t, host, port, user, pass)
	sel, err := checkClient.Select(expungeMailbox, nil).Wait()
	if err != nil {
		t.Fatalf("select to check EXISTS: %v", err)
	}
	if sel.NumMessages != 2 {
		t.Errorf("mailbox EXISTS = %d, want 2 after deleting one of three", sel.NumMessages)
	}

	// The cache holds the two survivors and not the deleted message.
	rows, err := envelopes.List(ctx, userID, expungeMailbox, cold.UIDValidity, 10, 0)
	if err != nil {
		t.Fatalf("list cache: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("cache holds %d rows, want 2", len(rows))
	}
	for _, row := range rows {
		if row.UID == uint32(target) {
			t.Errorf("deleted uid %d still cached", target)
		}
	}
}

// expungeEnvelopeStore adapts cache.EnvelopeRepository to both the sync
// EnvelopeWriter and the delete EnvelopeDeleter seams.
type expungeEnvelopeStore struct {
	syncEnvelopeStore
}

// Delete adapts cache.EnvelopeRepository.Delete to the seam, keying the row by
// UID rather than any sequence position.
func (s expungeEnvelopeStore) Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	return s.repo.Delete(ctx, userID, mailbox, uidValidity, uid)
}

// expungeSeedState bundles what a cold re-sync of the scratch mailbox needs.
type expungeSeedState struct {
	registry *imap.Registry
	syncer   *imap.Syncer
	user     string
	pass     string
	userID   int64
}

// sync checks a connection out of the registry and syncs the scratch mailbox.
func (s expungeSeedState) sync(ctx context.Context) (imap.SyncResult, error) {
	lease, err := s.registry.Acquire(ctx, s.user, s.pass)
	if err != nil {
		return imap.SyncResult{}, err
	}
	defer lease.Release()
	return s.syncer.Sync(ctx, lease, s.userID, expungeMailbox, 50)
}
