package server

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
)

// TestSingleFlightSharesBeginAndFillsOnce proves concurrent requests for one
// mailbox share a single begin (the newest-page write) and a single background
// fill, so a burst of first visits cannot each race to populate the folder.
func TestSingleFlightSharesBeginAndFillsOnce(t *testing.T) {
	f := newSingleFlight()
	key := syncKey{userID: 7, mailbox: "INBOX"}

	var beginCalls, fillCalls atomic.Int32
	beginStarted := make(chan struct{})
	release := make(chan struct{})
	fillRelease := make(chan struct{})
	fillDone := make(chan struct{})

	begin := func(context.Context) error {
		beginCalls.Add(1)
		close(beginStarted)
		<-release
		return nil
	}
	fill := func() {
		fillCalls.Add(1)
		<-fillRelease
		close(fillDone)
	}

	firstErr := make(chan error, 1)
	go func() { firstErr <- f.do(context.Background(), key, begin, fill) }()
	<-beginStarted // the run is registered; a second caller must join it

	secondErr := make(chan error, 1)
	go func() { secondErr <- f.do(context.Background(), key, begin, fill) }()

	close(release) // page 1 written; the fill now blocks, keeping the run in flight
	if err := <-firstErr; err != nil {
		t.Fatalf("first do: %v", err)
	}
	if err := <-secondErr; err != nil {
		t.Fatalf("second do: %v", err)
	}
	if got := beginCalls.Load(); got != 1 {
		t.Errorf("begin calls = %d, want 1 shared across both callers", got)
	}

	close(fillRelease)
	<-fillDone
	if got := fillCalls.Load(); got != 1 {
		t.Errorf("fill calls = %d, want exactly 1", got)
	}
	// The completed run is no longer tracked, so a later request begins afresh.
	if err := f.do(context.Background(), key, func(context.Context) error {
		beginCalls.Add(1)
		return nil
	}, func() {}); err != nil {
		t.Fatalf("follow-up do: %v", err)
	}
	if got := beginCalls.Load(); got != 2 {
		t.Errorf("begin calls = %d, want 2 so a finished run does not block a later sync", got)
	}
}

// TestSingleFlightBeginFailureAllowsRetry proves a failed begin is not cached:
// the next request begins again, and no fill runs for the failure.
func TestSingleFlightBeginFailureAllowsRetry(t *testing.T) {
	f := newSingleFlight()
	key := syncKey{userID: 1, mailbox: "INBOX"}
	wantErr := errors.New("imap unavailable")

	var beginCalls, fillCalls atomic.Int32
	fillDone := make(chan struct{})

	err := f.do(context.Background(), key, func(context.Context) error {
		beginCalls.Add(1)
		return wantErr
	}, func() { fillCalls.Add(1) })
	if !errors.Is(err, wantErr) {
		t.Fatalf("do = %v, want %v", err, wantErr)
	}
	if fillCalls.Load() != 0 {
		t.Errorf("fill calls after a failed begin = %d, want 0", fillCalls.Load())
	}

	err = f.do(context.Background(), key, func(context.Context) error {
		beginCalls.Add(1)
		return nil
	}, func() { fillCalls.Add(1); close(fillDone) })
	if err != nil {
		t.Fatalf("retry do: %v", err)
	}
	<-fillDone
	if got := beginCalls.Load(); got != 2 {
		t.Errorf("begin calls = %d, want 2 (a failure must not be cached)", got)
	}
	if got := fillCalls.Load(); got != 1 {
		t.Errorf("fill calls = %d, want 1 after the successful retry", got)
	}
}

// TestSingleFlightDifferentKeysRunIndependently proves two mailboxes do not
// share a run: each begins and fills on its own.
func TestSingleFlightDifferentKeysRunIndependently(t *testing.T) {
	f := newSingleFlight()
	var began, filled atomic.Int32
	fillDone := make(chan struct{}, 2)

	do := func(key syncKey) {
		if err := f.do(context.Background(), key,
			func(context.Context) error { began.Add(1); return nil },
			func() { filled.Add(1); fillDone <- struct{}{} },
		); err != nil {
			t.Errorf("do(%+v): %v", key, err)
		}
	}
	do(syncKey{userID: 1, mailbox: "INBOX"})
	do(syncKey{userID: 1, mailbox: "Sent"})
	do(syncKey{userID: 2, mailbox: "INBOX"})

	for range 3 {
		<-fillDone
	}
	if began.Load() != 3 || filled.Load() != 3 {
		t.Errorf("began/filled = %d/%d, want 3/3", began.Load(), filled.Load())
	}
}
