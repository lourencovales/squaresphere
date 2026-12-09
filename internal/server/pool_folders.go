package server

import (
	"context"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// folderConn is the borrowed connection the folder operations run on: listing and
// creating an attention folder. *imap.Lease satisfies it.
type folderConn interface {
	ListFolders(ctx context.Context) ([]*imap.Folder, error)
	CreateMailbox(ctx context.Context, name string) error
	Release()
}

// folderBorrower checks out a user's pooled connection for one folder
// operation. It is a seam so the listing and the create can be
// tested without a live server.
type folderBorrower interface {
	Borrow(ctx context.Context, username, password string) (folderConn, error)
}

// poolFolderBorrower adapts the user connection registry to folderBorrower.
type poolFolderBorrower struct{ registry *imap.Registry }

func (b poolFolderBorrower) Borrow(ctx context.Context, username, password string) (folderConn, error) {
	lease, err := b.registry.Acquire(ctx, username, password)
	if err != nil {
		// Return an untyped nil, not a nil *Lease: a typed nil would arrive as a
		// non-nil interface at every caller.
		return nil, err
	}
	return lease, nil
}

// PoolFolderSource is the production FolderSource: it lists folders through the
// per-user connection registry, so /mail reuses one authenticated IMAP session
// per account instead of building a connection per request.
type PoolFolderSource struct {
	borrower folderBorrower
}

// NewPoolFolderSource adapts the registry to the FolderSource seam. The registry
// owns pool lifetime; the source only borrows a connection for each listing.
func NewPoolFolderSource(registry *imap.Registry) *PoolFolderSource {
	return &PoolFolderSource{borrower: poolFolderBorrower{registry: registry}}
}

// ListFolders borrows the user's pooled connection, lists mailboxes, and returns
// the render tree. The connection is released even when the listing fails.
func (s *PoolFolderSource) ListFolders(ctx context.Context, username, password string) ([]*FolderNode, error) {
	lease, err := s.borrower.Borrow(ctx, username, password)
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
	lease, err := s.borrower.Borrow(ctx, username, password)
	if err != nil {
		return err
	}
	defer lease.Release()

	return imap.FolderCreator{}.Create(ctx, lease, name)
}

// Compile-time proof the adapter also ensures the attention folders.
var _ AttentionFolderCreator = (*PoolFolderSource)(nil)

// folderNodes converts the IMAP folder model into the render model, preserving
// nesting and special-use roles and carrying the LIST-STATUS unread counts
// through. A folder whose count the server never reported (no LIST-STATUS)
// carries 0, which renders no badge — the same render as a genuinely empty
// folder, so the badge's absence is honest in both cases.
func folderNodes(folders []*imap.Folder) []*FolderNode {
	if len(folders) == 0 {
		return nil
	}
	nodes := make([]*FolderNode, len(folders))
	for i, f := range folders {
		nodes[i] = &FolderNode{
			// The role is translated here so the render model never names a
			// transport enum; the numbering is shared, see mailbox.SpecialUse.
			Name:       f.Name,
			SpecialUse: mailbox.SpecialUse(f.SpecialUse),
			Unread:     int(f.Unseen),
			Children:   folderNodes(f.Children),
		}
	}
	return nodes
}
