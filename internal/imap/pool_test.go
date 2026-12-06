package imap_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// TestPoolReusesConnection proves that a released connection is handed back out
// instead of dialling and logging in again, so HTTP requests share one session.
func TestPoolReusesConnection(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 2})

	first := acquire(t, p)
	if _, err := first.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	firstClient := first.Client()
	first.Release()

	second := acquire(t, p)
	secondClient := second.Client()
	second.Release()

	if firstClient != secondClient {
		t.Errorf("second Acquire returned a different connection; want the pooled one reused")
	}
	if dials, logins, _ := srv.stats(); dials != 1 || logins != 1 {
		t.Errorf("after two Acquires stats = dials %d logins %d, want 1 and 1 (no new LOGIN per request)", dials, logins)
	}
}

// TestPoolCapsConcurrentConnections proves the pool never opens more than the
// configured cap, even when far more callers contend for connections.
func TestPoolCapsConcurrentConnections(t *testing.T) {
	srv := newFakeServer(t)
	const maxConns = 2
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: maxConns})

	ctx := t.Context()
	var (
		wg          sync.WaitGroup
		inFlight    atomic.Int32
		maxObserved atomic.Int32
		mu          sync.Mutex
		clients     = map[*imap.Client]bool{}
		errs        = make(chan error, 12)
	)
	for range 12 {
		wg.Go(func() {
			c, err := p.Acquire(ctx)
			if err != nil {
				errs <- err
				return
			}
			now := inFlight.Add(1)
			for {
				peak := maxObserved.Load()
				if now <= peak || maxObserved.CompareAndSwap(peak, now) {
					break
				}
			}
			mu.Lock()
			clients[c.Client()] = true
			mu.Unlock()

			if _, err := c.Select(ctx, "INBOX"); err != nil {
				errs <- err
			}
			// Hold briefly so checkouts genuinely overlap.
			time.Sleep(20 * time.Millisecond)

			inFlight.Add(-1)
			c.Release()
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Acquire: %v", err)
	}

	if got := maxObserved.Load(); got > maxConns {
		t.Errorf("max concurrent checkouts = %d, want <= %d", got, maxConns)
	}
	if got := len(clients); got > maxConns {
		t.Errorf("pool opened %d distinct connections, want <= %d", got, maxConns)
	}
	if dials, _, _ := srv.stats(); dials > maxConns {
		t.Errorf("server saw %d dials, want <= %d", dials, maxConns)
	}
}

// TestPoolAcquireHonoursContextWhenExhausted proves Acquire waits for a free
// connection and returns the context error when the cap is held and ctx ends.
func TestPoolAcquireHonoursContextWhenExhausted(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1})

	held := acquire(t, p)

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := p.Acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Acquire with exhausted pool error = %v, want context.DeadlineExceeded", err)
	}

	held.Release()

	// The slot freed by Release is immediately reusable.
	reused := acquire(t, p)
	reused.Release()
	if dials, _, _ := srv.stats(); dials != 1 {
		t.Errorf("dials = %d after reuse, want 1", dials)
	}
}

// TestPoolAcquireWakesOnRelease proves an Acquire blocked on the semaphore wakes
// and succeeds when another goroutine returns its connection, not only when its
// context expires.
func TestPoolAcquireWakesOnRelease(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1})

	held := acquire(t, p)

	type result struct {
		conn *imap.Conn
		err  error
	}
	acquired := make(chan result, 1)
	go func() {
		c, err := p.Acquire(t.Context())
		acquired <- result{c, err}
	}()

	// Let the waiter block on the exhausted semaphore before releasing.
	time.Sleep(50 * time.Millisecond)
	held.Release()

	select {
	case r := <-acquired:
		if r.err != nil {
			t.Fatalf("Acquire after Release: %v", r.err)
		}
		r.conn.Release()
	case <-time.After(2 * time.Second):
		t.Fatal("Acquire did not wake when the held connection was released")
	}
}

