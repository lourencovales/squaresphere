package imap

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultRegistryIdleTimeout is how long a user's Pool may sit unused before
	// the janitor closes it. It is deliberately longer than
	// DefaultPoolIdleTimeout so a pool survives the gaps between a browsing
	// session's requests and is reused, while still being released eventually.
	DefaultRegistryIdleTimeout = 30 * time.Minute

	// DefaultRegistrySweepInterval is how often the janitor checks for idle
	// pools.
	DefaultRegistrySweepInterval = time.Minute
)

// ErrRegistryClosed reports that Acquire was called on a closed Registry.
var ErrRegistryClosed = errors.New("imap: registry is closed")

// RegistryOptions tune a Registry. The zero value is usable.
type RegistryOptions struct {
	// Pool is applied to every Pool the registry creates.
	Pool PoolOptions
	// IdleTimeout is how long a user's Pool may go unused before the janitor
	// closes it. Zero selects DefaultRegistryIdleTimeout; a negative value
	// disables idle eviction.
	IdleTimeout time.Duration
	// SweepInterval is how often the janitor looks for idle pools. Zero selects
	// DefaultRegistrySweepInterval.
	SweepInterval time.Duration
}

// Registry owns at most one Pool per user, so an authenticated IMAP session is
// reused across requests instead of being rebuilt per request. Pools are
// created lazily on first use and are safe under concurrent access. A janitor
// goroutine evicts pools that have gone unused; Close stops it.
type Registry struct {
	cfg           Config
	poolOpts      PoolOptions
	idleTimeout   time.Duration
	sweepInterval time.Duration

	mu     sync.Mutex
	pools  map[string]*entry
	closed bool

	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// entry is one user's pool plus the bookkeeping the janitor needs: how many
// connections are currently checked out, and when the pool was last used.
type entry struct {
	pool     *Pool
	inUse    int
	lastUsed time.Time
}

// NewRegistry returns a Registry that dials hosts described by cfg and creates
// each user's pool with opts.Pool. It starts the idle-eviction janitor; Close
// stops it.
func NewRegistry(cfg Config, opts RegistryOptions) (*Registry, error) {
	if opts.Pool.MaxConns < 0 || opts.Pool.MaxConns > maxPoolMaxConns {
		return nil, fmt.Errorf("imap: registry pool max connections %d out of range 1..%d", opts.Pool.MaxConns, maxPoolMaxConns)
	}
	idle := opts.IdleTimeout
	if idle == 0 {
		idle = DefaultRegistryIdleTimeout
	}
	sweep := opts.SweepInterval
	if sweep <= 0 {
		sweep = DefaultRegistrySweepInterval
	}
	r := &Registry{
		cfg:           cfg,
		poolOpts:      opts.Pool,
		idleTimeout:   idle,
		sweepInterval: sweep,
		pools:         make(map[string]*entry),
		done:          make(chan struct{}),
	}
	r.wg.Add(1)
	go r.janitor()
	return r, nil
}

// Lease is a connection checked out through a Registry. It embeds *Conn, so it
// is used exactly like one, except that Release must be called to return the
// connection to its pool and let the registry know the pool is idle again.
type Lease struct {
	*Conn

	registry *Registry
	entry    *entry
	released atomic.Bool
}

// Release returns the connection to the user's pool. It is idempotent: a second
// call is a no-op, so a double Release cannot return the connection twice or
// unbalance the registry's inUse count.
func (l *Lease) Release() {
	if !l.released.CompareAndSwap(false, true) {
		return
	}
	l.Conn.Release()
	l.registry.release(l.entry)
}

// Acquire checks a connection out of the user's pool, creating the pool lazily
// on first use. A password supplied after the first call is ignored: the pool
// keeps the credentials it was created with. The returned Lease must be
// Released.
func (r *Registry) Acquire(ctx context.Context, username, password string) (*Lease, error) {
	e, err := r.getOrCreate(username, password)
	if err != nil {
		return nil, err
	}
	conn, err := e.pool.Acquire(ctx)
	if err != nil {
		r.release(e)
		return nil, err
	}
	return &Lease{Conn: conn, registry: r, entry: e}, nil
}

// MoveAvailable reports whether the account's IMAP server advertises MOVE (RFC
// 6851), so the list knows whether to offer a move at all (D11). It borrows one
// pooled connection and asks that connection's cached capability answer, so
// CAPABILITY is sent once per connection rather than once per render. It never
// reports true for a capability the connection has not confirmed.
func (r *Registry) MoveAvailable(ctx context.Context, username, password string) (bool, error) {
	lease, err := r.Acquire(ctx, username, password)
	if err != nil {
		return false, err
	}
	defer lease.Release()
	return lease.SupportsMove(ctx)
}

// CloseUser closes and forgets the user's pool, if any. It is idempotent and is
// called on logout so a departing session's connections are not held open.
// A pool created again later starts fresh.
func (r *Registry) CloseUser(username string) error {
	r.mu.Lock()
	e := r.pools[username]
	delete(r.pools, username)
	r.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.pool.Close()
}

// Close stops the janitor and closes every pool. Acquire afterwards returns
// ErrRegistryClosed. Close is idempotent.
func (r *Registry) Close() error {
	r.closeOnce.Do(func() {
		r.mu.Lock()
		r.closed = true
		pools := make([]*Pool, 0, len(r.pools))
		for _, e := range r.pools {
			pools = append(pools, e.pool)
		}
		clear(r.pools)
		r.mu.Unlock()

		close(r.done)
		r.wg.Wait()

		var errs []error
		for _, p := range pools {
			errs = append(errs, p.Close())
		}
		r.closeErr = errors.Join(errs...)
	})
	return r.closeErr
}

// getOrCreate returns the user's entry, creating the pool and counting the
// checkout in the same critical section. Counting before the pool is acquired
// is what keeps the janitor from evicting a pool that a request is about to
// use.
func (r *Registry) getOrCreate(username, password string) (*entry, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, ErrRegistryClosed
	}
	e := r.pools[username]
	if e == nil {
		p, err := NewPool(r.cfg, username, password, r.poolOpts)
		if err != nil {
			return nil, err
		}
		e = &entry{pool: p, lastUsed: time.Now()}
		r.pools[username] = e
	}
	e.inUse++
	e.lastUsed = time.Now()
	return e, nil
}

// release balances a getOrCreate checkout.
func (r *Registry) release(e *entry) {
	r.mu.Lock()
	e.inUse--
	e.lastUsed = time.Now()
	r.mu.Unlock()
}

// janitor evicts idle pools until Close.
func (r *Registry) janitor() {
	defer r.wg.Done()
	ticker := time.NewTicker(r.sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-r.done:
			return
		case <-ticker.C:
			r.evictIdle()
		}
	}
}

// evictIdle closes and forgets pools that have gone unused beyond the idle
// timeout. A pool with a connection checked out is never evicted, so an
// in-flight request cannot have its session closed underneath it.
func (r *Registry) evictIdle() {
	if r.idleTimeout < 0 {
		return
	}
	now := time.Now()
	var expired []*Pool
	r.mu.Lock()
	for username, e := range r.pools {
		if e.inUse > 0 || now.Sub(e.lastUsed) <= r.idleTimeout {
			continue
		}
		delete(r.pools, username)
		expired = append(expired, e.pool)
	}
	r.mu.Unlock()

	for _, p := range expired {
		_ = p.Close()
	}
}
