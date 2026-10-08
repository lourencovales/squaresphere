package imap

import "testing"

// TestFindSpecialUseFolder covers the tree walk ReplaceDraft uses to resolve the
// \Drafts mailbox, including nested and absent cases.
func TestFindSpecialUseFolder(t *testing.T) {
	tree := []*Folder{
		{Name: "INBOX", Children: []*Folder{{Name: "INBOX.Archive"}}},
		{Name: "Personal", Children: []*Folder{
			{Name: "Personal.Drafts", SpecialUse: SpecialUseDrafts},
		}},
		{Name: "Sent", SpecialUse: SpecialUseSent},
	}

	name, ok := findSpecialUseFolder(tree, SpecialUseDrafts)
	if !ok || name != "Personal.Drafts" {
		t.Errorf("findSpecialUseFolder(Drafts) = (%q, %v), want (Personal.Drafts, true)", name, ok)
	}

	name, ok = findSpecialUseFolder(tree, SpecialUseSent)
	if !ok || name != "Sent" {
		t.Errorf("findSpecialUseFolder(Sent) = (%q, %v), want (Sent, true)", name, ok)
	}

	if name, ok := findSpecialUseFolder(tree, SpecialUseTrash); ok {
		t.Errorf("findSpecialUseFolder(Trash) = (%q, true), want not found", name)
	}
}
