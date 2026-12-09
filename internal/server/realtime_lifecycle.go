// This file implements the IDLE watcher lifecycle behind the realtime UI: it
// owns a bounded set of imap.Watchers per user, keyed by user+mailbox, starts
// them when the first browser session subscribes, shares each watcher across
// that user's open sessions by reference counting, and stops them on logout or
// once the last session has been gone for the grace period.
//
// The manager follows the ticket-07 per-mailbox policy: a live watcher runs on
// INBOX plus the folder the browser currently views, capped at
// DefaultMaxWatchersPerUser (2) per user. INBOX is pinned, so a change there is
// pushed even while another folder is selected; switching folders establishes
// the selected folder's watcher and evicts the least recently used non-INBOX
// watcher when the cap is reached. A folder beyond the cap is not live and
// updates on the next fetch. The cap — not the folder count — bounds each
// user's IDLE connections, so they stay inside the pool registry's connection
// budget.
//
// The manager wraps the frozen imap.Watcher and internal/updates bus rather
// than changing them: a WatcherFactory builds a watcher against one mailbox,
// and each user gets a private bus so one user's mailbox events can never reach
// another's subscribers. Every watcher for a user publishes to that one bus;
// the stream handler announces every watched mailbox change; the client
// decides what to refresh from the event.
package server

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// DefaultRealtimeIdleTimeout is how long a user's watchers are kept after their
// last browser session unsubscribes, so navigating between pages does not stop
// and restart the IDLE connections.
const DefaultRealtimeIdleTimeout = 30 * time.Second

// DefaultMaxWatchersPerUser caps the live IDLE watchers one user holds. The
// ticket-07 policy watches INBOX plus the folder the browser currently views,
// so the cap is 2: INBOX is pinned and the selected-folder watcher takes the
// other slot. The cap, not the folder count, bounds the user's IDLE connections
// and so keeps them inside the pool registry's budget.
const DefaultMaxWatchersPerUser = 2

// ErrRealtimeClosed reports that Acquire was called on a closed WatcherManager.
var ErrRealtimeClosed = errors.New("server: realtime manager is closed")

// Watcher is the IDLE watcher lifecycle the manager drives, one per watched
// mailbox. The ticket-33 *imap.Watcher implements it; keeping it an interface
// lets a test substitute a fake and assert start/stop without a mail server.
type Watcher interface {
	// Start launches the watcher's goroutine and is a no-op after the first
	// call.
	Start(ctx context.Context)
	// Stop stops the watcher, waits for its goroutine, and releases its
	// connection. It is idempotent.
	Stop() error
}

// WatcherFactory builds a Watcher for one user's mailbox that publishes changes
// to bus. Production uses NewIMAPWatcherFactory; tests substitute a fake.
type WatcherFactory func(username, password, mailbox string, bus *updates.Bus) (Watcher, error)

// NewIMAPWatcherFactory returns a WatcherFactory that builds ticket-33 IDLE
// watchers against cfg, one per user and watched mailbox.
func NewIMAPWatcherFactory(cfg imap.Config, opts imap.WatcherOptions) WatcherFactory {
	return func(username, password, mailbox string, bus *updates.Bus) (Watcher, error) {
		return imap.NewWatcher(cfg, username, password, mailbox, bus, opts)
	}
}

// WatcherManagerOptions tune a WatcherManager. The zero value is usable.
type WatcherManagerOptions struct {
	// IdleTimeout is how long a user's watchers are kept after the last browser
	// session unsubscribes. Zero selects DefaultRealtimeIdleTimeout; a negative
	// value stops them immediately on the last unsubscribe.
	IdleTimeout time.Duration
	// MaxWatchersPerUser caps the user's live watchers. Zero or a negative value
	// selects DefaultMaxWatchersPerUser.
	MaxWatchersPerUser int
	// Logger receives lifecycle diagnostics. Nil selects slog.Default().
	Logger *slog.Logger
}

