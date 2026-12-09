// This file implements the IDLE watcher: one goroutine per user that holds a
// single IMAP connection, SELECTs the watched mailbox, issues IDLE and re-issues
// it before the server's 30-minute cutoff, and publishes the server's
// unsolicited mailbox changes onto the update bus. A dropped connection is
// re-dialled, re-SELECTed and its UIDVALIDITY re-checked before IDLE resumes.
//
// The watcher owns its connection as a one-connection Pool, so the IDLE socket
// is bounded like any other connection and is closed on Stop. It wraps the
// frozen Config/Pool interfaces: installing the UnilateralDataHandler is what
// makes the connection report changes, and that handler must be per-connection
// (it is closed over the watched mailbox), which is why the watcher builds its
// own pool rather than sharing the request pool's handler-less connections.
package imap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2/imapclient"

	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

const (
	// DefaultIdleReissue is how long the watcher lets one IDLE run before it
	// ends the command and issues it again. It MUST stay below go-imap's
	// internal idleRestartInterval (28 * time.Minute in v2.0.0-beta.9): the
	// library's IdleCommand manager does not watch its child's completion, so
	// a server that ends the IDLE itself (Dovecot aborts one) leaves Wait()
	// blind until the manager's own timer fires — with our cycle shorter, our
	// re-issue always ends the IDLE first, and a server-initiated end costs at
	// most one cycle of blindness instead of a silent multi-minute stall
	// (the 2026-12-09 incident: 289 seconds of no commands after the last
	// DONE, the watcher deaf until the tab closed). It also stays under RFC
	// 2177's 30-minute window, so the watcher — not the library — owns the
	// re-issue.
	DefaultIdleReissue = 25 * time.Minute

	// DefaultStopGrace bounds how long Stop waits for the IDLE command to
	// acknowledge its DONE. A peer that never answers — a half-open socket left
	// by a resuming laptop or a flapping VPN — cannot be detected from the
	// client side, and IMAP replies cannot be cancelled in flight, so the wait
	// needs a ceiling: a live server answers DONE in milliseconds, and five
	// seconds is far below the ~30 minutes the IDLE command itself can run, so
	// a stop that reaches it means the socket is gone rather than slow.
	DefaultStopGrace = 5 * time.Second

	// defaultWatcherBackoffMin and defaultWatcherBackoffMax bound the
	// exponential reconnect backoff.
	defaultWatcherBackoffMin = time.Second
	defaultWatcherBackoffMax = 30 * time.Second
)

// WatcherOptions tune a Watcher. The zero value is usable.
type WatcherOptions struct {
	// IdleReissue is how long to hold one IDLE before re-issuing it. Zero
	// selects DefaultIdleReissue.
	IdleReissue time.Duration
	// BackoffMin and BackoffMax bound the reconnect backoff. Zero selects
	// defaults; BackoffMax below BackoffMin is raised to BackoffMin.
	BackoffMin time.Duration
	BackoffMax time.Duration
	// CommandTimeout bounds LOGIN and SELECT on the watcher's connection. Zero
	// selects the pool default.
	CommandTimeout time.Duration
	// StopGrace bounds how long Stop waits for the pending IDLE reply. Zero
	// selects DefaultStopGrace.
	StopGrace time.Duration
	// Logger receives reconnect diagnostics. Nil selects slog.Default().
	Logger *slog.Logger
}

