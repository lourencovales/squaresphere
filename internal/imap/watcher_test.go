package imap_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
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

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		IdleReissue: time.Minute,
		// A short grace keeps the test fast; the default ceiling is
		// DefaultStopGrace, and either way the wait is bounded.
		StopGrace: 50 * time.Millisecond,
	})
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

// TestWatcherStartAfterStopExits proves a Start after Stop cannot spin an
// endless retry: the pool is already closed, so run observes ErrPoolClosed and
// returns without dialling or leaving a goroutine behind.
func TestWatcherStartAfterStopExits(t *testing.T) {
	srv := newFakeServer(t)
	bus := updates.NewBus()
	defer bus.Close()

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		BackoffMin: 10 * time.Millisecond,
		BackoffMax: time.Second,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("Stop before Start: %v", err)
	}

	baseline := runtime.NumGoroutine()
	w.Start(t.Context())

	deadline := time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline {
		t.Errorf("goroutines = %d after Start-after-Stop, want <= %d: the watcher retry loop survived", got, baseline)
	}
	if dials, _, _ := srv.stats(); dials != 0 {
		t.Errorf("dials = %d after Start-after-Stop, want 0: a closed pool must not be dialled", dials)
	}
}

// recordingHandler captures the backoff values the watcher logs on each
// reconnect, so a test can assert how the backoff evolved.
type recordingHandler struct {
	mu       sync.Mutex
	backoffs []time.Duration
}

func (h *recordingHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *recordingHandler) Handle(_ context.Context, r slog.Record) error {
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "backoff" {
			h.mu.Lock()
			h.backoffs = append(h.backoffs, a.Value.Duration())
			h.mu.Unlock()
		}
		return true
	})
	return nil
}

func (h *recordingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *recordingHandler) WithGroup(string) slog.Handler      { return h }

// last returns the most recently logged backoff.
func (h *recordingHandler) last() (time.Duration, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.backoffs) == 0 {
		return 0, false
	}
	return h.backoffs[len(h.backoffs)-1], true
}

// TestWatcherResetsBackoffAfterHealthySession proves the backoff returns to the
// minimum once an IDLE run has survived its re-issue interval, so a drop after
// a long healthy session retries at the minimum rather than inheriting the max
// backoff grown by earlier rapid drops.
func TestWatcherResetsBackoffAfterHealthySession(t *testing.T) {
	srv := newFakeServer(t)
	bus := updates.NewBus()
	defer bus.Close()

	const minBackoff = 10 * time.Millisecond
	rec := &recordingHandler{}
	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		IdleReissue: 20 * time.Millisecond,
		BackoffMin:  minBackoff,
		BackoffMax:  time.Second,
		Logger:      slog.New(rec),
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	t.Cleanup(func() {
		if err := w.Stop(); err != nil {
			t.Logf("watcher stop: %v", err)
		}
	})
	waitFor(t, 2*time.Second, func() bool { return srv.idleConnections() >= 1 }, "watcher did not issue IDLE")

	// Grow the backoff with rapid drops: each reconnect doubles it.
	for range 5 {
		before, _, _ := srv.stats()
		srv.dropAll()
		waitFor(t, 3*time.Second, func() bool {
			dials, _, _ := srv.stats()
			return dials > before && srv.idleConnections() >= 1
		}, "watcher did not reconnect")
	}

	// Let this reconnect survive a re-issue before dropping it again.
	time.Sleep(3 * 20 * time.Millisecond)

	before, _, _ := srv.stats()
	srv.dropAll()
	waitFor(t, 3*time.Second, func() bool {
		dials, _, _ := srv.stats()
		return dials > before && srv.idleConnections() >= 1
	}, "watcher did not reconnect after the healthy session")

	got, ok := rec.last()
	if !ok {
		t.Fatal("no reconnect backoff was logged")
	}
	if got != minBackoff {
		t.Errorf("backoff after a healthy session = %v, want %v (reset after surviving the IDLE interval)", got, minBackoff)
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

// haltIdleServer is a minimal IMAP server whose IDLE accepts the command and
// then ignores DONE without ever closing the socket: the half-open peer a
// resuming laptop or a flapping VPN leaves behind. The pool tests' fakeServer
// answers DONE, which is the case that already worked.
type haltIdleServer struct {
	host string
	port int
	// idled is closed when the first IDLE arrives, so a test knows the watcher
	// is inside the command before it asks for a stop.
	idled chan struct{}
}

// newHaltIdleServer starts a server for one test and closes it at cleanup.
func newHaltIdleServer(t *testing.T) *haltIdleServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	srv := &haltIdleServer{idled: make(chan struct{})}
	var once sync.Once
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			go srv.serve(conn, &once)
		}
	}()
	t.Cleanup(func() { tlsLn.Close() })

	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatalf("split addr: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	srv.host, srv.port = host, port
	return srv
}

// config returns the client configuration pointing at the server.
func (s *haltIdleServer) config() imap.Config {
	return imap.Config{Host: s.host, Port: s.port, TLSConfig: &tls.Config{InsecureSkipVerify: true}}
}

// serve answers just enough of the session to reach IDLE, then swallows DONE.
func (s *haltIdleServer) serve(conn net.Conn, once *sync.Once) {
	defer conn.Close()
	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] halting server ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, _, _ := strings.Cut(rest, " ")
		switch strings.ToUpper(command) {
		case "LOGIN":
			fmt.Fprintf(conn, "%s OK [CAPABILITY IMAP4rev1] LOGIN completed\r\n", tag)
		case "SELECT":
			fmt.Fprintf(conn, "* 0 EXISTS\r\n* OK [UIDVALIDITY 1] UIDs valid\r\n* OK [UIDNEXT 1] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n", tag)
		case "IDLE":
			fmt.Fprintf(conn, "+ idling\r\n")
			once.Do(func() { close(s.idled) })
			// Deliberately never answer DONE and never close: the socket stays
			// half-open, which is the state that wedges a pending read. The loop
			// returns only when the client gives up and closes its end.
			for {
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
			}
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// TestWatcherStopReturnsWhenTheServerNeverAcknowledges proves Stop cannot hang
// on a half-open socket. The watcher is idling against a peer that never
// answers DONE, so the cancellation branch's wait for the IDLE reply has nothing
// to wait for; Stop must still return, or every caller behind it — the realtime
// manager holds its mutex when it stops a watcher — stalls with it.
func TestWatcherStopReturnsWhenTheServerNeverAcknowledges(t *testing.T) {
	srv := newHaltIdleServer(t)
	bus := updates.NewBus()
	defer bus.Close()

	w, err := imap.NewWatcher(srv.config(), "alice", "s3cret", "INBOX", bus, imap.WatcherOptions{
		IdleReissue: time.Minute,
		// A short grace keeps the test fast; the default ceiling is
		// DefaultStopGrace, and either way the wait is bounded.
		StopGrace: 50 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	w.Start(t.Context())
	select {
	case <-srv.idled:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher never issued IDLE")
	}

	stopped := make(chan error, 1)
	go func() { stopped <- w.Stop() }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Errorf("Stop: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return within 2s: the half-open IDLE socket never answers DONE")
	}
}