// TestPoolAcquireBoundsStalledLogin proves a server that completes the TLS
// handshake but never answers LOGIN cannot hang Acquire: the bounded wait
// returns an error instead of blocking forever while holding a semaphore token.
func TestPoolAcquireBoundsStalledLogin(t *testing.T) {
	srv := newFakeServer(t)
	srv.setStallLogin(true)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()

	start := time.Now()
	if _, err := p.Acquire(ctx); err == nil {
		t.Fatal("Acquire against a server that never answers LOGIN error = nil, want a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Acquire took %v; want it bounded by the command timeout", elapsed)
	}
}

// TestConnSelectBounded proves the caller-driven SELECT is bounded too: a
// server that accepts SELECT but never answers cannot hang the caller.
func TestConnSelectBounded(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})
	c := acquire(t, p)
	srv.setStallSelect(true)

	start := time.Now()
	if _, err := c.Select(t.Context(), "INBOX"); err == nil {
		t.Fatal("Select against a stalled server error = nil, want a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("Select took %v; want it bounded by the command timeout", elapsed)
	}
	c.Release()
}

// TestConnListFoldersBounded proves the folder listing is bounded. LIST is
// issued while rendering the folder pane, and a server that accepts the command
// and then stalls would otherwise hold that render open with no error to time
// out on — the failure mode a refused connection does not have.
func TestConnListFoldersBounded(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})
	c := acquire(t, p)
	srv.setStallList(true)

	start := time.Now()
	if _, err := c.ListFolders(t.Context()); err == nil {
		t.Fatal("ListFolders against a stalled server error = nil, want a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("ListFolders took %v; want it bounded by the command timeout", elapsed)
	}
	c.Release()
}

// TestConnQuotaRootBounded covers the exact scenario the v1.0 support document
// promises: a server that answers CAPABILITY advertising QUOTA, then stalls on
// GETQUOTAROOT. The quota footer renders with the folder pane, so an unbounded
// wait here hangs the mailbox page.
func TestConnQuotaRootBounded(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})
	c := acquire(t, p)
	srv.setQuota(true)
	srv.setStallQuota(true)

	start := time.Now()
	if _, err := c.QuotaRoot(t.Context(), "INBOX"); err == nil {
		t.Fatal("QuotaRoot against a stalled server error = nil, want a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("QuotaRoot took %v; want it bounded by the command timeout", elapsed)
	}
	c.Release()
}

// TestReplaceDraftBoundedWhenListStalls covers the sibling path the review
// found: the draft save discovers \Drafts through LIST, so an unbounded listing
// here would hang the save (and the send that clears the draft) on a server that
// accepts LIST and stalls — the same failure the folder pane's listing had.
func TestReplaceDraftBoundedWhenListStalls(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})
	c := acquire(t, p)
	srv.setStallList(true)

	start := time.Now()
	if _, err := c.ReplaceDraft(t.Context(), []byte("From: a@b\r\n\r\nhi"), "marker"); err == nil {
		t.Fatal("ReplaceDraft against a stalled LIST error = nil, want a timeout error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("ReplaceDraft took %v; want it bounded by the command timeout", elapsed)
	}
	c.Release()
}

