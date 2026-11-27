// Package undo holds a small, bounded stack of reversible commands: one entry
// per destructive action the app can take back, alive for a short window and
// claimed by exactly one undo.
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

// Stack is a bounded, self-expiring stack of entries, oldest first. It is safe
// for concurrent use: the handlers that push and claim entries run on separate
// requests.
type Stack struct {
	mu      sync.Mutex
	maxSize int
	timeout time.Duration
	now     func() time.Time
	entries []Entry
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
	return &Stack{maxSize: maxSize, timeout: timeout, now: time.Now}
}

// Push records undo as one undoable action owned by owner and returns the entry
// with the id and creation time this stack assigned. The oldest entry is
// evicted once the stack is full, so the stack never grows past maxSize.
func (s *Stack) Push(owner int64, description string, undo func(context.Context) error) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune()
	entry := Entry{
		ID:          rand.Text(),
		Owner:       owner,
		Description: description,
		Created:     s.now(),
		Undo:        undo,
	}
	if len(s.entries) >= s.maxSize {
		s.entries = append(s.entries[:0], s.entries[1:]...)
	}
	s.entries = append(s.entries, entry)
	return entry
}

// Take claims the live entry id for owner and returns it, removing it from the
// stack so a second Take cannot run the command twice. An expired, unknown,
// already-claimed or foreign entry answers ErrNotFound and is not returned, so
// the caller never reaches a command it must not run.
func (s *Stack) Take(id string, owner int64) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prune()
	for i, entry := range s.entries {
		if entry.ID != id || entry.Owner != owner {
			continue
		}
		s.entries = append(s.entries[:i], s.entries[i+1:]...)
		return entry, nil
	}
	return Entry{}, ErrNotFound
}

// prune drops the entries that have reached the timeout, oldest first. It runs
// on every access instead of on a timer, which is why the stack needs no
// background goroutine: an entry's whole life is decided by the clock its next
// reader brings.
func (s *Stack) prune() {
	now := s.now()
	live := s.entries[:0]
	for _, entry := range s.entries {
		if now.Sub(entry.Created) < s.timeout {
			live = append(live, entry)
		}
	}
	clear(s.entries[len(live):])
	s.entries = live
}
