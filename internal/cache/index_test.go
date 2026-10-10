package cache

import (
	"errors"
	"testing"
)

// TestIndexRepositoryRoundTrip stores a mailbox's sync bookkeeping and reads it
// back unchanged. The HIGHESTMODSEQ value exceeds int32 so the bigint path is
// exercised, not just a narrow int.
func TestIndexRepositoryRoundTrip(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	want := MailboxState{
		UserID:        userID,
		Mailbox:       "INBOX",
		UIDValidity:   1000,
		UIDNext:       42,
		HighestModSeq: 7_000_000_001,
		Exists:        41,
	}
	if err := repo.Update(ctx, want); err != nil {
		t.Fatalf("update: %v", err)
	}

	got, err := repo.Get(ctx, userID, "INBOX")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// TestIndexRepositoryUpdateOverwritesPerMailbox proves the (user_id, mailbox)
// key is unique: a second Update replaces the row instead of inserting another.
func TestIndexRepositoryUpdateOverwritesPerMailbox(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")

	first := MailboxState{UserID: alice, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10, HighestModSeq: 5, Exists: 9}
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("first update: %v", err)
	}
	second := MailboxState{UserID: alice, Mailbox: "INBOX", UIDValidity: 2000, UIDNext: 20, HighestModSeq: 6, Exists: 19}
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("second update: %v", err)
	}

	got, err := repo.Get(ctx, alice, "INBOX")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != second {
		t.Errorf("got %+v, want %+v", got, second)
	}

	var count int
	if err := pool.QueryRow(ctx,
		`SELECT count(*) FROM mailbox_index WHERE user_id = $1 AND mailbox = $2`, alice, "INBOX").Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 1 {
		t.Errorf("row count = %d, want 1", count)
	}
}

// TestIndexRepositoryScopesByUserAndMailbox ensures one user's mailbox state
// does not shadow another's of the same name, nor a sibling mailbox.
func TestIndexRepositoryScopesByUserAndMailbox(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")
	bob := createUser(t, pool, "bob")

	states := []MailboxState{
		{UserID: alice, Mailbox: "INBOX", UIDValidity: 1, UIDNext: 2, HighestModSeq: 3, Exists: 4},
		{UserID: alice, Mailbox: "Sent", UIDValidity: 5, UIDNext: 6, HighestModSeq: 7, Exists: 8},
		{UserID: bob, Mailbox: "INBOX", UIDValidity: 9, UIDNext: 10, HighestModSeq: 11, Exists: 12},
	}
	for _, s := range states {
		if err := repo.Update(ctx, s); err != nil {
			t.Fatalf("update %+v: %v", s, err)
		}
	}

	for _, want := range states {
		got, err := repo.Get(ctx, want.UserID, want.Mailbox)
		if err != nil {
			t.Fatalf("get %d/%s: %v", want.UserID, want.Mailbox, err)
		}
		if got != want {
			t.Errorf("get %d/%s = %+v, want %+v", want.UserID, want.Mailbox, got, want)
		}
	}
}

// TestIndexRepositoryGetUnknownIsNotFound covers a mailbox that was never synced.
func TestIndexRepositoryGetUnknownIsNotFound(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	userID := createUser(t, pool, "alice")

	_, err := repo.Get(t.Context(), userID, "INBOX")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("get unknown = %v, want ErrNotFound", err)
	}
}

// TestIndexRepositorySyncingRoundTrip proves the progressive-sync marker is
// persisted and cleared, so a list can tell a partial cache from a complete one.
func TestIndexRepositorySyncingRoundTrip(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "syncing")

	syncing := MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000,
		UIDNext: 10, HighestModSeq: 5, Exists: 9, Syncing: true,
	}
	if err := repo.Update(ctx, syncing); err != nil {
		t.Fatalf("update syncing: %v", err)
	}
	got, err := repo.Get(ctx, userID, "INBOX")
	if err != nil {
		t.Fatalf("get syncing: %v", err)
	}
	if got != syncing {
		t.Errorf("got %+v, want the syncing state %+v", got, syncing)
	}

	syncing.Syncing = false
	if err := repo.Update(ctx, syncing); err != nil {
		t.Fatalf("update complete: %v", err)
	}
	got, err = repo.Get(ctx, userID, "INBOX")
	if err != nil {
		t.Fatalf("get complete: %v", err)
	}
	if got.Syncing {
		t.Errorf("got %+v, want syncing cleared", got)
	}
}
