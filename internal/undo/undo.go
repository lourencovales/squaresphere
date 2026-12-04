// Package undo holds a small, bounded stack of reversible commands: one entry
// per destructive action the app can take back, alive for a short window and
// claimed by exactly one undo.
//
// The stack is per account, keyed by the user id the caller pushes under, so
// one account's activity neither evicts another's entries nor can claim them.
//
// The parameters are the ones Aerion shipped (50 entries, 30 seconds), and the
// stack is timer-free: every access prunes the entries that have outlived the
// timeout, so a stack nobody touches holds nothing that can still be undone and
// a server that is idle holds no goroutine. Expiry and capacity are the whole
// policy — an entry that has been pruned, claimed, or was never pushed answers
// ErrNotFound and its command is never run.
package undo

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"
)

// The stack's parameters. They are named here because the toast's dismissal
// timer (static/toast.js) and the stack's expiry are the same 30 seconds: a toast
// offering an undo that had already expired would be a lie, so the two numbers
// travel together.
const (
	// DefaultMaxSize is how many undoable actions one stack remembers.
	DefaultMaxSize = 50
	// DefaultTimeout is how long an entry stays undoable after it was pushed.
	DefaultTimeout = 30 * time.Second
)

// ErrNotFound reports an id the stack cannot undo: never pushed, already
// claimed, pruned by expiry, or owned by another account. The four are one
// answer on purpose — a caller must not be able to tell a stranger's entry from
// one that timed out.
var ErrNotFound = errors.New("undo: no undoable entry with that id")

// Entry is one undoable action.
type Entry struct {
	// ID identifies the entry in a URL. It is unguessable (crypto/rand), so an
	// undo cannot be reached by counting.
	ID string
	// Owner is the account the action belongs to; Take reports ErrNotFound for
	// any other account.
	Owner int64
	// Description says what the action did, in the words the toast shows.
	Description string
	// Created is when the entry was pushed; the timeout runs from here.
	Created time.Time
	// Undo performs the inverse of the action. It is nil-safe only where a
	// caller pushed nothing to undo.
	Undo func(ctx context.Context) error
}

// Stack is a bounded, self-expiring set of per-account stacks of entries,
// oldest first within an account. The key is the account's user id: Push files
// an entry under its owner and Take looks only in that owner's stack, so the
// capacity, the eviction order and the claim all stay inside one account. It is
// safe for concurrent use: the handlers that push and claim entries run on
// separate requests.
type Stack struct {
	mu      sync.Mutex
	maxSize int
	timeout time.Duration
	now     func() time.Time
	byOwner map[int64][]Entry
}

// NewStack returns a stack holding at most maxSize entries, each undoable for
// timeout. A non-positive maxSize or timeout takes the default, so a caller
// cannot build a stack that remembers nothing.
func NewStack(maxSize int, timeout time.Duration) *Stack {
	if maxSize <= 0 {
		maxSize = DefaultMaxSize
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &Stack{maxSize: maxSize, timeout: timeout, now: time.Now, byOwner: map[int64][]Entry{}}
}

// Push records undo as one undoable action owned by owner and returns the entry
// with the id and creation time this stack assigned. The entry is filed in the
// owner's own stack, whose oldest entry is evicted once it holds maxSize, so no
// account can grow the stack past maxSize or push another account's entry out.
func (s *Stack) Push(owner int64, description string, undo func(context.Context) error) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.prune(owner)
	entry := Entry{
		ID:          rand.Text(),
		Owner:       owner,
		Description: description,
		Created:     s.now(),
		Undo:        undo,
	}
	if len(entries) >= s.maxSize {
		entries = append(entries[:0], entries[1:]...)
	}
	entries = append(entries, entry)
	s.byOwner[owner] = entries
	return entry
}

// Take claims the live entry id for owner and returns it, removing it from that
// owner's stack so a second Take cannot run the command twice. Only the owner's
// stack is searched, so an entry another account created is unreachable even
// with its id: the undo carries the message id and target folder, and running it
// against the wrong account would act on the wrong mailbox. An expired, unknown,
// already-claimed or foreign entry answers ErrNotFound and is not returned, so
// the caller never reaches a command it must not run.
func (s *Stack) Take(id string, owner int64) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries := s.prune(owner)
	for i, entry := range entries {
		if entry.ID != id {
			continue
		}
		entries = append(entries[:i], entries[i+1:]...)
		s.store(owner, entries)
		return entry, nil
	}
	return Entry{}, ErrNotFound
}

// prune drops the owner's entries that have reached the timeout, oldest first,
// and returns what is left. It runs on every access instead of on a timer, which
// is why the stack needs no background goroutine: an entry's whole life is
// decided by the clock its next reader brings. An owner with nothing left is
// removed from the map, so expired accounts do not accumulate.
func (s *Stack) prune(owner int64) []Entry {
	now := s.now()
	entries := s.byOwner[owner]
	live := entries[:0]
	for _, entry := range entries {
		if now.Sub(entry.Created) < s.timeout {
			live = append(live, entry)
		}
	}
	clear(entries[len(live):])
	s.store(owner, live)
	return live
}

// store files entries as the owner's stack, deleting the owner entirely once the
// stack is empty.
func (s *Stack) store(owner int64, entries []Entry) {
	if len(entries) == 0 {
		delete(s.byOwner, owner)
		return
	}
	s.byOwner[owner] = entries
}
