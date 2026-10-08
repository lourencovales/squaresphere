package server

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

// draftMessage is one message in the fake \Drafts mailbox. The id lets the
// expunge step remove exactly the messages a prior SEARCH observed.
type draftMessage struct {
	id     int
	marker string
	raw    []byte
}

// fakeDraftStore models the server side of a draft replacement: SEARCH for the
// marked drafts, EXPUNGE that snapshot, then APPEND the new draft. A deliberate
// delay between the snapshot and the commit widens the interleave window, so a
// saver that did not serialize per user would overlap two replacements.
type fakeDraftStore struct {
	mu          sync.Mutex
	drafts      map[string][]draftMessage
	nextID      int
	inFlight    int
	maxInFlight int
}

func newFakeDraftStore() *fakeDraftStore {
	return &fakeDraftStore{drafts: map[string][]draftMessage{}}
}

// Borrow hands out a connection bound to username, mirroring the pool checkout.
func (s *fakeDraftStore) Borrow(_ context.Context, username, _ string) (draftConn, error) {
	return &fakeDraftConn{store: s, user: username}, nil
}

// ReplaceDraft mirrors the IMAP sequence the real Conn.ReplaceDraft runs.
func (s *fakeDraftStore) replace(user string, raw []byte, marker string) error {
	s.mu.Lock()
	s.inFlight++
	s.maxInFlight = max(s.maxInFlight, s.inFlight)
	snapshot := slices.Clone(s.drafts[user])
	s.mu.Unlock()

	// The SEARCH -> APPEND window during which another save could interleave.
	time.Sleep(10 * time.Millisecond)

	s.mu.Lock()
	s.nextID++
	next := slices.DeleteFunc(s.drafts[user], func(m draftMessage) bool {
		return slices.ContainsFunc(snapshot, func(seen draftMessage) bool { return seen.id == m.id })
	})
	next = append(next, draftMessage{id: s.nextID, marker: marker, raw: slices.Clone(raw)})
	s.drafts[user] = next
	s.inFlight--
	s.mu.Unlock()
	return nil
}

func (s *fakeDraftStore) draftCount(user string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.drafts[user])
}

func (s *fakeDraftStore) peakInFlight() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxInFlight
}

// fakeDraftConn is the borrowed connection the store hands out.
type fakeDraftConn struct {
	store *fakeDraftStore
	user  string
}

func (c *fakeDraftConn) ReplaceDraft(_ context.Context, raw []byte, marker string) error {
	return c.store.replace(c.user, raw, marker)
}

func (c *fakeDraftConn) Release() {}

// TestPoolDraftSaverSerializesPerUser proves overlapping saves for one account
// cannot interleave their SEARCH/EXPUNGE/APPEND and strand a duplicate draft:
// the end state is exactly one draft and the replacements never overlap.
func TestPoolDraftSaverSerializesPerUser(t *testing.T) {
	store := newFakeDraftStore()
	saver := &PoolDraftSaver{borrower: store}

	const saves = 8
	var wg sync.WaitGroup
	errs := make(chan error, saves)
	for i := range saves {
		wg.Go(func() {
			if err := saver.SaveDraft(t.Context(), "alice@example.org", "s3cret", fmt.Appendf(nil, "draft %d", i)); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("SaveDraft: %v", err)
	}

	if got := store.draftCount("alice@example.org"); got != 1 {
		t.Errorf("drafts after %d concurrent saves = %d, want exactly 1", saves, got)
	}
	if got := store.peakInFlight(); got != 1 {
		t.Errorf("peak concurrent ReplaceDraft calls = %d, want 1 (saves not serialized per user)", got)
	}
}
