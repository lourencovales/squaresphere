package server

import (
	"errors"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// closedRegistry builds a registry and closes it, so every Acquire returns
// imap.ErrRegistryClosed without a network round trip. It is how the one-line
// registry bridges are exercised without a live server or a fake lease.
func closedRegistry(t *testing.T) *imap.Registry {
	t.Helper()
	reg, err := imap.NewRegistry(imap.Config{Host: "127.0.0.1"}, imap.RegistryOptions{})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = reg.Close() })
	if err := reg.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	return reg
}

// TestPoolBorrowersReportAClosedRegistry proves each production borrower
// returns the registry's error unchanged and no connection, rather than handing
// the adapter a nil lease.
func TestPoolBorrowersReportAClosedRegistry(t *testing.T) {
	reg := closedRegistry(t)

	gotMessage, err := poolMessageBorrower{registry: reg}.Borrow(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || gotMessage != nil {
		t.Errorf("message borrower = (%v, %v), want (nil, imap.ErrRegistryClosed)", gotMessage, err)
	}
	gotPart, err := poolPartBorrower{registry: reg}.Borrow(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || gotPart != nil {
		t.Errorf("part borrower = (%v, %v), want (nil, imap.ErrRegistryClosed)", gotPart, err)
	}
	gotFolder, err := poolFolderBorrower{registry: reg}.Borrow(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || gotFolder != nil {
		t.Errorf("folder borrower = (%v, %v), want (nil, imap.ErrRegistryClosed)", gotFolder, err)
	}
	gotDraft, err := poolDraftBorrower{registry: reg}.Borrow(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || gotDraft != nil {
		t.Errorf("draft borrower = (%v, %v), want (nil, imap.ErrRegistryClosed)", gotDraft, err)
	}
	gotSent, err := poolSentBorrower{registry: reg}.Borrow(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || gotSent != nil {
		t.Errorf("sent borrower = (%v, %v), want (nil, imap.ErrRegistryClosed)", gotSent, err)
	}
}

// TestPoolSourceConstructorsWireTheirRegistry proves each production
// constructor keeps the registry it was handed, so a nil borrower cannot be
// shipped by a future refactor.
func TestPoolSourceConstructorsWireTheirRegistry(t *testing.T) {
	reg := closedRegistry(t)

	if got := NewPoolMessageSource(reg); got == nil || got.borrower == nil {
		t.Error("NewPoolMessageSource did not wire its borrower")
	}
	if got := NewPoolPartSource(reg); got == nil || got.borrower == nil {
		t.Error("NewPoolPartSource did not wire its borrower")
	}
	if got := NewPoolFolderSource(reg); got == nil || got.borrower == nil {
		t.Error("NewPoolFolderSource did not wire its borrower")
	}
	if got := NewPoolDraftSaver(reg, nil); got == nil || got.borrower == nil {
		t.Error("NewPoolDraftSaver did not wire its borrower")
	}
	if got := NewPoolSentFiler(reg, nil); got == nil || got.borrower == nil {
		t.Error("NewPoolSentFiler did not wire its borrower")
	}
}

// TestRegistryAcquirerPropagatesAClosedRegistry proves the message-store
// adapter widens a lease without swallowing the registry's error.
func TestRegistryAcquirerPropagatesAClosedRegistry(t *testing.T) {
	reg := closedRegistry(t)

	lease, err := registryAcquirer{registry: reg}.Acquire(t.Context(), "alice", "s3cret")
	if !errors.Is(err, imap.ErrRegistryClosed) || lease != nil {
		t.Errorf("Acquire = (%v, %v), want (nil, imap.ErrRegistryClosed)", lease, err)
	}
}

// TestCachedSearchStoreReportsAClosedRegistryOnTheServerPath proves the
// non-indexable query route (a body term) reaches the IMAP fallback and surfaces
// its checkout failure instead of answering from an empty cache.
func TestCachedSearchStoreReportsAClosedRegistryOnTheServerPath(t *testing.T) {
	store := NewCachedSearchStore(closedRegistry(t), nil, nil)

	_, err := store.Search(t.Context(), SearchQuery{
		UserID:   1,
		Username: "alice",
		Password: "s3cret",
		Mailbox:  "INBOX",
		Text:     "needle",
	}, 10, 0)
	if !errors.Is(err, imap.ErrRegistryClosed) {
		t.Errorf("Search = %v, want imap.ErrRegistryClosed", err)
	}
}