// Watcher holds one IDLE connection for a user's mailbox and publishes the
// changes it observes. Create one with NewWatcher, run it with Start, and stop
// it with Stop; Stop releases the connection so nothing leaks.
type Watcher struct {
	mailbox     string
	bus         *updates.Bus
	idleReissue time.Duration
	stopGrace   time.Duration
	backoffMin  time.Duration
	backoffMax  time.Duration
	logger      *slog.Logger

	pool *Pool

	// lastUIDValidity is the UIDVALIDITY generation the watcher last saw on
	// this mailbox: the reset signal's baseline, compared in ensureSelected so
	// a fresh dial after a discarded broken connection still publishes a reset
	// to the consumer when the generation changed.
	lastUIDValidity uint32

	startOnce sync.Once
	stopOnce  sync.Once
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

// NewWatcher returns a Watcher for mailbox on the account username/password at
// cfg, publishing changes to bus. cfg.UnilateralDataHandler is replaced with the
// watcher's own handler. The watcher holds one connection, dialled lazily on
// Start; Stop closes it.
func NewWatcher(cfg Config, username, password, mailbox string, bus *updates.Bus, opts WatcherOptions) (*Watcher, error) {
	if mailbox == "" {
		return nil, errors.New("imap: watcher mailbox is empty")
	}
	if bus == nil {
		return nil, errors.New("imap: watcher bus is nil")
	}
	idleReissue := opts.IdleReissue
	if idleReissue <= 0 {
		idleReissue = DefaultIdleReissue
	}
	backoffMin := opts.BackoffMin
	if backoffMin <= 0 {
		backoffMin = defaultWatcherBackoffMin
	}
	backoffMax := opts.BackoffMax
	if backoffMax < backoffMin {
		backoffMax = backoffMin
	}
	stopGrace := opts.StopGrace
	if stopGrace <= 0 {
		stopGrace = DefaultStopGrace
	}

	w := &Watcher{
		mailbox:     mailbox,
		bus:         bus,
		idleReissue: idleReissue,
		stopGrace:   stopGrace,
		backoffMin:  backoffMin,
		backoffMax:  backoffMax,
		logger:      cmp.Or(opts.Logger, slog.Default()),
	}
	cfg.UnilateralDataHandler = w.handler()

	// A one-connection pool: the IDLE socket is one connection of the account's
	// budget, and the pool re-dials, re-SELECTs and re-checks UIDVALIDITY when it
	// is dropped.
	pool, err := NewPool(cfg, username, password, PoolOptions{
		MaxConns:       1,
		CommandTimeout: opts.CommandTimeout,
	})
	if err != nil {
		return nil, err
	}
	w.pool = pool
	return w, nil
}

// Mailbox returns the mailbox the watcher watches.
func (w *Watcher) Mailbox() string { return w.mailbox }

// Start launches the watcher goroutine. It returns immediately and is a no-op
// after the first call. The watcher runs until Stop is called or ctx is
// cancelled.
func (w *Watcher) Start(ctx context.Context) {
	w.startOnce.Do(func() {
		ctx, w.cancel = context.WithCancel(ctx)
		w.wg.Add(1)
		go func() {
			defer w.wg.Done()
			w.run(ctx)
		}()
	})
}

// Stop stops the watcher, waits for its goroutine to finish, and closes its
// connection. It is idempotent and safe to call when the watcher was never
// started.
func (w *Watcher) Stop() error {
	w.stopOnce.Do(func() {
		if w.cancel != nil {
			w.cancel()
		}
		w.wg.Wait()
	})
	return w.pool.Close()
}

// run reconnects with exponential backoff until the watcher is stopped or its
// pool is closed. A closed pool cannot recover, so it exits rather than
// retrying forever; a watch that survived an IDLE re-issue resets the backoff,
// so a drop after a long healthy session retries at the minimum.
//
// A panic inside one watch iteration is recovered inside watch rather than
// escaping the goroutine: it would take down the whole process, and with it
// every other user's session. The iteration's connection is marked broken, so
// the reconnect below dials a fresh one instead of reusing a socket whose
// protocol state the panic left unknown.
func (w *Watcher) run(ctx context.Context) {
	backoff := w.backoffMin
	for {
		reissued, err := w.watch(ctx)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, ErrPoolClosed) {
			return
		}
		if err == nil {
			if reissued {
				// The timer path: DONE was answered, re-issue immediately as
				// always.
				backoff = w.backoffMin
				continue
			}
			// A server-initiated IDLE end: the tagged completion arrived without
			// this client's DONE. This used to return, which retired the watcher
			// silently — the 2026-12-09 incident's 289-second command gap — so
			// now it re-issues, paced by the minimum backoff in case a server
			// aborts every IDLE the moment it opens.
			if !sleepCtx(ctx, w.backoffMin) {
				return
			}
			continue
		}
		if reissued {
			backoff = w.backoffMin
		}
		w.logger.Info("imap: idle watcher reconnecting",
			"mailbox", w.mailbox, "error", err, "backoff", backoff)
		if !sleepCtx(ctx, backoff) {
			return
		}
		backoff = min(backoff*2, w.backoffMax)
	}
}

