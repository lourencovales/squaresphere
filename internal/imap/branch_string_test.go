package imap_test

import (
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestSyncBranchString pins the log label for each validation-ladder rung and
// the unknown-value fallback, so a branch that shows up in a log is nameable.
func TestSyncBranchString(t *testing.T) {
	tests := map[imap.SyncBranch]string{
		imap.BranchRebuild: "rebuild",
		imap.BranchValid:   "valid",
		imap.BranchPatch:   "patch",
		imap.BranchWipe:    "wipe",
		imap.SyncBranch(9): "SyncBranch(9)",
	}
	for b, want := range tests {
		if got := b.String(); got != want {
			t.Errorf("SyncBranch(%d).String() = %q, want %q", int(b), got, want)
		}
	}
}

// TestExpungePathString pins the log label for each delete mechanism and the
// unknown-value fallback.
func TestExpungePathString(t *testing.T) {
	tests := map[imap.ExpungePath]string{
		imap.ExpungeUIDPlus:  "uidplus",
		imap.ExpungeFallback: "fallback",
		imap.ExpungePath(9):  "ExpungePath(9)",
	}
	for p, want := range tests {
		if got := p.String(); got != want {
			t.Errorf("ExpungePath(%d).String() = %q, want %q", int(p), got, want)
		}
	}
}