// TestConnCapabilityProbesBoundedWhenCapabilityStalls covers the gap the v1.0
// re-check found: four CAPABILITY probes ran outside the bound, so a server that
// answered LOGIN and then stalled on CAPABILITY held its pooled connection (and
// the render or sync that borrowed it) for as long as it liked. Each probe is
// exercised through its real entry point and must return an error bounded by the
// command timeout instead of blocking.
//
// Each subtest also counts the CAPABILITY commands the server read, so the probe
// under test really is the one that stalls. SearchMessages probes twice —
// supportsSort for SORT, then searchUIDs for ESEARCH — so its subtest answers
// the first probe and stalls the second; a SearchMessages that returned before
// the ESEARCH probe (the shape of the finding: the SORT probe stalling first)
// would leave the count at one.
func TestConnCapabilityProbesBoundedWhenCapabilityStalls(t *testing.T) {
	probes := []struct {
		name string
		call func(ctx context.Context, c *imap.Conn) error
		// stallAt is the 1-based index of the first CAPABILITY probe the server
		// must leave unanswered; wantProbes is how many it must have read by the
		// time the call returns.
		stallAt    int
		wantProbes int
	}{
		{"select (CONDSTORE)", func(ctx context.Context, c *imap.Conn) error {
			_, err := c.Select(ctx, "INBOX")
			return err
		}, 1, 1},
		{"list uids (SORT)", func(ctx context.Context, c *imap.Conn) error {
			_, err := c.ListUIDs(ctx)
			return err
		}, 1, 1},
		{"delete (UIDPLUS)", func(ctx context.Context, c *imap.Conn) error {
			_, err := c.SupportsUIDPlus(ctx)
			return err
		}, 1, 1},
		{"search (ESEARCH)", func(ctx context.Context, c *imap.Conn) error {
			_, err := c.SearchMessages(t.Context(), imap.SearchCriteria{Subject: "report"})
			return err
		}, 2, 2},
	}
	for _, probe := range probes {
		t.Run(probe.name, func(t *testing.T) {
			srv := newFakeServer(t)
			p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 150 * time.Millisecond})
			c := acquire(t, p)
			defer c.Release()
			srv.setStallCapabilityAt(probe.stallAt)

			start := time.Now()
			if err := probe.call(t.Context(), c); err == nil {
				t.Fatal("probe against a server that stalls CAPABILITY error = nil, want an error")
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("probe took %v; want it bounded by the command timeout", elapsed)
			}
			waitFor(t, time.Second, func() bool { return srv.capabilityProbeCount() >= probe.wantProbes },
				fmt.Sprintf("server read fewer than %d CAPABILITY probes; the probe under test never reached it", probe.wantProbes))
			if got := srv.capabilityProbeCount(); got != probe.wantProbes {
				t.Errorf("server read %d CAPABILITY probes, want %d", got, probe.wantProbes)
			}
		})
	}
}

// TestConnListFoldersSucceedsWhenTheServerAnswers guards the happy path: adding
// the bound must not turn a working listing into a timeout.
func TestConnListFoldersSucceedsWhenTheServerAnswers(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 2 * time.Second})
	c := acquire(t, p)
	defer c.Release()

	if _, err := c.ListFolders(t.Context()); err != nil {
		t.Fatalf("ListFolders against a healthy fake: %v", err)
	}
}

// TestConnSelectHonoursContext proves the ctx parameter on Select is real, not
// decorative: a caller whose context is already done returns immediately rather
// than waiting out the (much longer) command timeout.
func TestConnSelectHonoursContext(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 5 * time.Second})
	c := acquire(t, p)
	srv.setStallSelect(true)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	start := time.Now()
	if _, err := c.Select(ctx, "INBOX"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Select with a cancelled context error = %v, want context.Canceled", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Select took %v; want it to return as soon as ctx is done", elapsed)
	}
	c.Release()
}

// TestPoolFallsBackToFreshDialOnReviveFailure proves that when reviving a
// pooled connection fails (here the re-SELECT after reconnect is rejected), the
// pool discards the stale connection and falls back to a fresh dial rather than
// failing the whole Acquire.
func TestPoolFallsBackToFreshDialOnReviveFailure(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: time.Second})

	first := acquire(t, p)
	if _, err := first.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	first.Release()

	srv.setSelectFails(true)
	srv.dropAll()

	revived, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire after revive failure error = %v, want a fresh-dial fallback", err)
	}
	defer revived.Release()

	if got := revived.Client().SelectedMailbox(); got != "" {
		t.Errorf("fallback connection selected mailbox = %q, want none (fresh dial)", got)
	}
	if revived.UIDValidityChanged() {
		t.Error("UIDValidityChanged = true for a fresh connection with no prior mailbox")
	}
	if dials, logins, _ := srv.stats(); dials != 3 || logins != 3 {
		t.Errorf("stats = dials %d logins %d, want 3/3 (initial, failed revive, fresh fallback)", dials, logins)
	}
}

