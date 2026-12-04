package server

import (
	"context"
	"fmt"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/mailbox"
)

// memoFolderSource counts the folder listings it serves and answers with a tree
// naming the account, so a test can tell one account's tree from another's and
// see how many round trips a render actually cost.
type memoFolderSource struct {
	lists  int
	quotas int
	// byUser is the top-level folder each account sees.
	byUser map[string]string
}

func (f *memoFolderSource) ListFolders(_ context.Context, username, _ string) ([]*FolderNode, error) {
	f.lists++
	return []*FolderNode{{Name: f.byUser[username]}, {Name: "INBOX"}}, nil
}

func (f *memoFolderSource) Quota(_ context.Context, _, _ string) (mailbox.Quota, error) {
	f.quotas++
	return mailbox.Quota{Used: 1, Limit: 2, Available: true}, nil
}

// memoMoveProbe counts the MOVE capability probes it answers.
type memoMoveProbe struct {
	probes int
	move   bool
}

func (p *memoMoveProbe) MoveAvailable(_ context.Context, _, _ string) (bool, error) {
	p.probes++
	return p.move, nil
}

// memoTestServer is a server with the memo's three seams behind counting fakes.
func memoTestServer(folders *memoFolderSource, probe *memoMoveProbe) *Server {
	return New(discardLogger(),
		nil,
		nil,
		WithFolders(folders),
		WithMoveProbe(probe),
	)
}

// TestRequestMemoReadsEachAccountValueOnce is the point of the memo: within one
// invocation the tree, the quota line and the MOVE capability are each fetched
// once however many render sites ask.
func TestRequestMemoReadsEachAccountValueOnce(t *testing.T) {
	folders := &memoFolderSource{byUser: map[string]string{"ana@example.test": "Archive"}}
	probe := &memoMoveProbe{move: true}
	srv := memoTestServer(folders, probe)
	user := &AuthUser{ID: 1, Username: "ana@example.test", Password: "secret"}

	ctx := withRequestMemo(t.Context(), newRequestMemo(user))
	for range 3 {
		srv.memoFolderTree(ctx, user, "INBOX")
		srv.memoQuotaView(ctx, user)
		srv.memoMoveAvailable(ctx, user)
	}

	if folders.lists != 1 || folders.quotas != 1 || probe.probes != 1 {
		t.Fatalf("each account-wide value must be read once per invocation, got lists=%d quotas=%d probes=%d",
			folders.lists, folders.quotas, probe.probes)
	}
}

// TestRequestMemoKeysPerFolder covers the miss side: a per-folder entry is keyed
// on the user id and the folder name, so two folders read in one invocation are
// two listings and two selections, never one answer serving both.
func TestRequestMemoKeysPerFolder(t *testing.T) {
	folders := &memoFolderSource{byUser: map[string]string{"ana@example.test": "Archive"}}
	srv := memoTestServer(folders, &memoMoveProbe{})
	user := &AuthUser{ID: 1, Username: "ana@example.test", Password: "secret"}

	ctx := withRequestMemo(t.Context(), newRequestMemo(user))
	first, firstSelected := srv.memoFolderTree(ctx, user, "INBOX")
	second, secondSelected := srv.memoFolderTree(ctx, user, "Archive")
	again, againSelected := srv.memoFolderTree(ctx, user, "INBOX")

	if folders.lists != 2 {
		t.Fatalf("two folders in one request must list twice, got %d listings", folders.lists)
	}
	if firstSelected != "INBOX" || secondSelected != "Archive" || againSelected != "INBOX" {
		t.Fatalf("selection must follow the requested folder: INBOX=%q Archive=%q again=%q",
			firstSelected, secondSelected, againSelected)
	}
	if !selected(second, "Archive") {
		t.Fatalf("the Archive tree must have Archive selected, got %+v", second)
	}
	if !selected(first, "INBOX") {
		t.Fatalf("the INBOX tree must have INBOX selected, got %+v", first)
	}
	if len(again) != len(first) {
		t.Fatalf("the repeated INBOX read must return the memoised tree: %d nodes, want %d", len(again), len(first))
	}
}

// TestRequestMemoCannotServeAnotherUser is the leak guard: a memo built for one
// account is invisible to another, so a second user's render reads its own tree
// even when it shares the invocation's context.
func TestRequestMemoCannotServeAnotherUser(t *testing.T) {
	folders := &memoFolderSource{byUser: map[string]string{
		"ana@example.test": "Archive",
		"bo@example.test":  "Bo-Saved",
	}}
	srv := memoTestServer(folders, &memoMoveProbe{})

	ana := &AuthUser{ID: 1, Username: "ana@example.test", Password: "secret"}
	bo := &AuthUser{ID: 2, Username: "bo@example.test", Password: "secret"}

	ctx := withRequestMemo(t.Context(), newRequestMemo(ana))
	if tree, _ := srv.memoFolderTree(ctx, ana, "INBOX"); !hasFolder(tree, "Archive") {
		t.Fatalf("ana must see her own tree, got %+v", tree)
	}

	// Same context, different account: the memo refuses to answer and the tree is
	// read from the source, so bo never sees ana's mailbox names.
	if memo := requestMemoFor(ctx, bo); memo != nil {
		t.Fatalf("a memo built for ana must not be returned for bo: %+v", memo)
	}
	tree, _ := srv.memoFolderTree(ctx, bo, "INBOX")
	if !hasFolder(tree, "Bo-Saved") || hasFolder(tree, "Archive") {
		t.Fatalf("bo must see his own tree, got %+v", tree)
	}
	if folders.lists != 2 {
		t.Fatalf("each account must list for itself, got %d listings", folders.lists)
	}
}

// TestRequestMemoIsAbsentWithoutOne proves the memo is opt-in per invocation: a
// context without a memo — a background worker, an unmemoised route — behaves
// exactly as before, so adding the memo cannot change a render that never
// started one.
func TestRequestMemoIsAbsentWithoutOne(t *testing.T) {
	folders := &memoFolderSource{byUser: map[string]string{"ana@example.test": "Archive"}}
	srv := memoTestServer(folders, &memoMoveProbe{})
	user := &AuthUser{ID: 1, Username: "ana@example.test", Password: "secret"}

	for range 2 {
		srv.memoFolderTree(t.Context(), user, "INBOX")
	}
	if folders.lists != 2 {
		t.Fatalf("without a memo each read must reach the source, got %d listings", folders.lists)
	}
}

// hasFolder reports whether the tree names folder at any depth.
func hasFolder(nodes []*FolderNode, folder string) bool {
	for _, n := range nodes {
		if n.Name == folder {
			return true
		}
	}
	return false
}

// selected reports whether the tree marks folder as selected.
func selected(nodes []*FolderNode, folder string) bool {
	for _, n := range nodes {
		if n.Name == folder && n.Selected {
			return true
		}
	}
	return false
}

// String makes a folder source printable in a failure message.
func (f *memoFolderSource) String() string {
	return fmt.Sprintf("memoFolderSource{lists:%d quotas:%d}", f.lists, f.quotas)
}
