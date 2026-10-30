package server

import (
	"cmp"
	"context"
	"net/url"
	"slices"
	"strings"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/plugins"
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

// MoveDestination is one option of the action bar's destination select: a folder
// a selection can be moved to, and how deep it sits in the tree. Depth is what
// indents the option, so the select reads as the same hierarchy the sidebar
// shows (D25).
//
// It is a flat list rather than the tree itself because a native <select> has no
// nesting: the indentation has to be in the option text.
type MoveDestination struct {
	Name  string
	Depth int
}

// Label is the option's text: the folder name indented by its depth. The indent
// is no-break spaces because a browser collapses ordinary leading whitespace in
// an option's label.
func (d MoveDestination) Label() string {
	return strings.Repeat("\u00a0\u00a0", d.Depth) + d.Name
}

// moveDestinations flattens the folder tree into the destination select's
// options in tree order, skipping the folder the selection came from. Children
// below maxFolderDepth are not walked: markSelected has already dropped them, so
// the flattening and the sidebar agree on what exists.
func moveDestinations(nodes []*FolderNode, exclude string) []MoveDestination {
	var out []MoveDestination
	var walk func(nodes []*FolderNode, depth int)
	walk = func(nodes []*FolderNode, depth int) {
		for _, n := range nodes {
			if n.Name != exclude {
				out = append(out, MoveDestination{Name: n.Name, Depth: depth})
			}
			walk(n.Children, depth+1)
		}
	}
	walk(nodes, 0)
	return out
}

// folderListArgs is the typed argument for the folder.list hook: the rendered
// folder tree. A hook may filter, reorder or annotate nodes; Abort suppresses
// the tree.
type folderListArgs struct {
	Folders []*FolderNode
}

// defaultFolder is the folder selected when a request names none.
const defaultFolder = "INBOX"

// maxFolderDepth is the deepest tree level markSelected walks and the
// folder-list template renders (a top-level folder is depth 0). IMAP
// hierarchies are only a handful of levels deep, so this cap sits far above any
// real tree; it exists solely so a pathologically deep or accidentally cyclic
// tree cannot overflow the stack during the walk or the template render.
const maxFolderDepth = 32

// WithFolders supplies the folder source. A server built without it renders an
// empty folder tree, so the mail page still works before the production source
// is wired.
func WithFolders(src FolderSource) Option {
	return func(s *Server) { s.folders = src }
}

// WithDraftStore supplies the compose draft store. A server built without it
// renders the compose form but cannot save, resume or discard a draft.
func WithDraftStore(store DraftStore) Option {
	return func(s *Server) { s.drafts = store }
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
// selected, returning the render tree and the effective selected folder name.
// A source error is logged and yields an empty tree rather than failing the
// page; the effective name then stays current so the caller can still scope the
// message list.
func (s *Server) folderTree(ctx context.Context, user *AuthUser, current string) ([]*FolderNode, string) {
	if s.folders == nil {
		return nil, current
	}
	nodes, err := s.folders.ListFolders(ctx, user.Username, user.Password)
	if err != nil {
		s.logger.ErrorContext(ctx, "list folders",
			"request_id", RequestID(ctx), "error", err)
		return nil, current
	}
	// The folder.list hook runs after the source lists the tree and before it
	// is marked selected, so a hook can filter or annotate folders. Abort
	// suppresses the tree and leaves the caller on current.
	listArgs := folderListArgs{Folders: nodes}
	if out := plugins.Dispatch(s.hooks, ctx, plugins.HookFolderList, &listArgs); out.Abort {
		return nil, current
	}
	nodes = listArgs.Folders
	// The attention folders sit after INBOX, which the tree order has to show: an
	// account that created them in an earlier session gets them from LIST in
	// whatever order the server reports.
	pinAttentionFolders(nodes)
	if markSelected(nodes, current) {
		return nodes, current
	}
	// ?folder= named no folder in the tree (typo, stale link, or a folder
	// below the depth cap): fall back to INBOX rather than leaving the
	// tree with nothing highlighted, and list that folder instead.
	if markSelected(nodes, defaultFolder) {
		return nodes, defaultFolder
	}
	return nodes, current
}

// markSelected sets Selected on the node whose name matches current, walking
// the whole tree so a nested folder is highlighted too. It returns whether any
// node matched, so a request naming no existing folder can fall back to
// defaultFolder instead of leaving nothing selected. Children below
// maxFolderDepth are dropped, which also bounds the folder-list template's
// recursion.
func markSelected(nodes []*FolderNode, current string) bool {
	return markSelectedDepth(nodes, current, 0)
}

// markSelectedDepth is markSelected tracking how deep into the tree it is. A
// node at the cap is not descended into: its Children are cleared so neither
// this walk nor the template can recurse past maxFolderDepth levels.
func markSelectedDepth(nodes []*FolderNode, current string, depth int) bool {
	matched := false
	for _, n := range nodes {
		if n.Name == current {
			n.Selected = true
			matched = true
		}
		if depth >= maxFolderDepth-1 {
			n.Children = nil
			continue
		}
		if markSelectedDepth(n.Children, current, depth+1) {
			matched = true
		}
	}
	return matched
}

// The two attention folders (D8): top-level mailboxes the app creates on first
// use, named exactly this, with no hierarchy.
const (
	// AttentionReplyLater is the folder `l` and the message view's Reply Later
	// action move messages into.
	AttentionReplyLater = "Reply Later"
	// AttentionSetAside is the folder `a` and the message view's Set Aside
	// action move messages into.
	AttentionSetAside = "Set Aside"
)

// attentionFolderRank orders the folder tree's top level: INBOX first, then the
// two attention folders, then every other folder in the server's own order
// (D17's sidebar entries, kept to two pins by D20).
func attentionFolderRank(name string) int {
	switch name {
	case defaultFolder:
		return 0
	case AttentionReplyLater:
		return 1
	case AttentionSetAside:
		return 2
	default:
		return 3
	}
}

// pinAttentionFolders puts the two attention folders after INBOX without
// touching anything else: the sort is stable and ranks only those three names,
// so the rest of the tree keeps the order the server reported.
func pinAttentionFolders(nodes []*FolderNode) {
	slices.SortStableFunc(nodes, func(a, b *FolderNode) int {
		return cmp.Compare(attentionFolderRank(a.Name), attentionFolderRank(b.Name))
	})
}