// TestPoolReconnectsDroppedConnection proves a connection the server dropped is
// re-dialled, re-authenticated and re-SELECTed rather than returned as valid.
func TestPoolReconnectsDroppedConnection(t *testing.T) {
	srv := newFakeServer(t)
	srv.setUIDValidity(1000)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1})

	first := acquire(t, p)
	if _, err := first.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	staleClient := first.Client()
	first.Release()

	srv.dropAll()

	revived := acquire(t, p)
	defer revived.Release()
	if revived.Client() == staleClient {
		t.Error("Acquire handed back the dropped connection")
	}
	// The re-SELECT happens on the reconnected client inside revive, and the
	// client reports its mailbox once the SELECT response has been processed.
	// Sampling that once made this test flaky on a loaded CI runner (v2.0 run,
	// 20:01:27: "selected mailbox = \"\", want INBOX", with the dial/login/SELECT
	// counts below still 2/2/2); wait for the state rather than the instant, and
	// report what was observed if it never arrives.
	if got := waitForSelectedMailbox(revived.Client(), "INBOX", 2*time.Second); got != "INBOX" {
		dials, logins, selects := srv.stats()
		t.Errorf("reconnected connection selected mailbox = %q, want INBOX (re-SELECT); "+
			"the server saw dials %d logins %d selects %d, and the connection is not the stale one",
			got, dials, logins, selects)
	}
	if got := revived.UIDValidity(); got != 1000 {
		t.Errorf("UIDValidity = %d, want 1000", got)
	}
	if revived.UIDValidityChanged() {
		t.Error("UIDValidityChanged = true for an unchanged UIDVALIDITY")
	}
	if dials, logins, selects := srv.stats(); dials != 2 || logins != 2 || selects != 2 {
		t.Errorf("after reconnect stats = dials %d logins %d selects %d, want 2/2/2", dials, logins, selects)
	}
}

// TestPoolSignalsUIDValidityChange proves that a reconnect which finds a
// different UIDVALIDITY reports it so the caller can wipe its cache.
func TestPoolSignalsUIDValidityChange(t *testing.T) {
	srv := newFakeServer(t)
	srv.setUIDValidity(1000)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1})

	first := acquire(t, p)
	if _, err := first.Select(t.Context(), "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	first.Release()

	srv.setUIDValidity(2000)
	srv.dropAll()

	revived := acquire(t, p)
	defer revived.Release()
	if !revived.UIDValidityChanged() {
		t.Error("UIDValidityChanged = false, want true after the server rotated UIDVALIDITY")
	}
	if got := revived.UIDValidity(); got != 2000 {
		t.Errorf("UIDValidity = %d, want 2000", got)
	}
}

// TestPoolIdleTimeoutClosesConnection proves a connection left idle beyond the
// timeout is discarded instead of reused.
func TestPoolIdleTimeoutClosesConnection(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, IdleTimeout: 40 * time.Millisecond})

	first := acquire(t, p)
	firstClient := first.Client()
	first.Release()

	time.Sleep(120 * time.Millisecond)

	second := acquire(t, p)
	second.Release()
	if second.Client() == firstClient {
		t.Error("Acquire reused a connection past the idle timeout")
	}
	if dials, _, _ := srv.stats(); dials != 2 {
		t.Errorf("dials = %d, want 2 after the idle connection expired", dials)
	}
}

// TestPoolClosed covers Acquire and Release after Close.
func TestPoolClosed(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1})

	held := acquire(t, p)
	if err := p.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := p.Close(); err != nil {
		t.Fatalf("second Close should be a no-op, got %v", err)
	}
	if _, err := p.Acquire(t.Context()); !errors.Is(err, imap.ErrPoolClosed) {
		t.Fatalf("Acquire after Close error = %v, want ErrPoolClosed", err)
	}
	held.Release() // must not panic or leak the connection
}

// TestNewPoolRejectsOversizedCap proves the pool refuses a cap above the
// hard ceiling rather than silently exceeding the server limit.
func TestNewPoolRejectsOversizedCap(t *testing.T) {
	srv := newFakeServer(t)
	if _, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{MaxConns: 4}); err == nil {
		t.Error("NewPool(MaxConns: 4) error = nil, want an out-of-range error")
	}
	if _, err := imap.NewPool(srv.config(), "alice", "s3cret", imap.PoolOptions{}); err != nil {
		t.Errorf("NewPool(zero options) error = %v, want nil using the default cap", err)
	}
}

