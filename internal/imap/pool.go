package imap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emersion/go-imap/v2"
)

const (
	// DefaultPoolMaxConns bounds how many authenticated connections a Pool holds
	// for one account. Dovecot's default mail_max_userip_connections is 10, so a
	// cap of 3 leaves ample headroom for the webmail and any other clients that
	// share the source IP.
	DefaultPoolMaxConns = 3

	// maxPoolMaxConns is the hard ceiling NewPool accepts. Staying well under the
	// server's per-IP connection limit is the point of the pool, so an oversized
	// cap is rejected rather than silently clamped.
	maxPoolMaxConns = 3

	// DefaultPoolIdleTimeout closes a connection that has sat unused this long.
	DefaultPoolIdleTimeout = 5 * time.Minute

	// defaultProbeTimeout bounds the liveness NOOP a Pool sends before handing a
	// reused connection back out.
	defaultProbeTimeout = 5 * time.Second

	// defaultCommandTimeout bounds a single caller-visible command exchange
	// (LOGIN, SELECT) so a server that accepts the connection but never answers
	// cannot hang the caller indefinitely.
	defaultCommandTimeout = 30 * time.Second
)

// ErrPoolClosed reports that Acquire was called on a closed Pool.
var ErrPoolClosed = errors.New("imap: pool is closed")

// TrafficCounter tallies the IMAP work one request causes: every command sent
// on a pooled connection, and every pool acquire. It exists so the fan-out a
// render costs is measurable against a real server rather than inferred from the
// source, because the cached-socket benchmarks cannot show it.
//
// The counter is carried in the request context (see WithTrafficCounter), so the
// pool and the command helpers attribute their work to whoever attached one and
// keep working unchanged when nobody did.
type TrafficCounter struct {
	commands atomic.Int64
	acquires atomic.Int64
}

// NewTrafficCounter returns a zeroed counter.
func NewTrafficCounter() *TrafficCounter { return &TrafficCounter{} }

// Commands reports how many IMAP commands were issued under the counter.
func (t *TrafficCounter) Commands() int64 {
	if t == nil {
		return 0
	}
	return t.commands.Load()
}

// Acquires reports how many pool connections were checked out under the counter.
func (t *TrafficCounter) Acquires() int64 {
	if t == nil {
		return 0
	}
	return t.acquires.Load()
}

// LogValue renders the tally as a group, so one debug record carries both counts.
func (t *TrafficCounter) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Int64("commands", t.Commands()),
		slog.Int64("acquires", t.Acquires()),
	)
}

// trafficCounterKey is unexported so nothing outside this package can attach or
// read a counter under a different type.
type trafficCounterKey struct{}

// WithTrafficCounter returns ctx carrying counter. Commands and acquires issued
// on connections checked out or used with the returned context are added to it.
func WithTrafficCounter(ctx context.Context, counter *TrafficCounter) context.Context {
	return context.WithValue(ctx, trafficCounterKey{}, counter)
}

// StartTraffic returns ctx with a counter and that counter. A context that
// already carries one is left alone and its counter returned, so one request is
// tallied exactly once however many layers start counting it.
func StartTraffic(ctx context.Context) (context.Context, *TrafficCounter) {
	if c := trafficFrom(ctx); c != nil {
		return ctx, c
	}
	counter := NewTrafficCounter()
	return WithTrafficCounter(ctx, counter), counter
}

// trafficFrom returns the counter ctx carries, or nil when it carries none.
func trafficFrom(ctx context.Context) *TrafficCounter {
	if ctx == nil {
		return nil
	}
	counter, _ := ctx.Value(trafficCounterKey{}).(*TrafficCounter)
	return counter
}

// countCommand records one IMAP command sent under ctx.
func countCommand(ctx context.Context) {
	if counter := trafficFrom(ctx); counter != nil {
		counter.commands.Add(1)
	}
}

// PoolOptions tune a Pool. The zero value is usable.
type PoolOptions struct {
	// MaxConns is the hard cap on authenticated connections, 1 through 3. Zero
	// selects DefaultPoolMaxConns; a larger value is rejected so the pool cannot
	// exceed the server's per-IP connection limit.
	MaxConns int
	// IdleTimeout closes a connection idle for longer than this. Zero selects
	// DefaultPoolIdleTimeout; a negative value disables idle reaping.
	IdleTimeout time.Duration
	// ProbeTimeout bounds the liveness probe sent to a reused connection. Zero
	// selects a sensible default.
	ProbeTimeout time.Duration
	// CommandTimeout bounds a single command the pool issues on the caller's
	// behalf (LOGIN, the revive re-SELECT, and Conn.Select), so a stalled server
	// cannot hang Acquire or Select. Zero selects a sensible default.
	CommandTimeout time.Duration
	// Logger receives the pool's connection-lifecycle records: a reconnect at
	// info, a discarded pooled connection at info, an idle expiry at debug. Nil
	// selects slog.Default().
	Logger *slog.Logger
}

