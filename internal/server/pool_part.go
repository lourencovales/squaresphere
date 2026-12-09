package server

import (
	"context"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// partConn is the borrowed connection one part download runs on: selecting the
// mailbox when needed, streaming the part, and releasing the lease.
// *imap.Lease satisfies it.
type partConn interface {
	Mailbox() string
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	DownloadPart(ctx context.Context, uid goimap.UID, section string, opts imap.PartOptions) (*imap.DownloadedPart, error)
	Release()
}

// partBorrower checks out a user's pooled connection for one download. It is a
// seam so the selection, the download options and the error paths can be tested
// without a live server.
type partBorrower interface {
	Borrow(ctx context.Context, username, password string) (partConn, error)
}

// poolPartBorrower adapts the user connection registry to partBorrower.
type poolPartBorrower struct{ registry *imap.Registry }

func (b poolPartBorrower) Borrow(ctx context.Context, username, password string) (partConn, error) {
	lease, err := b.registry.Acquire(ctx, username, password)
	if err != nil {
		// Return an untyped nil, not a nil *Lease: a typed nil would arrive as a
		// non-nil interface at every caller.
		return nil, err
	}
	return lease, nil
}

// PoolPartSource is the production PartSource: it downloads a MIME part on the
// user's pooled connection, selecting the requested mailbox first when the
// borrowed connection has a different one selected. The IMAP layer applies the
// per-file size cap and reports truncation; the adapter maps its result to the
// handler's PartData.
type PoolPartSource struct {
	borrower partBorrower
}

// NewPoolPartSource adapts the connection registry to the PartSource seam. The
// registry owns pool lifetime; the source only borrows a connection per part.
func NewPoolPartSource(registry *imap.Registry) *PoolPartSource {
	return &PoolPartSource{borrower: poolPartBorrower{registry: registry}}
}

// OpenPart borrows the user's pooled connection, selects q's mailbox when it is
// not already selected, and streams the part under the download cap. The
// connection is released even when the fetch fails.
func (s *PoolPartSource) OpenPart(ctx context.Context, q PartQuery) (*PartData, error) {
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
	part, err := lease.DownloadPart(ctx, goimap.UID(q.UID), q.Section, s.partOptions())
	if err != nil {
		return nil, err
	}
	return &PartData{
		ContentType: part.ContentType,
		Filename:    part.Filename,
		Size:        part.Size,
		Bytes:       part.Bytes,
		Truncated:   part.Truncated,
		DecodeError: part.DecodeError,
	}, nil
}

// partOptions returns the options every production part download uses. It sets
// MaxTotalBytes explicitly (to the same default as the per-file cap) so one
// request cannot stream unbounded bytes: the imap total-cap field has a real
// production caller rather than being a dead option.
func (s *PoolPartSource) partOptions() imap.PartOptions {
	return imap.PartOptions{MaxTotalBytes: imap.DefaultPartBytes}
}

// Compile-time proof the adapter satisfies the seam.
var _ PartSource = (*PoolPartSource)(nil)