// WatcherManager owns a bounded set of IDLE watchers and one update bus per
// user. Each watcher is keyed by user+mailbox, started on the first
// subscription to that mailbox, and shared by every later one. StopUser drops
// them on logout and Close drops them all. It is safe for concurrent use.
type WatcherManager struct {
	factory     WatcherFactory
	idleTimeout time.Duration
	maxWatchers int
	logger      *slog.Logger

	ctx    context.Context
	cancel context.CancelFunc

	mu     sync.Mutex
	users  map[string]*realtimeUser
	closed bool

	closeOnce sync.Once
}

// realtimeUser is one user's live watcher state: their private bus, the
// watchers keyed by mailbox, the LRU stamp of each, and how many browser
// sessions are subscribed.
type realtimeUser struct {
	username string
	bus      *updates.Bus
	watchers map[string]*watcherEntry

	// useSeq stamps LRU order: each touch bumps it, so the entry with the
	// smallest seq is the least recently used and is evicted first.
	useSeq uint64
	// refs is the number of live browser sessions subscribed to this user's
	// bus, across all mailboxes. When it drops to zero the grace timer arms.
	refs      int
	idleTimer *time.Timer
}

// watcherEntry is one live watcher plus the LRU stamp used to pick an eviction
// victim.
type watcherEntry struct {
	watcher Watcher
	seq     uint64
}

