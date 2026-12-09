package server

import (
	"context"
	"sync"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// draftConn is the borrowed connection a draft operation runs on: replacing,
// reading back, or deleting the marked draft, plus releasing the lease.
// imap.Lease satisfies it.
type draftConn interface {
	ReplaceDraft(ctx context.Context, raw []byte, marker string) (imap.DraftExpunge, error)
	LoadDraft(ctx context.Context, marker string, maxBytes int64) ([]byte, error)
	DeleteDraft(ctx context.Context, marker string) (imap.DraftExpunge, error)
	Release()
}

// DraftForgetter drops the envelope-cache rows of drafts the app itself
// expunged. A saved or sent draft leaves the server, so its cached row would
// name a message that no longer exists: the list keeps showing it, and opening
// it answers "message not found". *CachedMessageStore is the production store.
type DraftForgetter interface {
	ForgetDrafts(ctx context.Context, userID int64, expunge imap.DraftExpunge) error
}

// draftBorrower checks out a user's pooled connection for a draft operation. It
// is a seam so the per-user serialization can be tested without a live server.
type draftBorrower interface {
	Borrow(ctx context.Context, username, password string) (draftConn, error)
}

// poolDraftBorrower adapts the user connection registry to draftBorrower.
type poolDraftBorrower struct{ registry *imap.Registry }

func (b poolDraftBorrower) Borrow(ctx context.Context, username, password string) (draftConn, error) {
	lease, err := b.registry.Acquire(ctx, username, password)
	if err != nil {
		// Return an untyped nil, not a nil *Lease: a typed nil would arrive as a
		// non-nil interface at every caller.
		return nil, err
	}
	return lease, nil
}

// PoolDraftSaver is the production DraftStore: it borrows the user's pooled
// connection, resolves their \Drafts folder, and replaces, reads back, or deletes
// the marker-tagged draft. The connection is returned to the pool afterwards.
//
// Every method serializes per user: two overlapping operations for one account
// would otherwise interleave SEARCH -> EXPUNGE -> APPEND on the same folder and
// leave duplicate drafts, stale content, or a resumed draft the send path is
// already deleting. Each user gets their own mutex held across the whole
// borrow-operate-release sequence.
type PoolDraftSaver struct {
	borrower  draftBorrower
	forgetter DraftForgetter

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewPoolDraftSaver adapts the connection registry to the DraftStore seam.
// forgetter receives the drafts a save or a discard expunged, so their cached
// rows leave with them.
func NewPoolDraftSaver(registry *imap.Registry, forgetter DraftForgetter) *PoolDraftSaver {
	return &PoolDraftSaver{borrower: poolDraftBorrower{registry: registry}, forgetter: forgetter}
}

// SaveDraft replaces the user's marked draft with raw.
func (s *PoolDraftSaver) SaveDraft(ctx context.Context, userID int64, username, password string, raw []byte) error {
	return s.withConn(ctx, username, password, func(conn draftConn) error {
		expunged, err := conn.ReplaceDraft(ctx, raw, username)
		if err != nil {
			return err
		}
		// The replaced draft is gone from the server, so its cached row goes too.
		// The save itself succeeded; a cache write that fails is reported rather
		// than swallowed, because the row it should have dropped is a list row
		// whose open fails.
		return s.forget(ctx, userID, expunged)
	})
}

// LoadDraft returns the user's marker-tagged draft, nil when there is none.
func (s *PoolDraftSaver) LoadDraft(ctx context.Context, username, password string) ([]byte, error) {
	var raw []byte
	err := s.withConn(ctx, username, password, func(conn draftConn) error {
		loaded, err := conn.LoadDraft(ctx, username, 0)
		raw = loaded
		return err
	})
	return raw, err
}

// DiscardDraft deletes the user's marker-tagged draft.
func (s *PoolDraftSaver) DiscardDraft(ctx context.Context, userID int64, username, password string) error {
	return s.withConn(ctx, username, password, func(conn draftConn) error {
		expunged, err := conn.DeleteDraft(ctx, username)
		if err != nil {
			return err
		}
		return s.forget(ctx, userID, expunged)
	})
}

// forget drops the cached rows of a draft operation's expunge. A store built
// without a forgetter (the read-path tests) has no cache to keep.
func (s *PoolDraftSaver) forget(ctx context.Context, userID int64, expunged imap.DraftExpunge) error {
	if s.forgetter == nil || expunged.Empty() {
		return nil
	}
	return s.forgetter.ForgetDrafts(ctx, userID, expunged)
}

// withConn runs one draft operation on the user's pooled connection under the
// account's draft lock.
func (s *PoolDraftSaver) withConn(ctx context.Context, username, password string, fn func(draftConn) error) error {
	lock := s.lockFor(username)
	lock.Lock()
	defer lock.Unlock()

	conn, err := s.borrower.Borrow(ctx, username, password)
	if err != nil {
		return err
	}
	defer conn.Release()
	return fn(conn)
}

// lockFor returns the mutex serializing draft operations for username, creating
// it on first use. Entries are never removed; a process holds at most one per
// account that saved a draft, which the registry's own per-user pools already
// bound.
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
var _ DraftStore = (*PoolDraftSaver)(nil)