// newTestPool builds a pool against the fake server and closes it at cleanup.
func newTestPool(t *testing.T, srv *fakeServer, opts imap.PoolOptions) *imap.Pool {
	t.Helper()
	p, err := imap.NewPool(srv.config(), "alice", "s3cret", opts)
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Logf("pool close: %v", err)
		}
	})
	return p
}

// waitForSelectedMailbox returns the mailbox the client reports, waiting up to
// d for it to become want: the state is set when the SELECT response is
// processed, and a loaded runner can be observed between the two.
func waitForSelectedMailbox(c *imap.Client, want string, d time.Duration) string {
	deadline := time.Now().Add(d)
	got := c.SelectedMailbox()
	for got != want && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		got = c.SelectedMailbox()
	}
	return got
}

// acquire checks out a connection, failing the test on error.
func acquire(t *testing.T, p *imap.Pool) *imap.Conn {
	t.Helper()
	c, err := p.Acquire(t.Context())
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return c
}

// fakeServer is a minimal implicit-TLS IMAP server for the pool tests. It
// answers LOGIN, SELECT (with a settable UIDVALIDITY), NOOP and LOGOUT, and
// counts dials, logins and selects so tests can assert reuse.
type fakeServer struct {
	host string
	port int

	mu          sync.Mutex
	uidValidity uint32
	dials       int
	logins      int
	selects     int
	idles       int
	stallLogin  bool
	stallSelect bool
	failSelect  bool
	// advertiseQuota makes CAPABILITY include QUOTA, so a test can drive the
	// GETQUOTAROOT path; stallList and stallQuota make the server accept a
	// command and never answer it, which is how a stall (unlike a refusal) leaves
	// the client with no error to time out on. stallCapabilityAt does the same for
	// the CAPABILITY probes, the commands a server that answers LOGIN can still
	// stall to hold a pooled connection.
	advertiseQuota    bool
	stallList         bool
	stallQuota        bool
	stallCapabilityAt int
	capabilityProbes  int
	conns             map[net.Conn]struct{}
	idleConns         map[net.Conn]struct{}
	// loginsByPassword counts the LOGINs each password was presented with, so a
	// test can prove which credential a connection authenticated with; the
	// registry's credential-change tests need that to show a served request ran
	// on the supplied credential and not the pool's old one.
	loginsByPassword map[string]int
	lastLogin        string
}

func newFakeServer(t *testing.T) *fakeServer {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	tlsLn := tls.NewListener(ln, selfSignedTLSConfig(t))
	f := &fakeServer{
		uidValidity:      1,
		conns:            map[net.Conn]struct{}{},
		idleConns:        map[net.Conn]struct{}{},
		loginsByPassword: map[string]int{},
	}
	go func() {
		for {
			conn, err := tlsLn.Accept()
			if err != nil {
				return // listener closed at cleanup
			}
			f.mu.Lock()
			f.dials++
			f.conns[conn] = struct{}{}
			f.mu.Unlock()
			go f.serve(conn)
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
	f.host, f.port = host, port
	return f
}

// config returns the Conn configuration pointing at the fake server.
func (f *fakeServer) config() imap.Config {
	return imap.Config{
		Host:      f.host,
		Port:      f.port,
		TLSConfig: &tls.Config{InsecureSkipVerify: true},
	}
}

func (f *fakeServer) setUIDValidity(v uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.uidValidity = v
}

// setStallLogin makes the server accept LOGIN but never answer it, so the client
// blocks until its bounded wait expires.
func (f *fakeServer) setStallLogin(stall bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stallLogin = stall
}

// setStallSelect makes the server accept SELECT but never answer it.
func (f *fakeServer) setStallSelect(stall bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stallSelect = stall
}

// setStallList makes the server accept LIST but never answer it.
func (f *fakeServer) setStallList(stall bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stallList = stall
}

// setQuota makes CAPABILITY advertise QUOTA, so GETQUOTAROOT is actually issued.
func (f *fakeServer) setQuota(advertise bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.advertiseQuota = advertise
}

// setStallQuota makes the server accept GETQUOTAROOT but never answer it.
func (f *fakeServer) setStallQuota(stall bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stallQuota = stall
}

// setStallCapabilityAt makes the server leave the nth and every later CAPABILITY
// probe unanswered (1 stalls the first; 0 never stalls), so a server that
// answered LOGIN leaves the client with nothing but its bound. The search path
// probes CAPABILITY twice, SORT then ESEARCH, so n = 2 stalls the ESEARCH probe.
func (f *fakeServer) setStallCapabilityAt(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stallCapabilityAt = n
}

// capabilityProbeCount reports how many CAPABILITY commands the server has read,
// answered or stalled, so a test can prove its probe reached the server.
func (f *fakeServer) capabilityProbeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.capabilityProbes
}

// setSelectFails makes the server reject SELECT with NO.
func (f *fakeServer) setSelectFails(fail bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failSelect = fail
}

// dropAll closes every live connection, simulating the server dropping them.
func (f *fakeServer) dropAll() {
	f.mu.Lock()
	conns := make([]net.Conn, 0, len(f.conns))
	for conn := range f.conns {
		conns = append(conns, conn)
	}
	f.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// loginsFor reports how many LOGINs the server accepted with the password, so a
// test can prove which credential a pool authenticated with.
func (f *fakeServer) loginsFor(password string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loginsByPassword[password]
}

// lastLoginPassword reports the password of the most recent LOGIN.
func (f *fakeServer) lastLoginPassword() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastLogin
}

// liveConnections reports how many connections the server currently holds open,
// so a test can prove a closed pool's connections were closed, not leaked.
func (f *fakeServer) liveConnections() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.conns)
}

