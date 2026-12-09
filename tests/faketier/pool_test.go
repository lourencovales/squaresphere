// This file exercises the bounded per-user connection pool and registry
// (internal/imap/pool.go, registry.go) against the in-process fake server:
// connections are reused across checkouts, and concurrent checkouts never open
// more connections than the cap.
package faketier

import (
	"sync"
	"testing"

	webimap "git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestPoolReusesConnection proves a released connection is handed back out
// instead of being re-dialled.
func TestPoolReusesConnection(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	pool, err := webimap.NewPool(fake.config(), fakeUser, fakePass, webimap.PoolOptions{MaxConns: 2})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	first, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	if _, err := first.Select(ctx, "INBOX"); err != nil {
		t.Fatalf("Select: %v", err)
	}
	firstClient := first.Client()
	first.Release()

	second, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	secondClient := second.Client()
	second.Release()

	if firstClient != secondClient {
		t.Error("second Acquire returned a different connection; want the pooled one reused")
	}
}

// TestPoolCapsConcurrentConnections proves the pool never opens more distinct
// connections than the configured cap, even under contention.
func TestPoolCapsConcurrentConnections(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	const maxConns = 2
	pool, err := webimap.NewPool(fake.config(), fakeUser, fakePass, webimap.PoolOptions{MaxConns: maxConns})
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	var (
		mu      sync.Mutex
		clients = map[*webimap.Client]bool{}
		wg      sync.WaitGroup
	)
	for range 8 {
		wg.Go(func() {
			c, err := pool.Acquire(ctx)
			if err != nil {
				t.Errorf("Acquire: %v", err)
				return
			}
			if _, err := c.Select(ctx, "INBOX"); err != nil {
				t.Errorf("Select: %v", err)
			}
			mu.Lock()
			clients[c.Client()] = true
			mu.Unlock()
			c.Release()
		})
	}
	wg.Wait()

	if len(clients) > maxConns {
		t.Errorf("pool opened %d distinct connections, want <= %d", len(clients), maxConns)
	}
}

// TestRegistryReusesPoolAcrossAcquires proves the registry hands out connections
// from one per-user pool rather than building a pool per request.
func TestRegistryReusesPoolAcrossAcquires(t *testing.T) {
	fake := startFakeIMAP(t)
	ctx := t.Context()

	registry, err := webimap.NewRegistry(fake.config(), webimap.RegistryOptions{
		Pool: webimap.PoolOptions{MaxConns: 1},
	})
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	t.Cleanup(func() { _ = registry.Close() })

	first, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	firstClient := first.Client()
	first.Release()

	second, err := registry.Acquire(ctx, fakeUser, fakePass)
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	secondClient := second.Client()
	second.Release()

	if firstClient != secondClient {
		t.Error("registry Acquire returned a different connection; want the pooled one reused")
	}
}
