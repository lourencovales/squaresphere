package server

import (
	"context"
	"sync"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// draftConn is the borrowed connection a draft save runs on: replacing the
// marked draft plus releasing the lease. imap.Lease satisfies it.
type draftConn interface {
	ReplaceDraft(ctx context.Context, raw []byte, marker string) error
	Release()
}

// draftBorrower checks out a user's pooled connection for a draft write. It is a
// seam so the per-user serialization can be tested without a live server.
type draftBorrower interface {
	Borrow(ctx context.Context, username, password string) (draftConn, error)
}

// poolDraftBorrower adapts the user connection registry to draftBorrower.
type poolDraftBorrower struct{ registry *imap.Registry }

func (b poolDraftBorrower) Borrow(ctx context.Context, username, password string) (draftConn, error) {
	return b.registry.Acquire(ctx, username, password)
}

// PoolDraftSaver is the production DraftSaver: it borrows the user's pooled
// connection, resolves their \Drafts folder, removes the previous draft, and
// appends the new one. The connection is returned to the pool afterwards.
//
// SaveDraft serializes per user: two overlapping saves for one account would
// otherwise interleave SEARCH -> EXPUNGE -> APPEND and leave duplicate drafts or
// stale content, so each user gets their own mutex held across the whole
// borrow-replace-release sequence.
type PoolDraftSaver struct {
	borrower draftBorrower

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewPoolDraftSaver adapts the connection registry to the DraftSaver seam.
func NewPoolDraftSaver(registry *imap.Registry) *PoolDraftSaver {
	return &PoolDraftSaver{borrower: poolDraftBorrower{registry: registry}}
}

// SaveDraft replaces the user's marked draft with raw.
func (s *PoolDraftSaver) SaveDraft(ctx context.Context, username, password string, raw []byte) error {
	lock := s.lockFor(username)
	lock.Lock()
	defer lock.Unlock()

	conn, err := s.borrower.Borrow(ctx, username, password)
	if err != nil {
		return err
	}
	defer conn.Release()
	return conn.ReplaceDraft(ctx, raw, username)
}

// lockFor returns the mutex serializing draft saves for username, creating it on
// first use. Entries are never removed; a process holds at most one per account
// that saved a draft, which the registry's own per-user pools already bound.
func (s *PoolDraftSaver) lockFor(username string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks == nil {
		s.locks = make(map[string]*sync.Mutex)
	}
	lock := s.locks[username]
	if lock == nil {
		lock = new(sync.Mutex)
		s.locks[username] = lock
	}
	return lock
}

// Compile-time proof the adapter satisfies the seam.
var _ DraftSaver = (*PoolDraftSaver)(nil)