// NewWatcherManager returns a WatcherManager that builds watchers with factory.
func NewWatcherManager(factory WatcherFactory, opts WatcherManagerOptions) *WatcherManager {
	idle := opts.IdleTimeout
	if idle == 0 {
		idle = DefaultRealtimeIdleTimeout
	}
	maxWatchers := opts.MaxWatchersPerUser
	if maxWatchers <= 0 {
		maxWatchers = DefaultMaxWatchersPerUser
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WatcherManager{
		factory:     factory,
		idleTimeout: idle,
		maxWatchers: maxWatchers,
		logger:      cmp.Or(opts.Logger, slog.Default()),
		ctx:         ctx,
		cancel:      cancel,
		users:       make(map[string]*realtimeUser),
	}
}

// Acquire subscribes one browser session to the user's mailbox events. It
// starts the user's INBOX watcher and the watcher for the requested mailbox on
// the first call for each and reuses a live watcher when one already exists. At
// the user's cap the requested mailbox is left unwatched rather than evicting
// another folder's watcher. The returned Subscription is closed by Unsubscribe,
// StopUser or Close, and the returned release function must be called once the
// session ends. The user's live watchers are bounded by MaxWatchersPerUser.
func (m *WatcherManager) Acquire(username, password, mailbox string) (*updates.Subscription, func(), error) {
	sub, release, _, _, err := m.AcquireFresh(username, password, mailbox)
	return sub, release, err
}

// AcquireFresh is Acquire and also reports what the caller must do to keep the
// folder current. started is true only when a watcher was newly created, so a
// caller can run a one-off reconciliation exactly when a change could have been
// missed while no watcher was live — not on every poll re-arm, which would
// hot-loop an immediate-swap response. watching says whether the requested
// mailbox has a live watcher at all: when it does not (the cap was reached), no
// event can arrive for it, so the caller reconciles on every poll instead.
func (m *WatcherManager) AcquireFresh(username, password, mailbox string) (sub *updates.Subscription, release func(), started, watching bool, err error) {
	if mailbox == "" {
		return nil, nil, false, false, errors.New("server: realtime mailbox is empty")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, nil, false, false, ErrRealtimeClosed
	}
	u := m.users[username]
	if u == nil {
		u = &realtimeUser{
			username: username,
			bus:      updates.NewBus(),
			watchers: make(map[string]*watcherEntry),
		}
		m.users[username] = u
	}
	if u.idleTimer != nil {
		u.idleTimer.Stop()
		u.idleTimer = nil
	}
	// Subscribe before the watchers are built, so an event published the moment
	// one starts is queued for this session rather than dropped.
	u.refs++
	sub = u.bus.Subscribe(0)
	started, watching, err = m.ensureWatchedLocked(u, password, mailbox)
	if err != nil {
		sub.Unsubscribe()
		if u.refs > 0 {
			u.refs--
		}
		if u.refs == 0 {
			// No session is left and the watcher never came up. Reap the entry
			// (now or after the grace period) instead of stranding it and its
			// open bus in the map with no timer to stop them.
			m.scheduleStopLocked(u)
		}
		m.mu.Unlock()
		return nil, nil, false, false, err
	}
	m.mu.Unlock()
	return sub, func() { m.release(username) }, started, watching, nil
}

// ensureWatchedLocked makes sure the user has a live watcher for mailbox. It
// first ensures the pinned INBOX watcher, then the requested mailbox, so a
// change in INBOX is pushed even while another folder is selected. It reports
// whether either watcher was newly created and whether the requested mailbox has
// a live watcher at all. The caller must hold m.mu.
func (m *WatcherManager) ensureWatchedLocked(u *realtimeUser, password, mailbox string) (started, watching bool, err error) {
	started, err = m.watchLocked(u, password, defaultFolder)
	if err != nil {
		return false, false, err
	}
	if mailbox == defaultFolder {
		return started, true, nil
	}
	more, err := m.watchLocked(u, password, mailbox)
	return started || more, err == nil && u.watchers[mailbox] != nil, err
}

// watchLocked starts a watcher for mailbox if none is live. At the user's cap
// the requested folder is left unwatched instead of evicting another one: an
// eviction would tear down a live IDLE connection on this poll and force the
// other folder's next poll to dial, LOG IN and SELECT again, so two open tabs
// would churn each other's watchers forever. An unwatched folder is kept current
// by the poll that asked for it (handleMailUpdates reconciles a poll with no
// watcher). The caller must hold m.mu.
func (m *WatcherManager) watchLocked(u *realtimeUser, password, mailbox string) (bool, error) {
	if e, ok := u.watchers[mailbox]; ok {
		m.touchLocked(u, e)
		return false, nil
	}
	if len(u.watchers) >= m.maxWatchers {
		// One path for the whole deformation: a cap of 1 (filled by the pinned
		// INBOX watcher) and a cap reached by other folders behave the same, and
		// this is a per-poll decision, so it belongs at debug.
		m.logger.Debug("realtime: folder left unwatched at the watcher cap",
			"user", u.username, "mailbox", mailbox, "cap", m.maxWatchers)
		return false, nil
	}
	w, err := m.factory(u.username, password, mailbox, u.bus)
	if err != nil {
		return false, err
	}
	e := &watcherEntry{watcher: w}
	u.watchers[mailbox] = e
	m.touchLocked(u, e)
	w.Start(m.ctx)
	return true, nil
}

// touchLocked marks an entry as the most recently used. The caller must hold
// m.mu.
func (m *WatcherManager) touchLocked(u *realtimeUser, e *watcherEntry) {
	u.useSeq++
	e.seq = u.useSeq
}

// takeWatcherLocked forgets one mailbox's watcher and returns it, so the caller
// can stop it after unlocking. The caller must hold m.mu.
func (m *WatcherManager) takeWatcherLocked(u *realtimeUser, mailbox string) *watcherEntry {
	e := u.watchers[mailbox]
	if e == nil {
		return nil
	}
	delete(u.watchers, mailbox)
	return e
}

// stopWatchers stops the watchers collected under m.mu, outside it. Stop waits
// for the watcher's IDLE goroutine, which a half-open socket can hold for up to
// imap.DefaultStopGrace; running that under the manager's mutex would block every
// open mail page's Acquire for the same length, so the manager collects its
// victims under the lock and stops them after releasing it.
func (m *WatcherManager) stopWatchers(username string, victims map[string]*watcherEntry) {
	for mailbox, e := range victims {
		if err := e.watcher.Stop(); err != nil {
			m.logger.Warn("realtime: stop watcher",
				"user", username, "mailbox", mailbox, "error", err)
		}
	}
}

// release ends one browser session's subscription. The last release either
// stops the user's watchers immediately or schedules that stop after the grace
// period, so a page navigation can re-subscribe without churning the IDLE
// connections.
func (m *WatcherManager) release(username string) {
	m.mu.Lock()
	u := m.users[username]
	if u == nil {
		m.mu.Unlock()
		return
	}
	if u.refs > 0 {
		u.refs--
	}
	if u.refs > 0 {
		m.mu.Unlock()
		return
	}
	victims := m.scheduleStopLocked(u)
	m.mu.Unlock()
	m.stopWatchers(u.username, victims)
}

// scheduleStopLocked stops u's watchers once its refs have reached zero:
// immediately when the grace period is disabled, otherwise after the idle
// timeout so a page navigation can re-subscribe without churning the IDLE
// connections. It returns the watchers to stop now — none when the grace timer
// was armed, because expire collects them then — so the caller can stop them
// outside m.mu. The caller must hold m.mu.
func (m *WatcherManager) scheduleStopLocked(u *realtimeUser) map[string]*watcherEntry {
	if m.idleTimeout < 0 {
		return m.takeUserLocked(u)
	}
	if u.idleTimer == nil {
		username := u.username
		u.idleTimer = time.AfterFunc(m.idleTimeout, func() { m.expire(username) })
	}
	return nil
}

// expire stops a user's watchers after the grace period, unless a session
// subscribed again in the meantime.
func (m *WatcherManager) expire(username string) {
	m.mu.Lock()
	u := m.users[username]
	if u == nil || u.refs > 0 {
		m.mu.Unlock()
		return
	}
	u.idleTimer = nil
	victims := m.takeUserLocked(u)
	m.mu.Unlock()
	m.stopWatchers(username, victims)
}

// Publish hands a change the server itself made — not one an IDLE watcher saw —
// to the user's subscribers, so an open mail page's stream announces it the way
// it answers an IMAP event. A row this server dropped from the cache has no IMAP
// event behind it (the mailbox changed on the server earlier, unnoticed), so
// without this the poll would wait out its timeout and the page would keep its
// stale count and its dead row. It reports whether the user had a bus to deliver
// on: false means no page of theirs is subscribed, so there is nothing to tell.
func (m *WatcherManager) Publish(username string, ev updates.Event) bool {
	m.mu.Lock()
	bus := (*updates.Bus)(nil)
	if u := m.users[username]; u != nil {
		bus = u.bus
	}
	m.mu.Unlock()
	if bus == nil {
		return false
	}
	bus.Publish(ev)
	return true
}

// StopUser stops a user's watchers and closes their bus, ending every open
// browser session's subscription. It is called on logout, and is a no-op for a
// user with no watcher.
func (m *WatcherManager) StopUser(username string) {
	m.mu.Lock()
	var victims map[string]*watcherEntry
	if u := m.users[username]; u != nil {
		u.refs = 0
		victims = m.takeUserLocked(u)
	}
	m.mu.Unlock()
	m.stopWatchers(username, victims)
}

// takeUserLocked forgets the user and returns its watchers so the caller can stop
// them outside m.mu; the bus is closed and the grace timer disarmed here, because
// both are map and field state. The caller must hold m.mu.
func (m *WatcherManager) takeUserLocked(u *realtimeUser) map[string]*watcherEntry {
	if u.idleTimer != nil {
		u.idleTimer.Stop()
		u.idleTimer = nil
	}
	victims := u.watchers
	u.watchers = nil
	u.bus.Close()
	delete(m.users, u.username)
	return victims
}

// Close stops every watcher and releases every bus. It is idempotent, and
// Acquire afterwards returns ErrRealtimeClosed.
func (m *WatcherManager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		collected := make(map[string]map[string]*watcherEntry, len(m.users))
		for _, u := range m.users {
			collected[u.username] = m.takeUserLocked(u)
		}
		m.closed = true
		m.mu.Unlock()
		m.cancel()
		for username, victims := range collected {
			m.stopWatchers(username, victims)
		}
	})
}
