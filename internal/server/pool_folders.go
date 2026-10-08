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

	folders, err := lease.Client().ListFolders()
	if err != nil {
		return nil, err
	}
	return folderNodes(folders), nil
}

// Compile-time proof the adapter satisfies the seam.
var _ FolderSource = (*PoolFolderSource)(nil)

// Quota returns the account's STORAGE quota through the pooled connection the
// folder listing uses, so the folder pane can show it without a second source
// to wire. It implements the optional QuotaSource extension of FolderSource.
func (s *PoolFolderSource) Quota(ctx context.Context, username, password string) (imap.Quota, error) {
	lease, err := s.registry.Acquire(ctx, username, password)
	if err != nil {
		return imap.Quota{}, err
	}
	defer lease.Release()

	return lease.Client().QuotaRoot(defaultFolder)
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