// stats returns the counters tests assert against: connections accepted,
// logins, selects and IDLEs.
func (f *fakeServer) stats() (dials, logins, selects int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dials, f.logins, f.selects
}

// idleCount reports how many IDLE commands the server has answered. A watcher
// that re-issues IDLE drives this up.
func (f *fakeServer) idleCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.idles
}

// idleConnections reports how many connections are currently idling, so a test
// can wait until the watcher has issued IDLE before pushing a change.
func (f *fakeServer) idleConnections() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.idleConns)
}

// pushIdle writes an untagged response (EXISTS/EXPUNGE/FETCH) to every
// currently-idling connection, simulating a server pushing a mailbox change.
func (f *fakeServer) pushIdle(line string) {
	f.mu.Lock()
	conns := make([]net.Conn, 0, len(f.idleConns))
	for conn := range f.idleConns {
		conns = append(conns, conn)
	}
	f.mu.Unlock()
	for _, conn := range conns {
		_, _ = fmt.Fprint(conn, line)
	}
}

// endIdle deregisters a connection that has left IDLE.
func (f *fakeServer) endIdle(conn net.Conn) {
	f.mu.Lock()
	delete(f.idleConns, conn)
	f.mu.Unlock()
}

func (f *fakeServer) serve(conn net.Conn) {
	defer func() {
		f.mu.Lock()
		delete(f.conns, conn)
		f.mu.Unlock()
		_ = conn.Close()
	}()

	if _, err := conn.Write([]byte("* OK [CAPABILITY IMAP4rev1] fake ready\r\n")); err != nil {
		return
	}
	br := bufio.NewReader(conn)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		tag, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		command, args, _ := strings.Cut(rest, " ")

		switch strings.ToUpper(command) {
		case "CAPABILITY":
			f.mu.Lock()
			advertiseQuota := f.advertiseQuota
			f.capabilityProbes++
			stall := f.stallCapabilityAt > 0 && f.capabilityProbes >= f.stallCapabilityAt
			f.mu.Unlock()
			if stall {
				break
			}
			caps := "IMAP4rev1"
			if advertiseQuota {
				caps += " QUOTA"
			}
			fmt.Fprintf(conn, "* CAPABILITY %s\r\n%s OK CAPABILITY completed\r\n", caps, tag)
		case "LIST":
			f.mu.Lock()
			stall := f.stallList
			f.mu.Unlock()
			if stall {
				break
			}
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		case "GETQUOTAROOT":
			f.mu.Lock()
			stall := f.stallQuota
			f.mu.Unlock()
			if stall {
				break
			}
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		case "LOGIN":
			_, password := parseLoginArgs(args)
			f.mu.Lock()
			f.logins++
			f.loginsByPassword[password]++
			f.lastLogin = password
			stall := f.stallLogin
			f.mu.Unlock()
			if stall {
				// Never answer; the next ReadString blocks, stalling the client.
				break
			}
			// The capability data in the tagged OK is what keeps the go-imap client
			// from re-probing CAPABILITY by itself after LOGIN, so the CAPABILITY
			// commands the server sees are exactly the ones the code under test
			// issues.
			fmt.Fprintf(conn, "%s OK [CAPABILITY IMAP4rev1] LOGIN completed\r\n", tag)
		case "SELECT":
			f.mu.Lock()
			f.selects++
			stall := f.stallSelect
			fail := f.failSelect
			v := f.uidValidity
			f.mu.Unlock()
			if stall {
				break
			}
			if fail {
				fmt.Fprintf(conn, "%s NO SELECT failed\r\n", tag)
				break
			}
			fmt.Fprintf(conn, "* 0 EXISTS\r\n* OK [UIDVALIDITY %d] UIDs valid\r\n* OK [UIDNEXT 1] Predicted next UID\r\n%s OK [READ-WRITE] SELECT completed\r\n", v, tag)
		case "NOOP":
			fmt.Fprintf(conn, "%s OK NOOP completed\r\n", tag)
		case "IDLE":
			f.mu.Lock()
			f.idles++
			f.idleConns[conn] = struct{}{}
			f.mu.Unlock()
			fmt.Fprintf(conn, "+ idling\r\n")
			for {
				line, err := br.ReadString('\n')
				if err != nil {
					f.endIdle(conn)
					return
				}
				if strings.EqualFold(strings.TrimSpace(line), "DONE") {
					fmt.Fprintf(conn, "%s OK IDLE terminated\r\n", tag)
					break
				}
			}
			f.endIdle(conn)
		case "LOGOUT":
			fmt.Fprintf(conn, "* BYE Logging out\r\n%s OK LOGOUT completed\r\n", tag)
			return
		default:
			fmt.Fprintf(conn, "%s OK completed\r\n", tag)
		}
	}
}

