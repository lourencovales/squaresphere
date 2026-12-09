// This file exercises message moves (internal/imap/move.go) end to end against
// the provided mail server and the local Postgres cluster: it syncs a source
// folder cold, syncs an empty destination so it has an index row, moves a set of
// messages through UID MOVE, and asserts the source rows are gone, the
// destination's index row was invalidated, and a fresh sync of the destination
// lists the moved messages under the UIDs the server assigned.
//
// It reuses the shared dev-environment loaders and cache adapters in
// sync_test.go and expunge_test.go, and skips cleanly when the dev environment is
// absent. It uses the test2 lane those files already reserve.
package integration

import (
	"errors"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// The scratch mailboxes this test creates and removes, so it never depends on
// INBOX being empty nor disturbs another lane.
var (
	moveSourceMailbox = scratchName("MoveSourceTest")
	moveDestMailbox   = scratchName("MoveDestTest")
)

// TestMoveMovesASetAndInvalidatesTheDestination proves the real-stack contract:
// the dev server advertises MOVE, one UID MOVE moves the whole selection, the
// moved messages leave the source cache, the destination's index row is deleted
// so its next open cold-syncs, and that sync lists the messages.
func TestMoveMovesASetAndInvalidatesTheDestination(t *testing.T) {
	host, port, user, pass := syncAccountEnv(t)
	pool := syncTestPool(t)
	ctx := t.Context()
	userID := syncCreateUser(t, pool, "move")

	envelopes := cache.NewEnvelopeRepository(pool)
	index := cache.NewIndexRepository(pool)
	store := expungeEnvelopeStore{syncEnvelopeStore{repo: envelopes}}
	syncer := imap.NewSyncer(store, syncIndexStore{repo: index})

	base := time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC)
	seed := syncDial(t, host, port, user, pass)
	uids := syncSeedMailbox(t, seed, moveSourceMailbox, base, 3)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, moveSourceMailbox) })
	// Seeding zero messages still recreates the mailbox, which is what the
	// destination needs: an empty folder with a cached index row.
	syncSeedMailbox(t, seed, moveDestMailbox, base, 0)
	t.Cleanup(func() { syncRemoveMailbox(t, host, port, user, pass, moveDestMailbox) })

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

	if available, err := registry.MoveAvailable(ctx, user, pass); err != nil || !available {
		t.Fatalf("MoveAvailable = (%v, %v), want the dev server to advertise MOVE", available, err)
	}

	sourceSync := moveSync{registry: registry, syncer: syncer, user: user, pass: pass, userID: userID}
	source := sourceSync.sync(t, moveSourceMailbox)
	if source.Branch != imap.BranchRebuild || source.Cached != 3 {
		t.Fatalf("source sync = %+v, want rebuild caching 3", source)
	}
	if dest := sourceSync.sync(t, moveDestMailbox); dest.Exists != 0 {
		t.Fatalf("destination sync = %+v, want an empty folder", dest)
	}
	if _, err := index.Get(ctx, userID, moveDestMailbox); err != nil {
		t.Fatalf("destination index before the move: %v", err)
	}

	// Move two of the three messages, as a selection would.
	moved := []uint32{uint32(uids[0]), uint32(uids[2])}
	lease, err := registry.Acquire(ctx, user, pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	res, err := imap.NewMover(store, index, nil).Move(ctx, lease, userID, moveSourceMailbox, moved, moveDestMailbox)
	lease.Release()
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if len(res.Moved) != len(moved) {
		t.Errorf("Moved = %v, want the %d requested uids", res.Moved, len(moved))
	}

	// The source cache holds only the unselected message, and the server agrees.
	rows, err := envelopes.List(ctx, userID, moveSourceMailbox, source.UIDValidity, 10, 0)
	if err != nil {
		t.Fatalf("list source cache: %v", err)
	}
	if len(rows) != 1 || rows[0].UID != uint32(uids[1]) {
		t.Fatalf("source cache holds %d rows (%+v), want only the unselected uid %d", len(rows), rows, uids[1])
	}
	if exists := moveServerExists(t, host, port, user, pass, moveSourceMailbox); exists != 1 {
		t.Errorf("server source EXISTS = %d, want 1", exists)
	}
	if exists := moveServerExists(t, host, port, user, pass, moveDestMailbox); exists != 2 {
		t.Errorf("server destination EXISTS = %d, want 2", exists)
	}

	// The destination index row is gone, so the next open cold-syncs and learns
	// the UIDs the server assigned.
	if _, err := index.Get(ctx, userID, moveDestMailbox); !errors.Is(err, cache.ErrNotFound) {
		t.Errorf("destination index after the move = %v, want cache.ErrNotFound", err)
	}
	dest := sourceSync.sync(t, moveDestMailbox)
	if dest.Branch != imap.BranchRebuild || dest.Cached != len(moved) {
		t.Errorf("destination sync after the move = %+v, want a rebuild caching %d", dest, len(moved))
	}
	destRows, err := envelopes.List(ctx, userID, moveDestMailbox, dest.UIDValidity, 10, 0)
	if err != nil {
		t.Fatalf("list destination cache: %v", err)
	}
	if len(destRows) != len(moved) {
		t.Errorf("destination cache holds %d rows, want %d", len(destRows), len(moved))
	}
}

// moveSync cold-syncs one scratch mailbox through the shared registry.
type moveSync struct {
	registry *imap.Registry
	syncer   *imap.Syncer
	user     string
	pass     string
	userID   int64
}

func (s moveSync) sync(t *testing.T, mailbox string) imap.SyncResult {
	t.Helper()
	lease, err := s.registry.Acquire(t.Context(), s.user, s.pass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	defer lease.Release()
	result, err := s.syncer.Sync(t.Context(), lease, s.userID, mailbox, 50)
	if err != nil {
		t.Fatalf("Sync %q: %v", mailbox, err)
	}
	return result
}

// moveServerExists returns how many messages the dev server reports in mailbox,
// read over its own connection so the count does not depend on the client under
// test.
func moveServerExists(t *testing.T, host string, port int, user, pass, mailbox string) uint32 {
	t.Helper()
	c := syncDial(t, host, port, user, pass)
	sel, err := c.Select(mailbox, nil).Wait()
	if err != nil {
		t.Fatalf("select %q: %v", mailbox, err)
	}
	return sel.NumMessages
}

// compile-time proof the cache repositories satisfy the move seams directly, so
// the production wiring needs no adapter for either half.
var (
	_ imap.EnvelopeDeleter = (*cache.EnvelopeRepository)(nil)
	_ imap.MailboxIndex    = (*cache.IndexRepository)(nil)
)