// Pool is a bounded set of authenticated IMAP connections for a single account.
// Acquire checks a connection out, Release returns it, and connections are
// reused across calls instead of logging in again per request. A Pool is safe
// for concurrent use.
type Pool struct {
	cfg      Config
	username string
	password string

	idleTTL        time.Duration
	probeTimeout   time.Duration
	commandTimeout time.Duration
	logger         *slog.Logger

	// sem holds one token per connection currently checked out, so Acquire
	// blocks (and honours its context) once max connections are in use.
	sem chan struct{}
	// done is closed by Close, waking Acquire waiters.
	done chan struct{}

	mu     sync.Mutex
	free   []*Conn
	closed bool
}

// NewPool returns an idle Pool for one account. No connection is opened until
// the first Acquire. The credentials are kept so a dropped connection can be
// re-dialled and re-authenticated without the caller re-supplying them.
func NewPool(cfg Config, username, password string, opts PoolOptions) (*Pool, error) {
	maxConns := opts.MaxConns
	if maxConns == 0 {
		maxConns = DefaultPoolMaxConns
	}
	if maxConns < 1 || maxConns > maxPoolMaxConns {
		return nil, fmt.Errorf("imap: pool max connections %d out of range 1..%d", maxConns, maxPoolMaxConns)
	}
	idleTTL := opts.IdleTimeout
	if idleTTL == 0 {
		idleTTL = DefaultPoolIdleTimeout
	}
	probe := opts.ProbeTimeout
	if probe == 0 {
		probe = defaultProbeTimeout
	}
	command := opts.CommandTimeout
	if command == 0 {
		command = defaultCommandTimeout
	}
	return &Pool{
		cfg:            cfg,
		username:       username,
		password:       password,
		idleTTL:        idleTTL,
		probeTimeout:   probe,
		commandTimeout: command,
		logger:         cmp.Or(opts.Logger, slog.Default()),
		sem:            make(chan struct{}, maxConns),
		done:           make(chan struct{}),
	}, nil
}

// Conn is an authenticated IMAP connection checked out of a Pool. It must be
// returned with Release once the caller is done; after Release it must not be
// used again.
type Conn struct {
	pool   *Pool
	client *Client

	mailbox     string
	uidValidity uint32
	changed     bool
	idleSince   time.Time

	// moveSupport is the MOVE (RFC 6851) answer this connection confirmed, nil
	// until SupportsMove has asked. Capabilities cannot change on an
	// authenticated connection, so the answer is kept for the connection's life
	// and a repeated ask costs no CAPABILITY. revive clears it, because there
	// the client it was read from is replaced.
	moveSupport *bool
}

// Client returns the underlying connection for issuing IMAP commands. The
// caller borrows it until Release and must not close it directly.
func (c *Conn) Client() *Client { return c.client }

// Select selects a mailbox and records its UIDVALIDITY so a later reconnect can
// restore the same mailbox and report whether the UIDVALIDITY changed. When the
// server advertises CONDSTORE the SELECT carries the CONDSTORE parameter, so
// the reply reports HIGHESTMODSEQ and CHANGEDSINCE fetches are permitted — the
// incremental sync ladder depends on both. The wait is bounded by ctx and by
// the pool's command timeout (whichever ends first), and the connection is
// closed if the server stalls, so Select never hangs on an unresponsive server
// and honours a caller that gives up.
func (c *Conn) Select(ctx context.Context, mailbox string) (*imap.SelectData, error) {
	condStore, err := c.supportsCondStore(ctx)
	if err != nil {
		return nil, err
	}
	var data *imap.SelectData
	data, err = boundedValue(ctx, c.pool.commandTimeout, c.client, func() (*imap.SelectData, error) {
		return c.client.c.Select(mailbox, &imap.SelectOptions{CondStore: condStore}).Wait()
	})
	if err != nil {
		return nil, err
	}
	c.mailbox = mailbox
	c.uidValidity = data.UIDValidity
	return data, nil
}

