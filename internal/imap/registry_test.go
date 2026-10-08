package imap_test

import (
	"errors"
	"runtime"
	"sync"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// TestRegistryLazilyCreatesAndReusesPool proves a pool is dialled only on first
// use and that later Acquires for the same user reuse that pool's session,
// while a different user gets its own.
func TestRegistryLazilyCreatesAndReusesPool(t *testing.T) {
	srv := newFakeServer(t)
	r := newTestRegistry(t, srv, imap.RegistryOptions{})

	first := acquireLease(t, r, "alice")
	firstClient := first.Client()
	first.Release()

	second := acquireLease(t, r, "alice")
	secondClient := second.Client()
	second.Release()

	if firstClient != secondClient {
		t.Error("second Acquire for the same user opened a new connection; want the pool's session reused")
	}
	if dials, logins, _ := srv.stats(); dials != 1 || logins != 1 {
		t.Errorf("after two Acquires for one user stats = dials %d logins %d, want 1 and 1", dials, logins)
	}

	other := acquireLease(t, r, "bob")
	other.Release()
	if dials, _, _ := srv.stats(); dials != 2 {
		t.Errorf("dials = %d after a second user, want 2 (one pool per user)", dials)
	}
}

// TestRegistryConcurrentAcquireCreatesOnePool proves concurrent first requests
// for the same user converge on a single pool instead of racing to create one
// each. With a one-connection pool a double-create would show up as a second
// dial and a second distinct client.
func TestRegistryConcurrentAcquireCreatesOnePool(t *testing.T) {
	srv := newFakeServer(t)
	r := newTestRegistry(t, srv, imap.RegistryOptions{Pool: imap.PoolOptions{MaxConns: 1}})

	const callers = 16
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		clients = map[*imap.Client]bool{}
		errs    = make(chan error, callers)
	)
	for range callers {
		wg.Go(func() {
			lease, err := r.Acquire(t.Context(), "alice", "s3cret")
			if err != nil {
				errs <- err
				return
			}
			mu.Lock()
			clients[lease.Client()] = true
			mu.Unlock()
			lease.Release()
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent Acquire: %v", err)
	}

	if got := len(clients); got != 1 {
		t.Errorf("distinct connections = %d, want 1 (a single shared pool)", got)
	}
	if dials, _, _ := srv.stats(); dials != 1 {
		t.Errorf("dials = %d, want 1 (no double-create under concurrency)", dials)
	}
}

// TestRegistryCloseUserClosesAndRemovesPool proves CloseUser drops the user's
// pool so the next request builds a fresh one, and is safe to call twice.
func TestRegistryCloseUserClosesAndRemovesPool(t *testing.T) {
	srv := newFakeServer(t)
	r := newTestRegistry(t, srv, imap.RegistryOptions{})

	lease := acquireLease(t, r, "alice")
	lease.Release()

	if err := r.CloseUser("alice"); err != nil {
		t.Fatalf("CloseUser: %v", err)
	}
	if err := r.CloseUser("alice"); err != nil {
		t.Fatalf("second CloseUser should be a no-op, got %v", err)
	}

	again := acquireLease(t, r, "alice")
	again.Release()
	if dials, _, _ := srv.stats(); dials != 2 {
		t.Errorf("dials = %d after CloseUser, want 2 (the old pool was removed)", dials)
	}
}

// TestRegistryIdleEvictionSkipsCheckedOutPool proves the janitor never closes a
// pool a request is using: after sitting idle past the timeout while checked
// out, the same session is still handed back.
func TestRegistryIdleEvictionSkipsCheckedOutPool(t *testing.T) {
	srv := newFakeServer(t)
	r := newTestRegistry(t, srv, imap.RegistryOptions{
		Pool:          imap.PoolOptions{MaxConns: 1},
		IdleTimeout:   40 * time.Millisecond,
		SweepInterval: 10 * time.Millisecond,
	})

	held := acquireLease(t, r, "alice")
	heldClient := held.Client()

	// Outlive the idle timeout while the connection is checked out.
	time.Sleep(250 * time.Millisecond)

	held.Release()

	reused := acquireLease(t, r, "alice")
	defer reused.Release()
	if reused.Client() != heldClient {
		t.Error("the pool was evicted while its connection was checked out")
	}
	if dials, _, _ := srv.stats(); dials != 1 {
		t.Errorf("dials = %d, want 1 (no eviction of a checked-out pool)", dials)
	}
}

// TestRegistryEvictsIdlePool proves a pool left unused past the timeout is
// closed and forgotten, so the next request dials fresh.
func TestRegistryEvictsIdlePool(t *testing.T) {
	srv := newFakeServer(t)
	r := newTestRegistry(t, srv, imap.RegistryOptions{
		Pool:          imap.PoolOptions{MaxConns: 1},
		IdleTimeout:   40 * time.Millisecond,
		SweepInterval: 10 * time.Millisecond,
	})

	idle := acquireLease(t, r, "alice")
	idle.Release()

	// Let several sweeps pass beyond the idle timeout without touching the pool.
	time.Sleep(300 * time.Millisecond)

	fresh := acquireLease(t, r, "alice")
	fresh.Release()
	if dials, _, _ := srv.stats(); dials != 2 {
		t.Errorf("dials = %d after idle eviction, want 2 (the idle pool was closed)", dials)
	}
}

// TestRegistryCloseStopsJanitor proves Close is idempotent, rejects later
// Acquires, and leaves no janitor goroutine behind.
func TestRegistryCloseStopsJanitor(t *testing.T) {
	srv := newFakeServer(t)
	baseline := runtime.NumGoroutine()

	r, err := imap.NewRegistry(srv.config(), imap.RegistryOptions{
		IdleTimeout:   time.Hour,
		SweepInterval: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("second Close should be a no-op, got %v", err)
	}
	if _, err := r.Acquire(t.Context(), "alice", "s3cret"); !errors.Is(err, imap.ErrRegistryClosed) {
		t.Fatalf("Acquire after Close error = %v, want ErrRegistryClosed", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for runtime.NumGoroutine() > baseline && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := runtime.NumGoroutine(); got > baseline {
		t.Errorf("goroutines = %d, want <= %d: the janitor leaked past Close", got, baseline)
	}
}

// newTestRegistry builds a registry against the fake server and closes it at
// cleanup.
func newTestRegistry(t *testing.T, srv *fakeServer, opts imap.RegistryOptions) *imap.Registry {
	t.Helper()
	r, err := imap.NewRegistry(srv.config(), opts)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Logf("registry close: %v", err)
		}
	})
	return r
}

// acquireLease checks out a connection for the user, failing the test on error.
func acquireLease(t *testing.T, r *imap.Registry, user string) *imap.Lease {
	t.Helper()
	lease, err := r.Acquire(t.Context(), user, "s3cret")
	if err != nil {
		t.Fatalf("Acquire(%s): %v", user, err)
	}
	return lease
}
