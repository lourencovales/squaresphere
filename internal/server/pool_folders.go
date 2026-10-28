package server

import (
	"context"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// PoolFolderSource is the production FolderSource: it lists folders through the
// per-user connection registry, so /mail reuses one authenticated IMAP session
// per account instead of building a connection per request.
type PoolFolderSource struct {
	registry *imap.Registry
}

// NewPoolFolderSource adapts the registry to the FolderSource seam. The registry
// owns pool lifetime; the source only borrows a connection for each listing.
func NewPoolFolderSource(registry *imap.Registry) *PoolFolderSource {
	return &PoolFolderSource{registry: registry}
}

// ListFolders borrows the user's pooled connection, lists mailboxes, and returns
// the render tree. The connection is released even when the listing fails.
func (s *PoolFolderSource) ListFolders(ctx context.Context, username, password string) ([]*FolderNode, error) {
	lease, err := s.registry.Acquire(ctx, username, password)
	if err != nil {
		return nil, err
	}
	defer lease.Release()

	folderList, err := lease.ListFolders(ctx)
	if err != nil {
		return nil, err
	}
	return folderNodes(folderList), nil
}

// Compile-time proof the adapter satisfies the seam.
var _ FolderSource = (*PoolFolderSource)(nil)

// EnsureFolder creates the top-level mailbox name through the pooled connection
// unless the account already has it, so an attention folder is made on first use
// and reused afterwards (D13). The connection is released either way.
func (s *PoolFolderSource) EnsureFolder(ctx context.Context, username, password, name string) error {
	lease, err := s.registry.Acquire(ctx, username, password)
	if err != nil {
		return err
	}
	defer lease.Release()

	return imap.FolderCreator{}.Create(ctx, lease, name)
}

// Compile-time proof the adapter also ensures the attention folders.
var _ AttentionFolderCreator = (*PoolFolderSource)(nil)

// Quota returns the account's STORAGE quota through the pooled connection the
// folder listing uses, so the folder pane can show it without a second source
// to wire. It implements the optional QuotaSource extension of FolderSource.
func (s *PoolFolderSource) Quota(ctx context.Context, username, password string) (imap.Quota, error) {
	lease, err := s.registry.Acquire(ctx, username, password)
	if err != nil {
		return imap.Quota{}, err
	}
	defer lease.Release()

	return lease.QuotaRoot(ctx, defaultFolder)
}

// Compile-time proof the adapter also satisfies the quota extension.
var _ QuotaSource = (*PoolFolderSource)(nil)

// folderNodes converts the IMAP folder model into the render model, preserving
// nesting and special-use roles. Unread stays 0 until a STATUS-backed source
// supplies counts.
func folderNodes(folders []*imap.Folder) []*FolderNode {
	if len(folders) == 0 {
		return nil
	}
	nodes := make([]*FolderNode, len(folders))
	for i, f := range folders {
		nodes[i] = &FolderNode{
			Name:       f.Name,
			SpecialUse: f.SpecialUse,
			Children:   folderNodes(f.Children),
		}
	}
	return nodes
}