// watch holds the connection and loops IDLE until it drops or the watcher is
// stopped. It reports whether any IDLE run survived its re-issue interval, and
// otherwise the connection error, so run can reset its backoff and retry.
func (w *Watcher) watch(ctx context.Context) (reissued bool, err error) {
	conn, err := w.pool.Acquire(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return false, nil
		}
		return false, err
	}
	defer conn.Release()
	defer func() {
		if r := recover(); r != nil {
			w.logPanic(r)
			// Unwound through an IMAP exchange: the reply in the reader is
			// unknown, so the connection cannot be reused.
			conn.markBroken()
			reissued, err = false, fmt.Errorf("imap: idle watcher panicked: %v", r)
		}
	}()

	if err := w.ensureSelected(ctx, conn); err != nil {
		return false, err
	}
	for {
		ok, err := w.idle(ctx, conn)
		if err != nil {
			return reissued, err
		}
		if ok {
			reissued = true
		}
		if ctx.Err() != nil {
			return reissued, nil
		}
	}
}

// ensureSelected makes sure the mailbox is selected and re-checks its
// UIDVALIDITY after a reconnect. The pool re-SELECTs the last mailbox when it
// revives a dropped connection, so no redundant SELECT is issued; a rotation is
// published as a reset so the consumer discards its cache.
func (w *Watcher) ensureSelected(ctx context.Context, conn *Conn) error {
	if conn.Mailbox() != w.mailbox {
		if _, err := conn.Select(ctx, w.mailbox); err != nil {
			return fmt.Errorf("imap: watcher select %q: %w", w.mailbox, err)
		}
	}
	// The generation check is the watcher's own, against the last UIDVALIDITY
	// it saw. The pool's revive path signals a reconnect through the conn's
	// changed flag, but a fresh dial — the path a discarded broken connection
	// takes — only carries the new generation on the conn, so the flag alone
	// misses it and the consumer would keep its stale cache.
	if w.lastUIDValidity != 0 && conn.uidValidity != w.lastUIDValidity {
		w.bus.Publish(updates.Event{Mailbox: w.mailbox, Kind: updates.KindReset})
	}
	w.lastUIDValidity = conn.uidValidity
	return nil
}