// supportsCondStore reports whether the server advertises CONDSTORE, so SELECT
// can request it. Without it the sync ladder cannot patch and rebuilds. The
// probe is bounded like every other pooled command: a server that answers LOGIN
// and then stalls on CAPABILITY must not hold the connection Select borrowed.
func (c *Conn) supportsCondStore(ctx context.Context) (bool, error) {
	caps, err := c.capability(ctx)
	if err != nil {
		return false, err
	}
	return caps.Has(imap.CapCondStore), nil
}

// capability issues CAPABILITY under the pool's command timeout and ctx —
// whichever fires first — so a server that accepts the command and never
// answers cannot hold the pooled connection, and the render or sync that
// borrowed it, open. On timeout the client is closed to unblock the in-flight
// read, exactly as every other bounded wait does; the pool reconnects on the
// next Acquire.
func (c *Conn) capability(ctx context.Context) (imap.CapSet, error) {
	caps, err := boundedValue(ctx, c.pool.commandTimeout, c.client, func() (imap.CapSet, error) {
		return c.client.c.Capability().Wait()
	})
	if err != nil {
		return nil, fmt.Errorf("imap: capability: %w", err)
	}
	return caps, nil
}

// markBroken marks this connection unusable, so Release discards it instead of
// returning it to the pool. A panic that unwound through a command leaves the
// protocol state unknown just as an abandoned reply does.
func (c *Conn) markBroken() { c.client.markBroken() }

// Mailbox returns the mailbox this connection last selected, or "" when none.
func (c *Conn) Mailbox() string { return c.mailbox }

// UIDValidity returns the UIDVALIDITY of the last selected mailbox, or 0.
func (c *Conn) UIDValidity() uint32 { return c.uidValidity }

// UIDValidityChanged reports whether the most recent Acquire had to reconnect
// and found the mailbox's UIDVALIDITY different from the value recorded when
// the connection was released. When true, any cache keyed to the old
// UIDVALIDITY must be wiped. It describes the most recent Acquire only.
func (c *Conn) UIDValidityChanged() bool { return c.changed }

// Release returns the connection to its Pool. The connection is not usable
// afterwards.
func (c *Conn) Release() { c.pool.release(c) }

// Acquire checks a connection out of the pool, blocking until one is free, a new
// one can be opened, or ctx is done. A reused connection is liveness-probed; a
// stale one is reconnected, re-SELECTed and its UIDVALIDITY re-checked before it
// is returned, so a dropped connection is never handed to the caller.
func (p *Pool) Acquire(ctx context.Context) (*Conn, error) {
	select {
	case <-p.done:
		return nil, ErrPoolClosed
	default:
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("imap: acquire connection: %w", ctx.Err())
	case <-p.done:
		return nil, ErrPoolClosed
	case p.sem <- struct{}{}:
	}
	if counter := trafficFrom(ctx); counter != nil {
		counter.acquires.Add(1)
	}

	c, err := p.checkout(ctx)
	if err != nil {
		<-p.sem
		return nil, err
	}
	return c, nil
}

// Close discards the idle connections and marks the pool closed. Connections
// currently checked out are closed when they are released. Close is idempotent.
func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	free := p.free
	p.free = nil
	close(p.done)
	p.mu.Unlock()

	var errs []error
	for _, c := range free {
		if err := c.client.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// checkout returns a usable connection, preferring a pooled one over a new dial.
func (p *Pool) checkout(ctx context.Context) (*Conn, error) {
	c, err := p.takeFree(ctx)
	if err != nil {
		return nil, err
	}
	if c != nil {
		return c, nil
	}

	client, err := p.dial(ctx)
	if err != nil {
		return nil, err
	}
	return &Conn{pool: p, client: client}, nil
}

// takeFree pops a connection from the idle list, dropping any that outlived the
// idle timeout, and revives it. It returns (nil, nil) when no connection is
// available, so the caller dials a fresh one.
func (p *Pool) takeFree(ctx context.Context) (*Conn, error) {
	now := time.Now()

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, ErrPoolClosed
	}
	free := p.free
	p.free = nil
	var expired []*Client
	for _, c := range free {
		if p.idleTTL > 0 && now.Sub(c.idleSince) > p.idleTTL {
			expired = append(expired, c.client)
			continue
		}
		p.free = append(p.free, c)
	}
	var c *Conn
	if n := len(p.free); n > 0 {
		c = p.free[n-1]
		p.free = p.free[:n-1]
	}
	p.mu.Unlock()

	for _, client := range expired {
		_ = client.Close()
	}
	if len(expired) > 0 {
		// An idle expiry is routine housekeeping, not an outcome, so it is debug.
		p.logger.Debug("imap: pool closed idle connections", "closed", len(expired), "idle_timeout", p.idleTTL)
	}

	if c == nil {
		return nil, nil
	}
	if err := p.revive(ctx, c); err != nil {
		// A failed revive means the stale connection is unusable. Discard it and
		// let checkout fall back to a fresh dial, which satisfies a caller that
		// does not need the old mailbox rather than failing the whole Acquire.
		_ = c.client.Close()
		// Losing a pooled connection and dialling a new one is an outcome an
		// operator should see at the default level: the pool recovered, and the
		// error says why it had to.
		p.logger.Info("imap: pool discarded an unusable connection", "error", err)
		return nil, nil
	}
	return c, nil
}