// TestPoolDiscardsConnectionAfterCancelledCommand proves both halves of the
// cancellation contract. A user who closes the tab cancels the request context,
// and the command in flight must (a) return its cancellation to the caller
// promptly instead of waiting out the command timeout, and (b) cost the
// connection, not poison the pool: IMAP replies cannot be cancelled, so the
// abandoned reply is still in the socket's reader and the next command on that
// connection would read it as its own answer. The next Acquire must therefore
// dial a fresh connection, and the server must see that second dial.
func TestPoolDiscardsConnectionAfterCancelledCommand(t *testing.T) {
	srv := newFakeServer(t)
	p := newTestPool(t, srv, imap.PoolOptions{MaxConns: 1, CommandTimeout: 5 * time.Second})
	c := acquire(t, p)
	firstClient := c.Client()
	srv.setStallSelect(true)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, err := c.Select(ctx, "INBOX")
		done <- err
	}()
	// Cancel only once the SELECT is on the wire, so the cancellation reaches a
	// command that is genuinely in flight rather than one that never started.
	for {
		if _, _, selects := srv.stats(); selects > 0 {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("Select returned before it stalled: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}

	start := time.Now()
	cancel()
	err := <-done
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("cancelled Select took %v, want a prompt return bounded by the context", elapsed)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Select after cancellation = %v, want context.Canceled", err)
	}
	c.Release()

	srv.setStallSelect(false)
	second := acquire(t, p)
	defer second.Release()
	if second.Client() == firstClient {
		t.Error("Acquire after a cancelled command returned the same connection; a connection whose reply was abandoned must be discarded")
	}
	if _, err := second.Select(t.Context(), "INBOX"); err != nil {
		t.Errorf("next command on the replacement connection: %v", err)
	}
	if dials, _, _ := srv.stats(); dials != 2 {
		t.Errorf("server dials = %d, want 2 (the abandoned connection discarded, a fresh one dialled)", dials)
	}
}
