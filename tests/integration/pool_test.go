// This file exercises the bounded per-user IMAP connection pool in
// internal/imap against the provided mail server: that connections are reused
// across checkouts, that concurrency never exceeds the configured cap, and that
// a dropped connection is re-dialled, re-SELECTed and handed back with its
// UIDVALIDITY intact. It skips when the shared dev environment is unavailable,
// so a plain `go test ./...` stays green without the dev services.
//
// It is deliberately self-contained: it does not call the loaders in
// dev_env_test.go/imap_wrapper_test.go/fixtures_test.go, so those tickets stay
// independent. It uses the test3 account, which the other integration tests do
// not mutate, and only SELECTs (never APPENDs), so it cannot disturb them.
package integration

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// poolEnvPath is the shared, uncommitted dev/test environment file. Only the
// path is referenced here; credential values never enter the repository.
const poolEnvPath = "/home/claude/webmail-dev/dev.env"

// poolAccount is the test account the pool tests use. It is a dedicated lane so
// the fixture tests (test1/test2) and the wrapper test never contend with it.
const poolAccount = "3"

// TestPoolReusesConnectionAgainstServer proves the pool hands the same
// authenticated session back out rather than logging in per checkout.
func TestPoolReusesConnectionAgainstServer(t *testing.T) {
	p := newServerPool(t)

	first := acquireServerConn(t, p)
	data, err := first.Select(t.Context(), "INBOX")
	if err != nil {
		t.Fatalf("SELECT INBOX: %v", err)
	}
	firstClient := first.Client()
	first.Release()

	second := acquireServerConn(t, p)
	defer second.Release()
	if second.Client() != firstClient {
		t.Error("second Acquire dialled a new connection; want the pooled session reused")
	}
	if got := second.UIDValidity(); got != data.UIDValidity {
		t.Errorf("UIDValidity = %d, want the pooled value %d", got, data.UIDValidity)
	}
	if got := second.Client().SelectedMailbox(); got != "INBOX" {
		t.Errorf("reused connection selected mailbox = %q, want INBOX", got)
	}
}

// TestPoolConcurrencyStaysWithinCap proves the pool never opens more than its
// configured cap while many requests contend for connections.
func TestPoolConcurrencyStaysWithinCap(t *testing.T) {
	const maxConns = 2
	p := newServerPool(t, func(o *imap.PoolOptions) { o.MaxConns = maxConns })

	var (
		wg          sync.WaitGroup
		inFlight    atomic.Int32
		maxObserved atomic.Int32
		mu          sync.Mutex
		clients     = map[*imap.Client]bool{}
		errs        = make(chan error, 10)
	)
	for range 10 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()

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
			time.Sleep(50 * time.Millisecond)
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
		t.Errorf("pool used %d distinct connections, want <= %d", got, maxConns)
	}
}

// TestPoolReconnectsDroppedConnectionAgainstServer proves a dropped connection
// is reconnected, re-SELECTed and re-checks UIDVALIDITY before it is handed
// back, rather than being returned to the caller as a valid client.
func TestPoolReconnectsDroppedConnectionAgainstServer(t *testing.T) {
	p := newServerPool(t)

	first := acquireServerConn(t, p)
	data, err := first.Select(t.Context(), "INBOX")
	if err != nil {
		t.Fatalf("SELECT INBOX: %v", err)
	}
	staleClient := first.Client()
	// Drop the connection while it is checked out, the same failure mode as the
	// server closing it mid-request. The pool must not hand it out again.
	if err := staleClient.Close(); err != nil {
		t.Fatalf("Close stale connection: %v", err)
	}
	first.Release()

	revived := acquireServerConn(t, p)
	defer revived.Release()
	if revived.Client() == staleClient {
		t.Error("Acquire handed back a dropped connection")
	}
	if got := revived.Client().SelectedMailbox(); got != "INBOX" {
		t.Errorf("reconnected connection selected mailbox = %q, want INBOX (re-SELECT)", got)
	}
	if got := revived.UIDValidity(); got != data.UIDValidity {
		t.Errorf("UIDValidity after reconnect = %d, want %d", got, data.UIDValidity)
	}
	if revived.UIDValidityChanged() {
		t.Error("UIDValidityChanged = true, want false for an unchanged UIDVALIDITY")
	}
}

// loadPoolEnv loads the shared dev environment, setting only variables the
// caller has not already supplied. It skips the test when the file is absent.
func loadPoolEnv(t *testing.T) {
	t.Helper()
	if os.Getenv("WEBMAIL_TEST1_USER") != "" {
		return
	}
	data, err := os.ReadFile(poolEnvPath)
	if err != nil {
		t.Skipf("dev environment unavailable: %v (see docs/dev-environment.md)", err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		assignment, ok := strings.CutPrefix(strings.TrimSpace(line), "export ")
		if !ok {
			continue
		}
		name, value, ok := strings.Cut(assignment, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		if _, exists := os.LookupEnv(name); !exists {
			t.Setenv(name, value)
		}
	}
}

// newServerPool builds a pool against the provided server for the poolAccount
// lane, applying any option overrides, and closes it at test cleanup.
func newServerPool(t *testing.T, overrides ...func(*imap.PoolOptions)) *imap.Pool {
	t.Helper()
	loadPoolEnv(t)

	host := os.Getenv("WEBMAIL_IMAP_HOST")
	if host == "" {
		t.Skip("WEBMAIL_IMAP_HOST not set")
	}
	port, err := strconv.Atoi(os.Getenv("WEBMAIL_IMAP_PORT"))
	if err != nil {
		t.Fatalf("WEBMAIL_IMAP_PORT: %v", err)
	}
	user := os.Getenv("WEBMAIL_TEST" + poolAccount + "_USER")
	pass := os.Getenv("WEBMAIL_TEST" + poolAccount + "_PASS")
	if user == "" || pass == "" {
		t.Fatalf("dev environment is missing credentials for test%s", poolAccount)
	}

	opts := imap.PoolOptions{MaxConns: 2, ProbeTimeout: 5 * time.Second}
	for _, apply := range overrides {
		apply(&opts)
	}

	p, err := imap.NewPool(imap.Config{Host: host, Port: port}, user, pass, opts)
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

// acquireServerConn checks out a connection from a server-backed pool.
func acquireServerConn(t *testing.T, p *imap.Pool) *imap.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c, err := p.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	return c
}
