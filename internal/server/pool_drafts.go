package server

import (
	"context"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// PoolDraftSaver is the production DraftSaver: it borrows the user's pooled
// connection, resolves their \Drafts folder, removes the previous draft, and
// appends the new one. The connection is returned to the pool afterwards.
type PoolDraftSaver struct {
	registry *imap.Registry
}

// NewPoolDraftSaver adapts the connection registry to the DraftSaver seam.
func NewPoolDraftSaver(registry *imap.Registry) *PoolDraftSaver {
	return &PoolDraftSaver{registry: registry}
}

// SaveDraft replaces the user's marked draft with raw.
func (s *PoolDraftSaver) SaveDraft(ctx context.Context, username, password string, raw []byte) error {
	lease, err := s.registry.Acquire(ctx, username, password)
	if err != nil {
		return err
	}
	defer lease.Release()
	return lease.ReplaceDraft(ctx, raw, username)
}

// Compile-time proof the adapter satisfies the seam.
var _ DraftSaver = (*PoolDraftSaver)(nil)
