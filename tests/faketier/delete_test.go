// This file exercises message deletion (internal/imap/delete.go) against the
// in-process fake server: it syncs a mailbox cold, deletes one message through
// UID EXPUNGE (the fake advertises UIDPLUS), and asserts the message disappears
// from both the server's SELECT EXISTS and the in-memory envelope cache.
package faketier

import (
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	webimap "git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// TestDeleteExpungesAndDropsCacheRow proves a deleted message leaves both the
// mailbox and the cache, and that the UIDPLUS path was taken.
func TestDeleteExpungesAndDropsCacheRow(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	seed := fake.dialClient(t)
	fake.createMailbox(t, seed, "DeleteTest")
	base := time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC)
	uids := make([]goimap.UID, 0, 3)
	for i := range 3 {
		uids = append(uids, fake.appendMessage(t, seed, "DeleteTest", base.Add(time.Duration(i)*time.Minute), syncMessage(i, base)))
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

	const userID = 1
	lease, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if _, err := webimap.NewSyncer(envelopes, index).Sync(ctx, lease, userID, "DeleteTest", 50); err != nil {
		lease.Release()
		t.Fatalf("cold sync: %v", err)
	}
	lease.Release()

	target := uids[1]
	lease, err = registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	result, err := webimap.NewDeleter(envelopes).Delete(ctx, lease, userID, "DeleteTest", []goimap.UID{target})
	lease.Release()
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if result.Path != webimap.ExpungeUIDPlus {
		t.Errorf("expunge path = %s, want uidplus", result.Path)
	}
	if len(result.Expunged) != 1 || result.Expunged[0] != target {
		t.Errorf("expunged = %v, want [%d]", result.Expunged, target)
	}

	rows := envelopes.list(userID, "DeleteTest")
	if len(rows) != 2 {
		t.Fatalf("cache holds %d rows after delete, want 2", len(rows))
	}
	for _, row := range rows {
		if goimap.UID(row.UID) == target {
			t.Errorf("cached row for deleted uid %d survived", target)
		}
	}

	// The server agrees: SELECT reports one fewer message.
	check := fake.dialClient(t)
	selected, err := check.Select("DeleteTest", nil).Wait()
	if err != nil {
		t.Fatalf("select to check count: %v", err)
	}
	if selected.NumMessages != 2 {
		t.Errorf("server reports %d messages, want 2", selected.NumMessages)
	}
}
