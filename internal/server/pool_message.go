package server

import (
	"context"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// messageConn is the borrowed connection one message open runs on: selecting the
// mailbox when needed, opening the message, and releasing the lease.
// *imap.Lease satisfies it.
type messageConn interface {
	Mailbox() string
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	OpenMessage(ctx context.Context, uid goimap.UID, opts imap.OpenOptions) (*imap.OpenedMessage, error)
	UIDValidity() uint32
	Release()
}

// messageBorrower checks out a user's pooled connection for one open. It is a
// seam so the mailbox selection, the error paths and the release can be tested
// without a live server.
type messageBorrower interface {
	Borrow(ctx context.Context, username, password string) (messageConn, error)
}

// poolMessageBorrower adapts the user connection registry to messageBorrower.
type poolMessageBorrower struct{ registry *imap.Registry }

func (b poolMessageBorrower) Borrow(ctx context.Context, username, password string) (messageConn, error) {
	lease, err := b.registry.Acquire(ctx, username, password)
	if err != nil {
		// Return an untyped nil, not a nil *Lease: a typed nil would arrive as a
		// non-nil interface at every caller.
		return nil, err
	}
	return lease, nil
}

// PoolMessageSource is the production MessageSource: it opens a message on the
// user's pooled connection, selecting the requested mailbox first when the
// borrowed connection has a different one selected.
type PoolMessageSource struct {
	borrower messageBorrower
}

// NewPoolMessageSource adapts the connection registry to the MessageSource
// seam. The registry owns pool lifetime; the source only borrows a connection
// for each open.
func NewPoolMessageSource(registry *imap.Registry) *PoolMessageSource {
	return &PoolMessageSource{borrower: poolMessageBorrower{registry: registry}}
}

// OpenMessage borrows the user's pooled connection, selects q's mailbox when it
// is not already selected, and fetches and parses the message. The connection
// is released even when the open fails.
func (s *PoolMessageSource) OpenMessage(ctx context.Context, q MessageOpenQuery) (*OpenedMessage, error) {
	lease, err := s.borrower.Borrow(ctx, q.Username, q.Password)
	if err != nil {
		return nil, err
	}
	defer lease.Release()

	if lease.Mailbox() != q.Mailbox {
		if _, err := lease.Select(ctx, q.Mailbox); err != nil {
			return nil, err
		}
	}
	opened, err := lease.OpenMessage(ctx, goimap.UID(q.UID), imap.OpenOptions{})
	if err != nil {
		return nil, err
	}
	return &OpenedMessage{
		UID:         uint32(opened.UID),
		Flags:       opened.Flags,
		UIDValidity: lease.UIDValidity(),
		Message:     opened.Message,
	}, nil
}

// Compile-time proof the adapter satisfies the seam.
var _ MessageSource = (*PoolMessageSource)(nil)
