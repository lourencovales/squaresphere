package server

import (
	"context"
	"errors"
	"sync"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// recordingDraftConn is a minimal draft connection that records which operation
// ran and with which marker, so the adapter's argument passing and error
// propagation can be asserted independently of the serialization test in
// pool_drafts_internal_test.go.
type recordingDraftConn struct {
	replaceErr error
	loadErr    error
	deleteErr  error
	loaded     []byte

	mu       sync.Mutex
	replaced [][]byte
	markers  []string
	released int
}

func (c *recordingDraftConn) ReplaceDraft(_ context.Context, raw []byte, marker string) (imap.DraftExpunge, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.replaced = append(c.replaced, raw)
	c.markers = append(c.markers, marker)
	return imap.DraftExpunge{}, c.replaceErr
}

func (c *recordingDraftConn) LoadDraft(_ context.Context, marker string, _ int64) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.markers = append(c.markers, marker)
	if c.loadErr != nil {
		return nil, c.loadErr
	}
	return c.loaded, nil
}

func (c *recordingDraftConn) DeleteDraft(_ context.Context, marker string) (imap.DraftExpunge, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.markers = append(c.markers, marker)
	return imap.DraftExpunge{}, c.deleteErr
}

func (c *recordingDraftConn) Release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.released++
}

// recordingDraftBorrower hands out one recording connection, or the borrow
// error.
type recordingDraftBorrower struct {
	conn draftConn
	err  error
}

func (b recordingDraftBorrower) Borrow(context.Context, string, string) (draftConn, error) {
	return b.conn, b.err
}

// TestDraftOperationsUseTheAccountAsTheMarker proves every draft operation is
// scoped to the account's marker: that is what makes one account's save replace
// its own draft and never another account's.
func TestDraftOperationsUseTheAccountAsTheMarker(t *testing.T) {
	conn := &recordingDraftConn{loaded: []byte("saved")}
	saver := &PoolDraftSaver{borrower: recordingDraftBorrower{conn: conn}}

	if err := saver.SaveDraft(t.Context(), 1, "alice", "s3cret", []byte("Subject: draft")); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if len(conn.replaced) != 1 || string(conn.replaced[0]) != "Subject: draft" {
		t.Errorf("replaced = %q, want the raw draft once", conn.replaced)
	}
	if len(conn.markers) != 1 || conn.markers[0] != "alice" {
		t.Errorf("markers = %v, want the account name", conn.markers)
	}

	loaded, err := saver.LoadDraft(t.Context(), "alice", "s3cret")
	if err != nil {
		t.Fatalf("LoadDraft: %v", err)
	}
	if string(loaded) != "saved" {
		t.Errorf("loaded = %q, want the stored draft", loaded)
	}
	if err := saver.DiscardDraft(t.Context(), 1, "alice", "s3cret"); err != nil {
		t.Fatalf("DiscardDraft: %v", err)
	}
	if len(conn.markers) != 3 || conn.markers[1] != "alice" || conn.markers[2] != "alice" {
		t.Errorf("markers = %v, want one account marker per operation", conn.markers)
	}
	if conn.released != 3 {
		t.Errorf("release count = %d, want one per operation", conn.released)
	}
}

// TestDraftOperationsReturnFailures proves a failed read, a failed delete and a
// failed checkout are returned rather than mistaken for "no draft" or success.
func TestDraftOperationsReturnFailures(t *testing.T) {
	loadErr := errors.New("search refused")
	conn := &recordingDraftConn{loadErr: loadErr}
	saver := &PoolDraftSaver{borrower: recordingDraftBorrower{conn: conn}}
	if _, err := saver.LoadDraft(t.Context(), "alice", "s3cret"); !errors.Is(err, loadErr) {
		t.Errorf("LoadDraft = %v, want %v", err, loadErr)
	}
	if conn.released != 1 {
		t.Errorf("release count after a failed load = %d, want 1", conn.released)
	}

	deleteErr := errors.New("delete refused")
	conn = &recordingDraftConn{deleteErr: deleteErr}
	saver = &PoolDraftSaver{borrower: recordingDraftBorrower{conn: conn}}
	if err := saver.DiscardDraft(t.Context(), 1, "alice", "s3cret"); !errors.Is(err, deleteErr) {
		t.Errorf("DiscardDraft = %v, want %v", err, deleteErr)
	}

	borrowErr := errors.New("no connection")
	saver = &PoolDraftSaver{borrower: recordingDraftBorrower{err: borrowErr}}
	if err := saver.SaveDraft(t.Context(), 1, "alice", "s3cret", nil); !errors.Is(err, borrowErr) {
		t.Errorf("SaveDraft = %v, want %v", err, borrowErr)
	}
	if _, err := saver.LoadDraft(t.Context(), "alice", "s3cret"); !errors.Is(err, borrowErr) {
		t.Errorf("LoadDraft = %v, want %v", err, borrowErr)
	}
	if err := saver.DiscardDraft(t.Context(), 1, "alice", "s3cret"); !errors.Is(err, borrowErr) {
		t.Errorf("DiscardDraft = %v, want %v", err, borrowErr)
	}
}

// TestDraftLockIsPerAccount proves the serialization key: one mutex per account,
// the same instance across calls, and none shared between accounts.
func TestDraftLockIsPerAccount(t *testing.T) {
	saver := &PoolDraftSaver{borrower: recordingDraftBorrower{conn: &recordingDraftConn{}}}

	first := saver.lockFor("alice")
	if again := saver.lockFor("alice"); again != first {
		t.Error("lockFor returned a different mutex for the same account")
	}
	if other := saver.lockFor("bob"); other == first {
		t.Error("lockFor shared one mutex between accounts")
	}
}
