package imap_test

import (
	"runtime"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/updates"
)

// idleWatcher starts a watcher against the fake server on INBOX and returns it
// with a bus subscription, asserting it reaches IDLE before returning.
func idleWatcher(t *testing.T, srv *fakeServer, opts imap.WatcherOptions) (*imap.Watcher, *updates.Subscription) {
	t.Helper()
	bus := updates.NewBus()
	t.Cleanup(bus.Close)

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, opts)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	sub := bus.Subscribe(8)
	w.Start(t.Context())
	t.Cleanup(func() {
		if err := w.Stop(); err != nil {
			t.Logf("watcher stop: %v", err)
		}
	})
	waitFor(t, 2*time.Second, func() bool { return srv.idleConnections() >= 1 },
		"watcher did not issue IDLE")
	return w, sub
}

// TestWatcherPublishesMailboxChanges proves each unsolicited server response
// reaches the bus as an event carrying the watched mailbox and the right kind.
func TestWatcherPublishesMailboxChanges(t *testing.T) {
	srv := newFakeServer(t)
	_, sub := idleWatcher(t, srv, imap.WatcherOptions{IdleReissue: time.Minute})

	srv.pushIdle("* 1 EXISTS\r\n")
	got := waitEvent(t, sub, updates.KindNew)
	if got.Mailbox != "INBOX" || got.NumMessages != 1 {
		t.Errorf("EXISTS event = %+v, want mailbox INBOX with NumMessages 1", got)
	}

	srv.pushIdle("* 1 EXPUNGE\r\n")
	got = waitEvent(t, sub, updates.KindExpunge)
	if got.Mailbox != "INBOX" || got.SeqNum != 1 {
		t.Errorf("EXPUNGE event = %+v, want mailbox INBOX with SeqNum 1", got)
	}

	srv.pushIdle("* 1 FETCH (FLAGS (\\Seen))\r\n")
	got = waitEvent(t, sub, updates.KindFlags)
	if got.Mailbox != "INBOX" || got.SeqNum != 1 {
		t.Errorf("FETCH event = %+v, want mailbox INBOX with SeqNum 1", got)
	}
}

// TestWatcherReissuesIdle proves the watcher ends and re-issues IDLE on its
// timer, keeping the command inside the server's cutoff, without opening
// another connection.
func TestWatcherReissuesIdle(t *testing.T) {
	srv := newFakeServer(t)
	idleWatcher(t, srv, imap.WatcherOptions{IdleReissue: 30 * time.Millisecond})

	waitFor(t, 3*time.Second, func() bool { return srv.idleCount() >= 3 },
		"watcher did not re-issue IDLE")

	if dials, _, _ := srv.stats(); dials != 1 {
		t.Errorf("dials = %d while re-issuing IDLE, want 1 (one connection in the budget)", dials)
	}
}

// TestWatcherRechecksUIDValidityOnReconnect proves a dropped connection is
// reconnected, the mailbox re-SELECTed, and a rotated UIDVALIDITY published as
// a reset so the consumer discards stale cache, before IDLE resumes.
func TestWatcherRechecksUIDValidityOnReconnect(t *testing.T) {
	srv := newFakeServer(t)
	srv.setUIDValidity(1000)
	_, sub := idleWatcher(t, srv, imap.WatcherOptions{
		IdleReissue: time.Minute,
		BackoffMin:  10 * time.Millisecond,
		BackoffMax:  20 * time.Millisecond,
	})

	srv.setUIDValidity(2000)
	srv.dropAll()

	got := waitEvent(t, sub, updates.KindReset)
	if got.Mailbox != "INBOX" {
		t.Errorf("reset event = %+v, want mailbox INBOX", got)
	}
	if _, _, selects := srv.stats(); selects < 2 {
		t.Errorf("selects = %d after reconnect, want >= 2 (re-SELECT)", selects)
	}

	// The watcher is idling on the new connection: a further change still lands.
	waitFor(t, 2*time.Second, func() bool { return srv.idleConnections() >= 1 },
		"watcher did not re-issue IDLE after reconnect")
	srv.pushIdle("* 4 EXISTS\r\n")
	if got := waitEvent(t, sub, updates.KindNew); got.NumMessages != 4 {
		t.Errorf("post-reconnect EXISTS event = %+v, want NumMessages 4", got)
	}
}

// TestWatcherStopReleasesConnection proves Stop ends the watcher goroutine and
// its connection, leaving no goroutine behind and no further dials.
func TestWatcherStopReleasesConnection(t *testing.T) {
	srv := newFakeServer(t)
	bus := updates.NewBus()
	defer bus.Close()

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{IdleReissue: time.Minute})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	waitFor(t, 2*time.Second, func() bool { return srv.idleConnections() >= 1 }, "watcher did not issue IDLE")

	baseline := runtime.NumGoroutine()
	if err := w.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("second Stop should be idempotent, got %v", err)
	}

	dialsAfterStop, _, _ := srv.stats()
	time.Sleep(100 * time.Millisecond) // a leaked reconnect loop would dial again
	if dials, _, _ := srv.stats(); dials != dialsAfterStop {
		t.Errorf("dials = %d after Stop, want no new connection beyond %d", dials, dialsAfterStop)
	}

	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline {
		t.Errorf("goroutines = %d after Stop, want <= %d: the watcher leaked one", got, baseline)
	}
}

// TestWatcherStopBeforeStart proves Stop is safe when the watcher never ran.
func TestWatcherStopBeforeStart(t *testing.T) {
	srv := newFakeServer(t)
	bus := updates.NewBus()
	defer bus.Close()

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("Stop before Start: %v", err)
	}
	if dials, _, _ := srv.stats(); dials != 0 {
		t.Errorf("dials = %d, want 0: Stop before Start must not dial", dials)
	}
}

// TestNewWatcherRejectsBadInput proves the constructor rejects the two inputs
// that would otherwise fail obscurely at runtime.
func TestNewWatcherRejectsBadInput(t *testing.T) {
	srv := newFakeServer(t)
	if _, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "", updates.NewBus(), imap.WatcherOptions{}); err == nil {
		t.Error("NewWatcher with an empty mailbox error = nil, want an error")
	}
	if _, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", nil, imap.WatcherOptions{}); err == nil {
		t.Error("NewWatcher with a nil bus error = nil, want an error")
	}
}

// waitFor polls cond until it holds or the timeout expires.
func waitFor(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal(msg)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitEvent returns the next event of the given kind, failing on timeout.
func waitEvent(t *testing.T, sub *updates.Subscription, kind updates.Kind) updates.Event {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case got := <-sub.Events():
			if got.Kind == kind {
				return got
			}
		case <-deadline:
			t.Fatalf("no %q event arrived", kind)
		}
	}
}