// revive verifies a pooled connection is still alive and, when it is not,
// reconnects, re-auths, re-SELECTs the last mailbox and re-checks UIDVALIDITY.
// A stale connection never survives revive.
func (p *Pool) revive(ctx context.Context, c *Conn) error {
	if err := p.probeConn(ctx, c.client); err == nil {
		c.changed = false
		return nil
	}

	client, err := p.dial(ctx)
	if err != nil {
		return err
	}
	if c.mailbox != "" {
		data, err := boundedValue(ctx, p.commandTimeout, client, func() (*imap.SelectData, error) {
			return client.c.Select(c.mailbox, nil).Wait()
		})
		if err != nil {
			_ = client.Close()
			return fmt.Errorf("imap: re-select %q after reconnect: %w", c.mailbox, err)
		}
		c.changed = data.UIDValidity != c.uidValidity
		c.uidValidity = data.UIDValidity
	} else {
		c.changed = false
	}

	_ = c.client.Close()
	c.client = client
	c.moveSupport = nil
	// A replaced connection is an outcome — the pool lost one and carried on —
	// so it is one info line, unlike the per-command traffic it took to notice.
	p.logger.InfoContext(ctx, "imap: pool reconnected a dropped connection", "mailbox", c.mailbox)
	return nil
}

// probeConn sends NOOP to confirm a connection is healthy, bounding the wait
// with the pool's probe timeout. On timeout it closes the connection, because
// the in-flight read cannot be cancelled any other way.
//
// The probe runs on every Acquire rather than inside a "recently verified"
// window, because the server's own handling of an idle connection gives no
// interval a client can name. Dovecot — the target deployment — destroys a
// client that has stopped sending input (src/imap/imap-client.c,
// client_idle_timeout(): "Inactivity - no input for %d secs", preceded by
// "* BYE Inactivity" when the client is idle), and that constant is compiled
// into the running server, not negotiated with it: a pooled connection can be
// closed by the server at any point between two webmail requests, and a
// half-closed socket only reports the loss when something is written to it. The
// pool's own idle reaping (DefaultPoolIdleTimeout) does not see that loss
// either. The one setting that looks like a lifetime knob does not bound one:
// imap_idle_notify_interval (default 120 s, src/imap/imap-settings.c) paces how
// often an IDLEing connection is told about changes. So the first command sent
// after an acquire is the only reliable liveness signal, and paying it as a NOOP
// costs less than letting a caller's real command be the probe: a NOOP is not
// free server-side (cmd_noop runs cmd_sync with IMAP_SYNC_FLAG_SAFE,
// src/imap/cmd-noop.c), but it cannot half-apply, and a failed probe discards
// the connection and dials a fresh one, which is already the behaviour on error.
func (p *Pool) probeConn(ctx context.Context, c *Client) error {
	return boundedWait(ctx, p.probeTimeout, c, func() error { return c.c.Noop().Wait() })
}

