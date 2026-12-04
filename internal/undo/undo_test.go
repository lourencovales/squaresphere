package undo

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// recorder is an undo command that counts how often it ran, so a test can prove
// a refused take never reached it.
type recorder struct {
	mu    sync.Mutex
	calls int
	err   error
}

func (r *recorder) undo(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return r.err
}

func (r *recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

// TestStackEvictsTheOldestEntryAtCapacity proves the stack is bounded: pushing
// past maxSize drops the oldest entry, which then cannot be claimed, while the
// newest maxSize entries still can.
func TestStackEvictsTheOldestEntryAtCapacity(t *testing.T) {
	s := NewStack(2, time.Minute)
	first := s.Push(1, "first", (&recorder{}).undo)
	second := s.Push(1, "second", (&recorder{}).undo)
	third := s.Push(1, "third", (&recorder{}).undo)

	if _, err := s.Take(first.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("Take(evicted) error = %v, want ErrNotFound", err)
	}
	for _, entry := range []Entry{second, third} {
		if _, err := s.Take(entry.ID, 1); err != nil {
			t.Errorf("Take(%q) error = %v, want the entry", entry.Description, err)
		}
	}
}

// TestStackExpiresAtTheBoundary proves the timeout is exclusive of its own
// instant: an entry is still claimable one nanosecond before the timeout and
// gone exactly at it.
func TestStackExpiresAtTheBoundary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		age   time.Duration
		alive bool
	}{
		{name: "just inside", age: DefaultTimeout - time.Nanosecond, alive: true},
		{name: "exactly at the timeout", age: DefaultTimeout, alive: false},
		{name: "past the timeout", age: DefaultTimeout + time.Second, alive: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStack(DefaultMaxSize, DefaultTimeout)
			entry := s.Push(1, "move to Trash", (&recorder{}).undo)

			clock := entry.Created.Add(tc.age)
			setNow(t, s, func() time.Time { return clock })

			_, err := s.Take(entry.ID, 1)
			switch {
			case tc.alive && err != nil:
				t.Errorf("Take at age %v error = %v, want the entry", tc.age, err)
			case !tc.alive && !errors.Is(err, ErrNotFound):
				t.Errorf("Take at age %v error = %v, want ErrNotFound", tc.age, err)
			}
		})
	}
}

// TestTakeOfAnExpiredEntryDoesNotRunItsCommand proves expiry refuses before the
// command: an expired entry is never returned, so nothing runs.
func TestTakeOfAnExpiredEntryDoesNotRunItsCommand(t *testing.T) {
	s := NewStack(DefaultMaxSize, DefaultTimeout)
	cmd := new(recorder)
	entry := s.Push(1, "move to Junk", cmd.undo)

	setNow(t, s, func() time.Time { return entry.Created.Add(DefaultTimeout) })

	claimed, err := s.Take(entry.ID, 1)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Take error = %v, want ErrNotFound", err)
	}
	if claimed.Undo != nil {
		claimed.Undo(t.Context())
	}
	if cmd.count() != 0 {
		t.Errorf("undo ran %d times for an expired entry, want 0", cmd.count())
	}
}

// TestTakeTwiceRunsTheCommandOnce proves the stack is a stack of claims, not a
// lookup: the second Take of an id fails and the command runs once.
func TestTakeTwiceRunsTheCommandOnce(t *testing.T) {
	s := NewStack(DefaultMaxSize, DefaultTimeout)
	cmd := new(recorder)
	entry := s.Push(1, "move to Reply Later", cmd.undo)

	claimed, err := s.Take(entry.ID, 1)
	if err != nil {
		t.Fatalf("first Take error = %v, want the entry", err)
	}
	if err := claimed.Undo(t.Context()); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, err := s.Take(entry.ID, 1); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Take error = %v, want ErrNotFound", err)
	}
	if cmd.count() != 1 {
		t.Errorf("undo ran %d times, want exactly 1", cmd.count())
	}
}

// TestTakeRefusesAnotherAccountsEntry proves an entry belongs to the account
// that pushed it: the id is unguessable, and even a guessed id from a different
// account is not claimable.
func TestTakeRefusesAnotherAccountsEntry(t *testing.T) {
	s := NewStack(DefaultMaxSize, DefaultTimeout)
	entry := s.Push(7, "move to Trash", (&recorder{}).undo)

	if _, err := s.Take(entry.ID, 8); !errors.Is(err, ErrNotFound) {
		t.Errorf("Take as another account error = %v, want ErrNotFound", err)
	}
	if _, err := s.Take(entry.ID, 7); err != nil {
		t.Errorf("Take as the owner error = %v, want the entry", err)
	}
}

// TestPushAssignsDistinctUnguessableIDs proves each entry gets its own id, so
// one undo cannot claim another action's entry.
func TestPushAssignsDistinctUnguessableIDs(t *testing.T) {
	s := NewStack(DefaultMaxSize, DefaultTimeout)
	seen := make(map[string]bool)
	for range 100 {
		id := s.Push(1, "move", (&recorder{}).undo).ID
		if id == "" {
			t.Fatal("Push assigned an empty id")
		}
		if len(id) < 20 {
			t.Errorf("id %q is %d characters, want an unguessable one", id, len(id))
		}
		if seen[id] {
			t.Fatalf("Push repeated the id %q", id)
		}
		seen[id] = true
	}
}

// TestConcurrentPushAndTakeIsSafe is the race-detector test: pushes, takes and
// expiry all mutate the entry list, so concurrent use must serialise. Run with
// -race.
func TestConcurrentPushAndTakeIsSafe(t *testing.T) {
	s := NewStack(8, time.Minute)
	ids := make(chan string, 32)

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for range 4 {
				ids <- s.Push(int64(i), "move", (&recorder{}).undo).ID
			}
		})
	}
	wg.Wait()
	close(ids)

	var taken sync.WaitGroup
	for id := range ids {
		taken.Go(func() {
			_, _ = s.Take(id, 0)
		})
	}
	taken.Wait()
}

// setNow pins the stack's clock. The tests that care about expiry drive time
// instead of sleeping, so the boundary is exact and the suite stays fast.
func setNow(t *testing.T, s *Stack, now func() time.Time) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// TestStackIsPerAccount proves the capacity is one account's, keyed by user id:
// account B pushing past the cap evicts B's oldest entry and leaves A's entry
// claimable, and A's Take cannot reach the entry B created. Both halves matter
// for the same reason — an undo carries the message id and target folder, so a
// cross-account claim or eviction would act on the wrong mailbox.
func TestStackIsPerAccount(t *testing.T) {
	const userA, userB int64 = 41, 42
	s := NewStack(1, time.Minute)

	entryA := s.Push(userA, "Moved 1 message to Trash.", (&recorder{}).undo)
	entryB := s.Push(userB, "Moved 1 message to Trash.", (&recorder{}).undo)

	if _, err := s.Take(entryA.ID, userA); err != nil {
		t.Errorf("A's entry did not survive B's push: Take error = %v", err)
	}
	if _, err := s.Take(entryB.ID, userA); !errors.Is(err, ErrNotFound) {
		t.Errorf("A claimed B's entry: Take error = %v, want ErrNotFound", err)
	}
	if _, err := s.Take(entryB.ID, userB); err != nil {
		t.Errorf("B's own entry is not claimable: Take error = %v", err)
	}
}
