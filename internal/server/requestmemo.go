package server

import "context"

// requestMemo holds the account-scoped IMAP answers one handler invocation asks
// for more than once: the folder tree, the quota line and the MOVE capability.
// Each of them costs a pooled connection, a liveness NOOP and a command (LIST,
// GETQUOTAROOT, CAPABILITY), so asking twice in one render doubles a round trip
// for an answer that cannot have changed in between.
//
// It is per-invocation state and never server state: it is created by the
// handler that starts the render, travels down that request's context, and is
// dropped when the handler returns. Nothing stores a memo on Server, so a memo
// cannot outlive the request that filled it — a shared one would make the first
// account's folder tree the second account's answer, which is a cross-user leak,
// not a slow page.
//
// The keys are named, not incidental:
//   - the folder tree and the quota line are account-wide, and entries are keyed
//     on the user id plus, for the tree, the selected folder (selection is
//     per-render, not per-account);
//   - a folder-keyed entry is keyed on the user id AND the folder name. A
//     folder-name-only key would hand one account's tree to another, so
//     requestMemoFor refuses a memo built for a different user before any
//     lookup happens.
type requestMemo struct {
	// userID is the account every entry in this memo belongs to.
	userID int64

	// folders holds the tree as rendered for one selected folder. Selection
	// marks nodes, so the same account and a different selection are different
	// entries: keyed on the folder name, within a memo already bound to one user.
	folders map[string]memoFolderTree

	// quota is the account-wide quota line; nil until asked for.
	quota *QuotaView

	// move is the account-wide MOVE capability; nil until asked for.
	move *bool
}

// memoFolderTree is one rendered tree and the folder that ended up selected:
// folderTree falls back to INBOX for a folder the tree does not name, so the
// caller needs the effective name and not just the nodes.
type memoFolderTree struct {
	nodes    []*FolderNode
	selected string
}

// newRequestMemo returns an empty memo for user.
func newRequestMemo(user *AuthUser) *requestMemo {
	var id int64
	if user != nil {
		id = user.ID
	}
	return &requestMemo{userID: id, folders: map[string]memoFolderTree{}}
}

// requestMemoKey is unexported so nothing outside this package can attach or
// read a memo under a different type.
type requestMemoKey struct{}

// withRequestMemo returns ctx carrying memo for the rest of the request.
func withRequestMemo(ctx context.Context, memo *requestMemo) context.Context {
	return context.WithValue(ctx, requestMemoKey{}, memo)
}

// requestMemoFor returns the memo ctx carries when it belongs to user, and nil
// otherwise. A memo built for another user is treated as absent rather than
// returned: the guard is here, once, so no caller has to remember it.
func requestMemoFor(ctx context.Context, user *AuthUser) *requestMemo {
	if ctx == nil {
		return nil
	}
	memo, _ := ctx.Value(requestMemoKey{}).(*requestMemo)
	if memo == nil {
		return nil
	}
	var id int64
	if user != nil {
		id = user.ID
	}
	if memo.userID != id {
		return nil
	}
	return memo
}

// folderTree returns the tree for current, listing it once per invocation. A
// memo hit returns the very same nodes: the caller renders them, and folderTree
// already marked the selection for this key.
func (m *requestMemo) folderTree(ctx context.Context, s *Server, user *AuthUser, current string) ([]*FolderNode, string) {
	if cached, ok := m.folders[current]; ok {
		return cached.nodes, cached.selected
	}
	nodes, selected := s.folderTree(ctx, user, current)
	m.folders[current] = memoFolderTree{nodes: nodes, selected: selected}
	return nodes, selected
}

// quotaView returns the account's quota line, reading it once per invocation.
func (m *requestMemo) quotaView(ctx context.Context, s *Server, user *AuthUser) QuotaView {
	if m.quota != nil {
		return *m.quota
	}
	quota := s.quotaView(ctx, user)
	m.quota = &quota
	return quota
}

// moveAvailable returns the account's MOVE capability, probing it once per
// invocation.
func (m *requestMemo) moveAvailable(ctx context.Context, s *Server, user *AuthUser) bool {
	if m.move != nil {
		return *m.move
	}
	available := s.moveAvailable(ctx, user)
	m.move = &available
	return available
}

// memoFolderTree is folderTree for a context that may carry a request memo. It
// is the shape every render site uses: with no memo in the context — a request
// that starts no memo, a background worker, a test — it is exactly the
// uncached call.
func (s *Server) memoFolderTree(ctx context.Context, user *AuthUser, current string) ([]*FolderNode, string) {
	if memo := requestMemoFor(ctx, user); memo != nil {
		return memo.folderTree(ctx, s, user, current)
	}
	return s.folderTree(ctx, user, current)
}

// memoQuotaView is quotaView reusing this invocation's answer when there is one.
func (s *Server) memoQuotaView(ctx context.Context, user *AuthUser) QuotaView {
	if memo := requestMemoFor(ctx, user); memo != nil {
		return memo.quotaView(ctx, s, user)
	}
	return s.quotaView(ctx, user)
}

// memoMoveAvailable is moveAvailable reusing this invocation's answer.
func (s *Server) memoMoveAvailable(ctx context.Context, user *AuthUser) bool {
	if memo := requestMemoFor(ctx, user); memo != nil {
		return memo.moveAvailable(ctx, s, user)
	}
	return s.moveAvailable(ctx, user)
}