// idle issues IDLE on conn and returns when the re-issue timer fires (reissued
// true, so the caller loops and re-issues), the watcher is stopped (false, nil),
// or the connection drops (false, the error).
func (w *Watcher) idle(ctx context.Context, conn *Conn) (bool, error) {
	cmd, err := conn.Client().idle()
	if err != nil {
		// The IDLE command never reached the wire in a shape the server could
		// answer; the stream's state is unknown, so the connection must not be
		// pooled for the next caller.
		conn.markBroken()
		return false, fmt.Errorf("imap: watcher idle %q: %w", w.mailbox, err)
	}
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				// A panic in the IDLE wait would kill the process, and the reply
				// it was reading is unknown, so the connection goes with it.
				w.logPanic(r)
				conn.markBroken()
				done <- fmt.Errorf("imap: idle watcher command panicked: %v", r)
			}
		}()
		done <- cmd.Wait()
	}()

	timer := time.NewTimer(w.idleReissue)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		// Ending the command is not enough on its own: the reply is what the
		// pending read waits for, and a half-open socket never sends one, so an
		// unbounded wait here would hold Stop — and, through the realtime
		// manager, every open mail page — for as long as the socket lives.
		// Waiting is still the tidy path, so it gets the grace period first; the
		// pending read is unblocked by the pool close Stop performs next, which
		// closes the connection and lets the read return.
		_ = cmd.Close()
		select {
		case <-done:
		case <-time.After(w.stopGrace):
			// The IDLE reply is still outstanding: whether the server answers it
			// later, or never, this connection's protocol state is not known to
			// the pool. Marking it broken sends it to the discard path instead of
			// the free list, so a later Close cannot surface a stale reader error
			// and no caller inherits the reply.
			conn.markBroken()
			w.logger.Debug("imap: idle watcher stopped with its IDLE reply outstanding", "mailbox", w.mailbox)
		}
		return false, nil
	case <-timer.C:
		if err := cmd.Close(); err != nil {
			conn.markBroken()
			_ = <-done
			return false, fmt.Errorf("imap: watcher end idle %q: %w", w.mailbox, err)
		}
		if err := <-done; err != nil {
			// An IDLE that ended in error — a drop, or a response the parser could
			// not place — leaves the reader's position unknown. Marking the
			// connection broken sends it to the discard path at Release instead
			// of the free list, so the reconnect dials fresh and no later Close
			// reports the dead reader as if it were this stop's failure.
			conn.markBroken()
			return false, fmt.Errorf("imap: watcher idle %q: %w", w.mailbox, err)
		}
		return true, nil
	case err := <-done:
		if ctx.Err() != nil || err == nil {
			return false, nil
		}
		conn.markBroken()
		return false, fmt.Errorf("imap: watcher idle %q: %w", w.mailbox, err)
	}
}

// logPanic records a panic recovered from the watcher goroutine, with the stack,
// so the site that panicked is identifiable from the log alone.
func (w *Watcher) logPanic(recovered any) {
	w.logger.ErrorContext(context.Background(), "imap: idle watcher panicked; restarting",
		"mailbox", w.mailbox, "panic", recovered, "stack", string(debug.Stack()))
}

// handler builds the unsolicited-data hook the watcher's connection reports
// through. Each callback only publishes to the (non-blocking) bus, so it never
// stalls the client's reader.
func (w *Watcher) handler() *imapclient.UnilateralDataHandler {
	return &imapclient.UnilateralDataHandler{
		Mailbox: w.onMailbox,
		Expunge: w.onExpunge,
		Fetch:   w.onFetch,
	}
}

// onMailbox reports a mailbox status change; the untagged EXISTS response.
func (w *Watcher) onMailbox(data *imapclient.UnilateralDataMailbox) {
	var num uint32
	if data.NumMessages != nil {
		num = *data.NumMessages
	}
	w.bus.Publish(updates.Event{Mailbox: w.mailbox, Kind: updates.KindNew, NumMessages: num})
}

// onExpunge reports that a message was expunged.
func (w *Watcher) onExpunge(seqNum uint32) {
	w.bus.Publish(updates.Event{Mailbox: w.mailbox, Kind: updates.KindExpunge, SeqNum: seqNum})
}

// onFetch reports an unsolicited FETCH, i.e. a flag change.
func (w *Watcher) onFetch(msg *imapclient.FetchMessageData) {
	w.bus.Publish(updates.Event{Mailbox: w.mailbox, Kind: updates.KindFlags, SeqNum: msg.SeqNum})
}

// idle starts IDLE on the connection. It is unexported so the watcher, not a
// caller, owns the IDLE lifecycle.
func (c *Client) idle() (*imapclient.IdleCommand, error) {
	return c.c.Idle()
}

// sleepCtx sleeps for d, returning false if ctx ends first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
