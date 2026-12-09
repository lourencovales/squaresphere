package server

import (
	"context"
	"errors"
	"sync"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeSentConn is the borrowed connection stand-in: it records the write it was
// asked for, can fail either half, and is safe to use from several goroutines
// (the real FileSent runs under the race detector here).
type fakeSentConn struct {
	appendErr error
	deleteErr error

	mu       sync.Mutex
	appended [][]byte
	deleted  []string
	released int
}

func (c *fakeSentConn) AppendSent(_ context.Context, raw []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appended = append(c.appended, raw)
	return c.appendErr
}

func (c *fakeSentConn) DeleteDraft(_ context.Context, marker string) (imap.DraftExpunge, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.deleted = append(c.deleted, marker)
	return imap.DraftExpunge{}, c.deleteErr
}

func (c *fakeSentConn) Release() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.released++
}

// fakeSentBorrower hands out one fake connection per user and can fail the
// borrow itself.
type fakeSentBorrower struct {
	borrowErr error

	mu    sync.Mutex
	conns map[string]*fakeSentConn
}

func (b *fakeSentBorrower) Borrow(_ context.Context, username, _ string) (sentConn, error) {
	if b.borrowErr != nil {
		return nil, b.borrowErr
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conns == nil {
		b.conns = make(map[string]*fakeSentConn)
	}
	conn := b.conns[username]
	if conn == nil {
		conn = &fakeSentConn{}
		b.conns[username] = conn
	}
	return conn, nil
}

func (b *fakeSentBorrower) conn(username string) *fakeSentConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conns == nil {
		b.conns = make(map[string]*fakeSentConn)
	}
	conn := b.conns[username]
	if conn == nil {
		conn = &fakeSentConn{}
		b.conns[username] = conn
	}
	return conn
}

func newPoolSentFiler(borrower sentBorrower) *PoolSentFiler {
	return &PoolSentFiler{borrower: borrower}
}

// TestFileSentAppendsAndClearsTheDraft pins the happy path: the transmitted
// message is filed and the account's marker-tagged draft is cleared on the same
// borrowed connection, which is released afterwards.
func TestFileSentAppendsAndClearsTheDraft(t *testing.T) {
	borrower := &fakeSentBorrower{}
	f := newPoolSentFiler(borrower)

	if err := f.FileSent(t.Context(), 1, "alice", "s3cret", []byte("Subject: hi")); err != nil {
		t.Fatalf("FileSent: %v", err)
	}
	conn := borrower.conn("alice")
	if len(conn.appended) != 1 || string(conn.appended[0]) != "Subject: hi" {
		t.Errorf("appended = %q, want the message once", conn.appended)
	}
	if len(conn.deleted) != 1 || conn.deleted[0] != "alice" {
		t.Errorf("deleted drafts = %v, want the account's marker", conn.deleted)
	}
	if conn.released != 1 {
		t.Errorf("release count = %d, want 1", conn.released)
	}
}

// TestFileSentStillClearsTheDraftWhenFilingFails pins the failure contract: the
// message is already sent, so a failed \Sent copy must not leave the draft
// behind, and both failures are reported.
func TestFileSentStillClearsTheDraftWhenFilingFails(t *testing.T) {
	borrower := &fakeSentBorrower{}
	conn := borrower.conn("alice")
	conn.appendErr = errors.New("append refused")
	conn.deleteErr = errors.New("delete refused")
	f := newPoolSentFiler(borrower)

	err := f.FileSent(t.Context(), 1, "alice", "s3cret", []byte("raw"))
	if err == nil {
		t.Fatal("FileSent reported success after both halves failed")
	}
	if !errors.Is(err, conn.appendErr) || !errors.Is(err, conn.deleteErr) {
		t.Errorf("error = %v, want both failures joined", err)
	}
	if len(conn.deleted) != 1 {
		t.Errorf("draft delete ran %d time(s), want 1 even when filing failed", len(conn.deleted))
	}
}

// TestFileSentReportsABorrowFailure proves a checkout failure is returned
// without touching a connection or holding anything.
func TestFileSentReportsABorrowFailure(t *testing.T) {
	borrower := &fakeSentBorrower{borrowErr: errors.New("no connection")}
	f := newPoolSentFiler(borrower)

	if err := f.FileSent(t.Context(), 1, "alice", "s3cret", nil); err == nil {
		t.Fatal("FileSent reported success without a connection")
	}
}

// TestFileSentHandlesConcurrentCopiesForOneAccount runs overlapping sends for one
// account under the race detector and asserts every copy is filed and released.
// The serialization itself is pinned deterministically by
// TestLockForReusesTheSameMutex; this test exercises the locked path end to end.
func TestFileSentHandlesConcurrentCopiesForOneAccount(t *testing.T) {
	borrower := &fakeSentBorrower{}
	f := newPoolSentFiler(borrower)

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := f.FileSent(t.Context(), 1, "alice", "s3cret", []byte("raw")); err != nil {
				t.Errorf("FileSent: %v", err)
			}
		})
	}
	wg.Wait()

	conn := borrower.conn("alice")
	if len(conn.appended) != 4 {
		t.Errorf("appended %d copies, want 4", len(conn.appended))
	}
	if conn.released != 4 {
		t.Errorf("released %d leases, want 4", conn.released)
	}
}

// TestLockForReusesTheSameMutex pins the lock map's contract: one mutex per
// account, the same instance across calls, and none shared between accounts.
func TestLockForReusesTheSameMutex(t *testing.T) {
	f := newPoolSentFiler(&fakeSentBorrower{})

	first := f.lockFor("alice")
	if again := f.lockFor("alice"); again != first {
		t.Error("lockFor returned a different mutex for the same account")
	}
	if other := f.lockFor("bob"); other == first {
		t.Error("lockFor shared one mutex between accounts")
	}
}
