package server

import (
	"context"

	"log/slog"
	"runtime/debug"
	"sync"
)

// syncKey identifies one mailbox's progressive cold sync, shared across every
// request for the same account and folder.
type syncKey struct {
	userID  int64
	mailbox string
}

// flight is one in-progress cold sync as seen by the callers waiting on it.
type flight struct {
	// begun is closed once the newest page has been written (or begin failed),
	// so a caller arriving mid-cold-sync waits for page 1 rather than reading
	// an empty cache and rendering a phantom empty state.
	begun chan struct{}
	// err is begin's result. Written before begun is closed; read only after
	// receiving from begun, so the channel close publishes it.
	err error
}

// singleFlight deduplicates progressive cold syncs per mailbox: concurrent
// requests for the same cold folder share one begin (which writes the newest
// page) and one detached fill (which writes the older pages). It is the
// coordination that keeps a burst of first visits from racing to populate the
// same folder.
//
// A completed fill removes the key, so the next request starts a fresh sync;
// that also makes a crashed partial sync restartable, because a later request
// for a mailbox still marked syncing finds no in-flight run and begins again.
type singleFlight struct {
	mu   sync.Mutex
	runs map[syncKey]*flight
}

// newSingleFlight returns an empty coordinator.
func newSingleFlight() *singleFlight {
	return &singleFlight{runs: make(map[syncKey]*flight)}
}

// do runs begin exactly once for key across concurrent callers. begin must
// write the mailbox's newest page before returning. Callers that arrive while
// begin is running wait for it and receive its error, so they never observe the
// pre-page-1 cache. On success, fill runs once in the background after begin
// returns; it is expected to finish the remaining pages and must not be tied to
// the requesting context.
func (f *singleFlight) do(ctx context.Context, key syncKey, begin func(context.Context) error, fill func()) error {
	f.mu.Lock()
	if fl, ok := f.runs[key]; ok {
		f.mu.Unlock()
		select {
		case <-fl.begun:
			return fl.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	fl := &flight{begun: make(chan struct{})}
	f.runs[key] = fl
	f.mu.Unlock()

	err := begin(ctx)
	fl.err = err
	close(fl.begun)

	if err != nil {
		f.mu.Lock()
		delete(f.runs, key)
		f.mu.Unlock()
		return err
	}

	go func() {
		defer func() {
			f.mu.Lock()
			delete(f.runs, key)
			f.mu.Unlock()
		}()
		defer func() {
			if r := recover(); r != nil {
				// A panicking fill would take down every session, not just this
				// mailbox's cold sync. It is reported at error with its stack and
				// then exits: the flight entry is already gone, so the folder stays
				// partially cached and the next request plans the sync again — the
				// honest degradation, with no upstream left to report to because
				// every caller waiting on begin was answered before fill started.
				slog.Default().ErrorContext(context.Background(),
					"server: cold-sync fill panicked; folder stays partially cached",
					"panic", r, "stack", string(debug.Stack()))
			}
		}()
		fill()
	}()
	return nil
}