// boundedWait runs fn, which blocks on a server reply, and returns as soon as fn
// finishes, ctx is done, or timeout expires. IMAP replies cannot be cancelled in
// flight, so a wait that gives up for either reason marks the connection broken
// and closes it: the reply fn was waiting for is still in the reader, and the
// next command would read it as its own answer. A broken connection is discarded
// by Release rather than pooled. fn's goroutine then finishes and sends on the
// buffered channel, which never blocks.
//
// A panicking fn is recovered rather than left to take the process down: it is
// logged with its stack at error, the connection is marked broken, and the
// caller gets an error instead of waiting out the timeout for a reply that will
// never come.
func boundedWait(ctx context.Context, timeout time.Duration, client *Client, fn func() error) error {
	// Every command exchange, including the liveness probe, the LOGIN and the
	// revive re-SELECT, goes through here, so this is the one place that sees
	// the whole command count for a request.
	countCommand(ctx)
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logCommandPanic(client, r)
				client.markBroken()
				done <- fmt.Errorf("imap: command panicked: %v", r)
			}
		}()
		done <- fn()
	}()

	select {
	case err := <-done:
		return err
	case <-waitCtx.Done():
		client.markBroken()
		_ = client.Close()
		return waitCtx.Err()
	}
}

// logCommandPanic records a panic recovered from a command goroutine, with the
// stack, so the site that panicked is identifiable from the log alone.
func logCommandPanic(client *Client, recovered any) {
	client.logger().ErrorContext(context.Background(), "imap: command panicked; connection discarded",
		"panic", recovered, "addr", client.addr, "stack", string(debug.Stack()))
}

// boundedValue is boundedWait for a command that produces a value, and it exists
// because the obvious shape races.
//
// On timeout boundedWait returns while fn's goroutine is still running. A closure
// that writes a captured variable which the caller then reads is therefore a data
// race against the abandoned goroutine — reachable whenever a server stalls, which
// is exactly the case the bound exists for. Carrying the value over a buffered
// channel means the timeout path shares nothing with the caller.
func boundedValue[T any](ctx context.Context, timeout time.Duration, client *Client, fn func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	// Buffered, so the abandoned goroutine can always finish its send and exit
	// rather than blocking forever on a channel nobody will read.
	done := make(chan result, 1)
	waitErr := boundedWait(ctx, timeout, client, func() error {
		v, err := fn()
		done <- result{value: v, err: err}
		return err
	})
	if waitErr != nil {
		var zero T
		return zero, waitErr
	}
	r := <-done
	return r.value, r.err
}

// dial opens and authenticates a fresh connection. The dialer's timeout is not
// context-aware, so ctx is only checked before dialling, and the LOGIN reply is
// bounded by ctx (capped by the pool's command timeout) so a server that stalls
// the LOGIN cannot hang Acquire.
func (p *Pool) dial(ctx context.Context) (*Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("imap: dial connection: %w", err)
	}
	client, err := Dial(p.cfg)
	if err != nil {
		return nil, err
	}
	client.log = p.logger
	if err := boundedWait(ctx, p.commandTimeout, client, func() error {
		return client.Login(p.username, p.password)
	}); err != nil {
		return nil, err
	}
	p.identify(ctx, client)
	return client, nil
}

// identify announces the client identity on a freshly dialled connection when
// the server advertises RFC 2971's ID (see Client.Identify). Both the
// capability read and the command are best-effort diagnostics: an identity is
// for the server's logs, so a failure here is a debug line and never fails the
// dial — the connection is authenticated either way.
func (p *Pool) identify(ctx context.Context, client *Client) {
	if client.id.Name == "" {
		return
	}
	caps, err := boundedValue(ctx, p.commandTimeout, client, func() (imap.CapSet, error) {
		return client.c.Capability().Wait()
	})
	if err != nil {
		p.logger.Debug("imap: capability read before ID failed", "error", err)
		return
	}
	if err := client.Identify(ctx, caps); err != nil {
		p.logger.Debug("imap: id announcement failed", "error", err)
	}
}

// release returns a connection to the idle list, or closes it when the pool is
// closed or the connection was left broken. A broken connection is closed and
// its semaphore slot freed without being pooled, so the next Acquire dials a
// fresh one: a command abandoned mid-flight leaves the protocol state unknown,
// and reusing the socket would hand the next caller a desynchronised stream.
func (p *Pool) release(c *Conn) {
	c.changed = false
	c.idleSince = time.Now()

	if c.client.isBroken() {
		_ = c.client.Close()
		<-p.sem
		// Losing a connection this way is an outcome — the pool carried on without
		// it — and at the default level an operator should see it happen.
		p.logger.Info("imap: pool discarded a broken connection", "reason", "command abandoned")
		return
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = c.client.Close()
		<-p.sem
		return
	}
	p.free = append(p.free, c)
	p.mu.Unlock()

	<-p.sem
}
