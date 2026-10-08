package server

import (
	"context"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// PoolPartSource is the production PartSource: it downloads a MIME part on the
// user's pooled connection, selecting the requested mailbox first when the
// borrowed connection has a different one selected. The IMAP layer applies the
// per-file size cap and reports truncation; the adapter maps its result to the
// handler's PartData.
type PoolPartSource struct {
	registry *imap.Registry
}

// NewPoolPartSource adapts the connection registry to the PartSource seam. The
// registry owns pool lifetime; the source only borrows a connection per part.
func NewPoolPartSource(registry *imap.Registry) *PoolPartSource {
	return &PoolPartSource{registry: registry}
}

// OpenPart borrows the user's pooled connection, selects q's mailbox when it is
// not already selected, and streams the part under the download cap. The
// connection is released even when the fetch fails.
func (s *PoolPartSource) OpenPart(ctx context.Context, q PartQuery) (*PartData, error) {
	lease, err := s.registry.Acquire(ctx, q.Username, q.Password)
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
