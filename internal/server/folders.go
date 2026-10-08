package server

import (
	"context"
	"net/url"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// FolderSource lists the mailboxes for one authenticated account, as the tree
// the UI renders. It is a seam: handler tests substitute a fake, and the
// per-user connection-pool registry planned as a follow-up ticket will
// implement this same interface in production. Keeping it one method lets that
// implementation swap in without touching the handler.
type FolderSource interface {
	ListFolders(ctx context.Context, username, password string) ([]*FolderNode, error)
}

// FolderNode is the render model for one folder in the tree: its name, nested
// children, unread count, and whether it is the folder the user is viewing.
// Unread is 0 until a STATUS-backed source supplies counts, so the badge stays
// hidden rather than showing a misleading zero.
type FolderNode struct {
	Name       string
	SpecialUse imap.SpecialUse
	Unread     int
	Selected   bool
	Children   []*FolderNode
}

// Href is the folder's selection URL, used for both the anchor fallback and the
// htmx GET. The name is query-escaped so spaces and delimiters survive.
func (n *FolderNode) Href() string {
	return "/mail?folder=" + url.QueryEscape(n.Name)
}

// Class is the anchor's class list, marking the selected folder for styling.
func (n *FolderNode) Class() string {
	if n.Selected {
		return "folder-link selected"
	}
	return "folder-link"
}

// AriaCurrent is the anchor's aria-current value: "page" for the selected
// folder and "false" otherwise, so assistive tech announces it without a
// template conditional inside the tag.
func (n *FolderNode) AriaCurrent() string {
	if n.Selected {
		return "page"
	}
	return "false"
}

// defaultFolder is the folder selected when a request names none.
const defaultFolder = "INBOX"

// WithFolders supplies the folder source. A server built without it renders an
// empty folder tree, so the mail page still works before the production source
// is wired.
func WithFolders(src FolderSource) Option {
	return func(s *Server) { s.folders = src }
}

// WithDraftSaver supplies the compose draft store. A server built without it
// renders the compose form but cannot save a draft.
func WithDraftSaver(saver DraftSaver) Option {
	return func(s *Server) { s.drafts = saver }
}

// WithComposeLimits sets the compose caps: the maximum total message size in
// bytes and the maximum number of attachments. Zero selects defaults.
func WithComposeLimits(maxMessageSize int64, maxAttachments int) Option {
	return func(s *Server) {
		s.maxMessageSize = maxMessageSize
		s.maxAttachments = maxAttachments
	}
}

// folderTree lists the authenticated user's folders and marks current as
// selected. A source error is logged and yields an empty tree rather than
// failing the page.
func (s *Server) folderTree(ctx context.Context, user *AuthUser, current string) []*FolderNode {
	if s.folders == nil {
		return nil
	}
	nodes, err := s.folders.ListFolders(ctx, user.Username, user.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "list folders",
			"request_id", RequestID(ctx), "error", err)
		return nil
	}
	markSelected(nodes, current)
	return nodes
}

// markSelected sets Selected on the node whose name matches current, walking
// the whole tree so a nested folder is highlighted too.
func markSelected(nodes []*FolderNode, current string) {
	for _, n := range nodes {
		n.Selected = n.Name == current
		markSelected(n.Children, current)
	}
}
