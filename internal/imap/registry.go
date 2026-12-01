package imap

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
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

// maxAcquireAttempts bounds how many times Acquire retries after a concurrent
// credential change closed the pool it had picked. Each attempt sees the entry a
// competing Acquire just rebuilt, so one retry is normally enough; the bound
// keeps a pathological password flip-flop from spinning forever.
const maxAcquireAttempts = 8

// RegistryOptions tune a Registry. The zero value is usable.
type RegistryOptions struct {
	// Pool is applied to every Pool the registry creates. Its Logger also
	// receives the registry's own outcome records, defaulting to slog.Default().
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
	logger        *slog.Logger
	idleTimeout   time.Duration
	sweepInterval time.Duration

	mu sync.Mutex
	// pools holds one entry per user, keyed by the bare username, which carries
	// the invariant the registry relies on without a per-user account id:
	// one username maps to exactly one host and exactly one credential. The
	// instance-wide server config fixes the host, so the credential is the only
	// thing that can vary, and an entry whose credential no longer matches the
	// supplied one is replaced rather than reused. See
	// docs/adr/0019-multi-account.md: a second credential sharing a username
	// would otherwise be served over the first account's authenticated session.
	pools  map[string]*entry
	closed bool

	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
	closeErr  error
}

// entry is one user's pool plus the bookkeeping the janitor needs: how many
// connections are currently checked out, when the pool was last used, and a
// fingerprint of the credential the pool was built with.
type entry struct {
	pool *Pool
	// cred identifies the pool's credential without keeping the password as a
	// key: an Acquire that supplies a different one must not reuse this pool.
	cred     [sha256.Size]byte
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
		logger:        cmp.Or(opts.Pool.Logger, slog.Default()),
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
// on first use. The pool is built with the supplied credentials; if it holds a
// different password than the one supplied, the stale pool is closed and a new
// one is built, so a changed password recovers instead of being served over the
// old authenticated session. The returned Lease must be Released.
func (r *Registry) Acquire(ctx context.Context, username, password string) (*Lease, error) {
	// Another request may rebuild the user's pool with a different credential
	// between the lookup and the checkout, closing the pool this attempt picked.
	// Retrying rather than failing keeps a request with a current credential from
	// being broken by an unrelated one that is stale.
	for range maxAcquireAttempts {
		e, err := r.getOrCreate(username, password)
		if err != nil {
			return nil, err
		}
		conn, err := e.pool.Acquire(ctx)
		if err != nil {
			r.release(e)
			if errors.Is(err, ErrPoolClosed) && ctx.Err() == nil {
				continue
			}
			return nil, err
		}
		return &Lease{Conn: conn, registry: r, entry: e}, nil
	}
	// The username and the attempt count are the whole diagnosis a log line gets
	// from this error: which user's acquire lost the race every time, and that the
	// bound rather than the caller's context is what ended the retries.
	return nil, fmt.Errorf("imap: acquire connection for %q: gave up after %d attempts: %w",
		username, maxAcquireAttempts, ErrPoolClosed)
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
// use. An entry built with a different credential is dropped here so no request
// is served over a session that authenticated with a password its caller did
// not supply.
func (r *Registry) getOrCreate(username, password string) (*entry, error) {
	cred := sha256.Sum256([]byte(password))

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil, ErrRegistryClosed
	}
	e := r.pools[username]
	var stale *Pool
	if e == nil || e.cred != cred {
		p, err := NewPool(r.cfg, username, password, r.poolOpts)
		if err != nil {
			r.mu.Unlock()
			return nil, err
		}
		if e != nil {
			stale = e.pool
		}
		e = &entry{pool: p, cred: cred, lastUsed: time.Now()}
		r.pools[username] = e
	}
	e.inUse++
	e.lastUsed = time.Now()
	r.mu.Unlock()

	if stale != nil {
		// Closing outside the lock keeps a slow close from blocking every other
		// user's Acquire. The username is the only identity logged: the credential
		// fingerprint is bookkeeping, and the password never reaches a log line.
		attrs := []any{"user", username}
		if err := stale.Close(); err != nil {
			attrs = append(attrs, "error", err)
		}
		r.logger.Info("imap: registry rebuilt the pool after a credential change", attrs...)
	}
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
