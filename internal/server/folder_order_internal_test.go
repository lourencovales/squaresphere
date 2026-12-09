package server

import (
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/mailbox"
)

// folderOrder renders the mail page over a folder source that reports nodes in
// the given order — the order an IMAP server chose, which is what the sidebar
// used to show — and returns the folder names as the sidebar renders them.
func folderOrder(t *testing.T, nodes []*FolderNode) []string {
	t.Helper()
	body := renderMail(t, folderTestServer(t, &fakeFolderSource{folders: nodes}), "/mail", false)
	var names []string
	for rest := body; ; {
		const marker = `class="folder-name">`
		i := strings.Index(rest, marker)
		if i < 0 {
			return names
		}
		rest = rest[i+len(marker):]
		end := strings.IndexByte(rest, '<')
		if end < 0 {
			t.Fatalf("folder name is not terminated in:\n%s", body)
		}
		names = append(names, rest[:end])
	}
}

// TestFolderTreeOrdersByRole proves the sidebar reads in a legible order rather
// than in whatever order LIST returned: inbox, drafts, sent, archive, junk, then
// the folders that carry no role alphabetically, then trash. The roles are the
// server's RFC 6154 attributes, not the display names — the fixture proves it by
// naming the folders after tokens that contradict their role (a "\Junk" folder
// called "Sent") — and one folder has no attribute at all on a server that does
// tag the rest, which RFC 6154 allows.
//
// The server order here is adversarial: reversed, shuffled and mixed-case.
func TestFolderTreeOrdersByRole(t *testing.T) {
	nodes := []*FolderNode{
		{Name: "zzz-notes"},
		{Name: "TRASH", SpecialUse: mailbox.SpecialUseTrash},
		{Name: "Work"},
		{Name: "bOgUs", SpecialUse: mailbox.SpecialUseJunk},
		{Name: "Old mail", SpecialUse: mailbox.SpecialUseArchive},
		{Name: "Sent", SpecialUse: mailbox.SpecialUseSent},
		{Name: "apple"},
		{Name: "Drafts", SpecialUse: mailbox.SpecialUseDrafts},
		{Name: "INBOX"},
	}
	want := []string{
		"INBOX",
		"Drafts",
		"Sent",
		"Old mail",
		"bOgUs",
		"apple",
		"Work",
		"zzz-notes",
		"TRASH",
	}

	got := folderOrder(t, nodes)
	if len(got) != len(want) {
		t.Fatalf("sidebar renders %d folders, want %d: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sidebar order = %v; want %v (position %d is %q, want %q)", got, want, i, got[i], want[i])
		}
	}
}

// TestFolderTreeKeepsInboxFirstAndTrashLast proves the two ends of the order hold
// whatever the server reports and however the other folders are spelled: the
// inbox a reader opens first is the first link, and the one they regret is the
// last.
func TestFolderTreeKeepsInboxFirstAndTrashLast(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []*FolderNode
	}{
		{
			name: "roles only",
			nodes: []*FolderNode{
				{Name: "Trash", SpecialUse: mailbox.SpecialUseTrash},
				{Name: "Junk", SpecialUse: mailbox.SpecialUseJunk},
				{Name: "Sent", SpecialUse: mailbox.SpecialUseSent},
				{Name: "Drafts", SpecialUse: mailbox.SpecialUseDrafts},
				{Name: "INBOX"},
			},
		},
		{
			name: "no attributes at all",
			nodes: []*FolderNode{
				{Name: "zzz"},
				{Name: "aaa"},
				{Name: "INBOX"},
				{Name: "mmm"},
			},
		},
		{
			name: "a folder alphabetically after trash",
			nodes: []*FolderNode{
				{Name: "zebra"},
				{Name: "TRASH", SpecialUse: mailbox.SpecialUseTrash},
				{Name: "INBOX"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := folderOrder(t, tc.nodes)
			if len(got) == 0 {
				t.Fatal("sidebar rendered no folders")
			}
			if got[0] != "INBOX" {
				t.Errorf("first folder = %q, want the inbox first: %v", got[0], got)
			}
			for _, n := range tc.nodes {
				if n.SpecialUse == mailbox.SpecialUseTrash && got[len(got)-1] != n.Name {
					t.Errorf("last folder = %q, want trash %q last: %v", got[len(got)-1], n.Name, got)
				}
			}
		})
	}
}

// TestFolderTreePinsTheAttentionFoldersAfterTheInbox proves D20's two pins
// survive the role ordering: the app's own attention folders rank directly after
// the inbox and before drafts, in the order D20 names them — Reply Later, then
// Set Aside — whatever order the server reports. An operator triaging from those
// two folders should not have to hunt for them among the account's own folders,
// which is what sorting them alphabetically with the role-less folders did.
//
// Matching these two names is not the defect the role order fixed. A "Sent" that
// is really the account's junk folder is an arbitrary server folder a name must
// not classify; `Reply Later` and `Set Aside` are this app's own: ensureAttention
// CREATEs each one under exactly this name on first use (attention.go, through
// AttentionReplyLater/AttentionSetAside) and moves into that same name, so a
// top-level mailbox carrying it is the app's destination rather than a guess at
// someone else's. The last case holds the boundary: names that merely resemble
// the pair — a lower-case one, one with a suffix — stay ordinary role-less
// folders, and a nested "INBOX.Reply Later" is not the top-level name.
func TestFolderTreePinsTheAttentionFoldersAfterTheInbox(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []*FolderNode
		want  []string
	}{
		{
			name: "the pair hides among the role-less folders",
			nodes: []*FolderNode{
				{Name: "Trash", SpecialUse: mailbox.SpecialUseTrash},
				{Name: "zebra"},
				{Name: AttentionReplyLater},
				{Name: "apple"},
				{Name: "Drafts", SpecialUse: mailbox.SpecialUseDrafts},
				{Name: AttentionSetAside},
				{Name: "Sent", SpecialUse: mailbox.SpecialUseSent},
				{Name: "Archive", SpecialUse: mailbox.SpecialUseArchive},
				{Name: "INBOX"},
			},
			want: []string{
				"INBOX",
				AttentionReplyLater,
				AttentionSetAside,
				"Drafts",
				"Sent",
				"Archive",
				"apple",
				"zebra",
				"Trash",
			},
		},
		{
			name: "the server reports the pair in the other order",
			nodes: []*FolderNode{
				{Name: AttentionSetAside},
				{Name: "Sent", SpecialUse: mailbox.SpecialUseSent},
				{Name: AttentionReplyLater},
				{Name: "INBOX"},
			},
			want: []string{
				"INBOX",
				AttentionReplyLater,
				AttentionSetAside,
				"Sent",
			},
		},
		{
			name: "names that only resemble the pair are not pinned",
			nodes: []*FolderNode{
				{Name: "Trash", SpecialUse: mailbox.SpecialUseTrash},
				{Name: "Reply Later (old)"},
				{Name: "Drafts", SpecialUse: mailbox.SpecialUseDrafts},
				{Name: "reply later"},
				{Name: "INBOX"},
			},
			want: []string{
				"INBOX",
				"Drafts",
				"reply later",
				"Reply Later (old)",
				"Trash",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := folderOrder(t, tc.nodes)
			if len(got) != len(tc.want) {
				t.Fatalf("sidebar renders %d folders, want %d: %v", len(got), len(tc.want), got)
			}
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Fatalf("sidebar order = %v; want %v (position %d is %q, want %q)", got, tc.want, i, got[i], tc.want[i])
				}
			}
		})
	}
}
