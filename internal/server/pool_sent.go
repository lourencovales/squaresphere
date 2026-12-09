package server

import (
	"context"
	"errors"
	"sync"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// sentConn is the borrowed connection a sent copy runs on: filing the message
// in \Sent, clearing the saved draft, and releasing the lease. imap.Lease
// satisfies it.
type sentConn interface {
	AppendSent(ctx context.Context, raw []byte) error
	DeleteDraft(ctx context.Context, marker string) (imap.DraftExpunge, error)
	Release()
}

// sentBorrower checks out a user's pooled connection for a sent copy. It is a
// seam so the per-user serialization can be tested without a live server.
type sentBorrower interface {
	Borrow(ctx context.Context, username, password string) (sentConn, error)
}

// poolSentBorrower adapts the user connection registry to sentBorrower.
type poolSentBorrower struct{ registry *imap.Registry }

func (b poolSentBorrower) Borrow(ctx context.Context, username, password string) (sentConn, error) {
	lease, err := b.registry.Acquire(ctx, username, password)
	if err != nil {
		// Return an untyped nil, not a nil *Lease: a typed nil would arrive as a
		// non-nil interface at every caller.
		return nil, err
	}
	return lease, nil
}

// PoolSentFiler is the production SentFiler: after a successful SMTP send it
// borrows the user's pooled connection, APPENDs the transmitted message to the
// account's \Sent special-use folder with the \Seen flag, and clears the saved
// draft. The connection is returned to the pool afterwards.
//
// FileSent serializes per user for the same reason draft saves do: two
// overlapping writes for one account would interleave LIST/SELECT/APPEND and a
// draft delete, so each user gets their own mutex held across the borrow-filing
// sequence.
//
// The message is already sent when FileSent runs, so filing and draft-clearing
// are attempted independently: a failure to file the copy must not leave the
// draft behind. Both errors are reported, joined.
type PoolSentFiler struct {
	borrower  sentBorrower
	forgetter DraftForgetter

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// NewPoolSentFiler adapts the connection registry to the SentFiler seam.
// forgetter receives the draft the send expunged, so its cached row leaves with
// it.
func NewPoolSentFiler(registry *imap.Registry, forgetter DraftForgetter) *PoolSentFiler {
	return &PoolSentFiler{borrower: poolSentBorrower{registry: registry}, forgetter: forgetter}
}

// FileSent files raw in the account's \Sent folder and clears the account's
// marker-tagged draft.
func (f *PoolSentFiler) FileSent(ctx context.Context, userID int64, username, password string, raw []byte) error {
	lock := f.lockFor(username)
	lock.Lock()
	defer lock.Unlock()

	conn, err := f.borrower.Borrow(ctx, username, password)
	if err != nil {
		return err
	}
	defer conn.Release()

	appendErr := conn.AppendSent(ctx, raw)
	expunged, deleteErr := conn.DeleteDraft(ctx, username)
	if deleteErr == nil && f.forgetter != nil && !expunged.Empty() {
		deleteErr = f.forgetter.ForgetDrafts(ctx, userID, expunged)
	}
	return errors.Join(appendErr, deleteErr)
}

// lockFor returns the mutex serializing sent copies for username, creating it on
// first use.
func (f *PoolSentFiler) lockFor(username string) *sync.Mutex {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.locks == nil {
		f.locks = make(map[string]*sync.Mutex)
	}
	lock := f.locks[username]
	if lock == nil {
		lock = new(sync.Mutex)
		f.locks[username] = lock
	}
	return lock
}

// Compile-time proof the adapter satisfies the seam.
var _ SentFiler = (*PoolSentFiler)(nil)
