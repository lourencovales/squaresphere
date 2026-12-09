package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/updates"
)

// fakeWatcher is the Watcher seam stand-in: Start launches a goroutine that
// lives until Stop, so a test can prove the manager really stops the watcher
// and leaves no goroutine behind.
type fakeWatcher struct {
	mailbox string

	started atomic.Int32
	stopped atomic.Int32

	mu       sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
	stopOnce sync.Once

	// stopGate, when non-nil, holds Stop inside the call until the test closes
	// it, standing in for a watcher whose IDLE socket never answers DONE.
	// stopStarted, when non-nil, is closed once Stop is entered, so a test knows
	// the stop is genuinely in flight.
	stopGate    chan struct{}
	stopStarted chan struct{}
}

func (f *fakeWatcher) Start(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	f.mu.Lock()
	f.cancel = cancel
	f.done = make(chan struct{})
	f.mu.Unlock()
	f.started.Add(1)
	go func() {
		defer close(f.done)
		<-ctx.Done()
	}()
}

func (f *fakeWatcher) Stop() error {
	f.stopOnce.Do(func() {
		if f.stopStarted != nil {
			close(f.stopStarted)
		}
		f.mu.Lock()
		cancel, done := f.cancel, f.done
		f.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if f.stopGate != nil {
			<-f.stopGate
		}
		if done != nil {
			<-done
		}
		f.stopped.Add(1)
	})
	return nil
}

// closed reports whether the watcher's goroutine has exited, which proves Stop
// did not leak it.
func (f *fakeWatcher) closed() bool {
	f.mu.Lock()
	done := f.done
	f.mu.Unlock()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return true
	default:
		return false
	}
}

// fakeWatcherFactory records every watcher it builds, and optionally signals
// the bus to a test as soon as one is created.
type fakeWatcherFactory struct {
	err     error
	started chan *updates.Bus
	// stopGate and stopStarted are handed to every watcher the factory builds,
	// so a test can hold a Stop in flight.
	stopGate    chan struct{}
	stopStarted chan struct{}

	mu        sync.Mutex
	watchers  []*fakeWatcher
	mailboxes []string
	buses     []*updates.Bus
}

func (f *fakeWatcherFactory) new(_, _, mailbox string, bus *updates.Bus) (Watcher, error) {
	if f.err != nil {
		return nil, f.err
	}
	w := &fakeWatcher{mailbox: mailbox, stopGate: f.stopGate}
	f.mu.Lock()
	if len(f.watchers) == 0 {
		// Only the first watcher signals: a test that holds one Stop in flight
		// reads one channel, and a later watcher closing it again would panic.
		w.stopStarted = f.stopStarted
	}
	f.watchers = append(f.watchers, w)
	f.mailboxes = append(f.mailboxes, mailbox)
	f.buses = append(f.buses, bus)
	f.mu.Unlock()
	if f.started != nil {
		select {
		case f.started <- bus:
		default:
		}
	}
	return w, nil
}

func (f *fakeWatcherFactory) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.watchers)
}

func (f *fakeWatcherFactory) watcher(i int) *fakeWatcher {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.watchers[i]
}

func (f *fakeWatcherFactory) bus(i int) *updates.Bus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.buses[i]
}

// discardLogger keeps lifecycle diagnostics out of the test output.
func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// TestWatcherManagerSharesOneWatcherPerUserMailbox proves the first subscribe
// starts the user's watcher for that mailbox, a second subscribe to the same
// mailbox reuses it (one watcher, one bus), and both sessions receive the same
// published event.
func TestWatcherManagerSharesOneWatcherPerUserMailbox(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	sub1, rel1, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #1: %v", err)
	}
	sub2, rel2, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #2: %v", err)
	}
	if got := f.count(); got != 1 {
		t.Fatalf("watcher count = %d, want 1 (one per user+mailbox)", got)
	}

	f.bus(0).Publish(updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})
	for i, sub := range []*updates.Subscription{sub1, sub2} {
		select {
		case ev := <-sub.Events():
			if ev.Mailbox != "INBOX" || ev.Kind != updates.KindNew {
				t.Errorf("session %d event = %+v, want INBOX/new", i, ev)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("session %d never received the event", i)
		}
	}
	rel1()
	rel2()
}

// TestWatcherManagerStopsAfterLastSession proves the watcher outlives a single
// unsubscribe but is stopped, with no goroutine left behind, once the last
// session releases it.
func TestWatcherManagerStopsAfterLastSession(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire #1: %v", err)
	}
	_, rel2, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #2: %v", err)
	}
	w := f.watcher(0)

	rel2() // only one of two sessions released
	if got := w.stopped.Load(); got != 0 {
		t.Fatalf("watcher stopped after first release (stopped=%d), want still running", got)
	}
	// The first session is still subscribed; release it through the manager by
	// stopping the user, then assert proof via a second clean user.
	m.StopUser("alice")
	if got := w.stopped.Load(); got != 1 {
		t.Fatalf("watcher stopped = %d after StopUser, want 1", got)
	}
	if !w.closed() {
		t.Fatal("watcher goroutine still running after stop (leak)")
	}
}

// TestWatcherManagerReleasesStopsWatcher covers release-to-zero with no grace:
// the watcher stops as soon as the last session is gone.
func TestWatcherManagerReleasesStopsWatcher(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, rel, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	rel()
	w := f.watcher(0)
	if got := w.stopped.Load(); got != 1 {
		t.Fatalf("watcher stopped = %d, want 1", got)
	}
	if !w.closed() {
		t.Fatal("watcher goroutine still running after last release (leak)")
	}
}

// TestWatcherManagerKeepsSeparateWatcherPerMailbox proves a user watching two
// mailboxes gets one live watcher each, both publishing to the same bus, rather
// than a single watcher re-pointed at the most recent mailbox.
func TestWatcherManagerKeepsSeparateWatcherPerMailbox(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire INBOX: %v", err)
	}
	if _, _, err := m.Acquire("alice", "pw", "Sent"); err != nil {
		t.Fatalf("Acquire Sent: %v", err)
	}
	if got := f.count(); got != 2 {
		t.Fatalf("watcher count = %d, want 2 (one per watched mailbox)", got)
	}
	if f.mailboxes[0] != "INBOX" || f.mailboxes[1] != "Sent" {
		t.Fatalf("watched mailboxes = %q, want [INBOX Sent]", f.mailboxes)
	}
	for i := range f.count() {
		if got := f.watcher(i).stopped.Load(); got != 0 {
			t.Errorf("watcher %d stopped = %d while the mailbox is watched, want 0", i, got)
		}
	}
	if f.bus(0) != f.bus(1) {
		t.Fatal("watchers for one user do not share a bus; subscribers would be split")
	}
}

// TestWatcherManagerWatchesInboxWhenOtherFolderSelected proves the pinned INBOX
// watcher is started even when the browser only ever selects another folder, so
// a change in INBOX is pushed while that folder is open.
func TestWatcherManagerWatchesInboxWhenOtherFolderSelected(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", "Sent"); err != nil {
		t.Fatalf("Acquire Sent: %v", err)
	}
	if got := f.count(); got != 2 {
		t.Fatalf("watcher count = %d, want 2 (INBOX plus the selected folder)", got)
	}
	if f.mailboxes[0] != "INBOX" || f.mailboxes[1] != "Sent" {
		t.Fatalf("watched mailboxes = %q, want [INBOX Sent]", f.mailboxes)
	}
	if got := f.watcher(0).stopped.Load(); got != 0 {
		t.Fatalf("INBOX watcher stopped = %d while the session is open, want 0", got)
	}
}

// TestWatcherManagerLeavesAFolderPastTheCapUnwatched proves the cap bounds the
// live watchers without evicting: opening a third folder leaves it unwatched and
// keeps the pinned INBOX and the folder already open. It is the same degradation
// a cap of one already had, so there is one code path for "at the cap" — and no
// eviction to tear down another tab's IDLE connection.
func TestWatcherManagerLeavesAFolderPastTheCapUnwatched(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	for _, mailbox := range []string{"INBOX", "Sent", "Trash"} {
		if _, _, err := m.Acquire("alice", "pw", mailbox); err != nil {
			t.Fatalf("Acquire %s: %v", mailbox, err)
		}
	}
	if got := f.count(); got != 2 {
		t.Fatalf("watcher count = %d, want 2 (INBOX and Sent; Trash left unwatched)", got)
	}
	if got := liveWatchers(m, "alice"); got != 2 {
		t.Fatalf("live watchers = %d, want 2 (cap)", got)
	}
	for i, mailbox := range f.mailboxes {
		if got := f.watcher(i).stopped.Load(); got != 0 {
			t.Fatalf("%s watcher stopped = %d, want 0: at the cap nothing is torn down", mailbox, got)
		}
	}
	if got := f.mailboxes; !slices.Equal(got, []string{"INBOX", "Sent"}) {
		t.Fatalf("watched mailboxes = %q, want [INBOX Sent]", got)
	}
}

// TestWatcherManagerInboxSurvivesFolderSwitches proves INBOX stays live through
// folder switches: opening Sent fills the cap, Trash is left unwatched rather
// than displacing either, and the pinned INBOX watcher runs throughout.
func TestWatcherManagerInboxSurvivesFolderSwitches(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	inbox := watcherFor(t, m, "INBOX", func() {
		if _, _, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
			t.Fatalf("Acquire INBOX: %v", err)
		}
	})
	for _, mailbox := range []string{"Sent", "Trash", "Sent"} {
		if _, _, err := m.Acquire("alice", "pw", mailbox); err != nil {
			t.Fatalf("Acquire %s: %v", mailbox, err)
		}
		if got := inbox.stopped.Load(); got != 0 {
			t.Fatalf("INBOX watcher stopped = %d after switching to %s, want 0", got, mailbox)
		}
	}
	if got := liveWatchers(m, "alice"); got != 2 {
		t.Fatalf("live watchers = %d, want 2", got)
	}
}

// TestWatcherManagerCapBoundsConnectionsUnderManyFolders proves the live
// watcher count stays at the cap however many folders a user visits, so the
// user's IDLE connections stay inside the pool registry's budget.
func TestWatcherManagerCapBoundsConnectionsUnderManyFolders(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	for i := range 10 {
		mailbox := fmt.Sprintf("Folder%d", i)
		if _, _, err := m.Acquire("alice", "pw", mailbox); err != nil {
			t.Fatalf("Acquire %s: %v", mailbox, err)
		}
		if got := liveWatchers(m, "alice"); got > DefaultMaxWatchersPerUser {
			t.Fatalf("live watchers = %d after %s, want <= %d", got, mailbox, DefaultMaxWatchersPerUser)
		}
	}
}

// TestWatcherManagerCapOneLeavesRequestedFolderUnwatched covers the documented
// degradation when the cap is filled by the pinned INBOX watcher: with
// MaxWatchersPerUser 1 there is no non-INBOX victim to evict, so Acquire still
// succeeds, INBOX stays live, and the requested folder is left unwatched (it
// updates on the next fetch) rather than evicting INBOX.
func TestWatcherManagerCapOneLeavesRequestedFolderUnwatched(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{
		IdleTimeout:        -1,
		MaxWatchersPerUser: 1,
		Logger:             discardLogger(),
	})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", "Sent"); err != nil {
		t.Fatalf("Acquire Sent: %v, want success with the documented degradation", err)
	}
	if got := f.count(); got != 1 {
		t.Fatalf("watcher count = %d, want 1 (INBOX only; Sent left unwatched)", got)
	}
	if f.mailboxes[0] != "INBOX" {
		t.Fatalf("watched mailbox = %q, want INBOX", f.mailboxes[0])
	}
	if got := f.watcher(0).stopped.Load(); got != 0 {
		t.Fatalf("INBOX watcher stopped = %d, want 0 (pinned, kept live)", got)
	}
}

// watcherFor runs acquire and returns the watcher the manager built for
// mailbox, so a test can follow that one watcher across folder switches.
func watcherFor(t *testing.T, m *WatcherManager, mailbox string, acquire func()) *fakeWatcher {
	t.Helper()
	acquire()
	m.mu.Lock()
	entry := m.users["alice"].watchers[mailbox]
	m.mu.Unlock()
	if entry == nil {
		t.Fatalf("no live watcher for %q after Acquire", mailbox)
	}
	w, ok := entry.watcher.(*fakeWatcher)
	if !ok {
		t.Fatalf("watcher for %q is %T, want *fakeWatcher", mailbox, entry.watcher)
	}
	return w
}

// liveWatchers returns how many watchers the manager holds live for username.
func liveWatchers(m *WatcherManager, username string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u := m.users[username]; u != nil {
		return len(u.watchers)
	}
	return 0
}

// TestWatcherManagerStopUserClosesSubscriptions proves logout stops the watcher
// and closes every open session's channel, and that a later subscribe rebuilds
// the watcher.
func TestWatcherManagerStopUserClosesSubscriptions(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	sub, rel, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	m.StopUser("alice")

	if got := f.watcher(0).stopped.Load(); got != 1 {
		t.Fatalf("watcher stopped = %d after StopUser, want 1", got)
	}
	if _, ok := <-sub.Events(); ok {
		t.Fatal("subscription still open after StopUser")
	}
	rel() // must be idempotent and not panic after the bus closed

	if _, rel2, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire after StopUser: %v", err)
	} else {
		rel2()
	}
	if got := f.count(); got != 2 {
		t.Fatalf("watcher count = %d, want 2 (rebuilt after logout)", got)
	}
}

// TestWatcherManagerCloseStopsEveryWatcher proves shutdown releases every
// user's watcher and that Acquire afterwards is refused.
func TestWatcherManagerCloseStopsEveryWatcher(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})

	if _, _, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire alice: %v", err)
	}
	if _, _, err := m.Acquire("bob", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire bob: %v", err)
	}
	m.Close()

	for i := range f.count() {
		if got := f.watcher(i).stopped.Load(); got != 1 {
			t.Errorf("watcher %d stopped = %d, want 1", i, got)
		}
		if !f.watcher(i).closed() {
			t.Errorf("watcher %d goroutine still running (leak)", i)
		}
	}
	if _, _, err := m.Acquire("alice", "pw", "INBOX"); !errors.Is(err, ErrRealtimeClosed) {
		t.Fatalf("Acquire after Close error = %v, want ErrRealtimeClosed", err)
	}
	m.Close() // idempotent
}

// TestWatcherManagerFactoryErrorLeavesNoUser proves a failed watcher build
// leaves no half-created user behind.
func TestWatcherManagerFactoryErrorLeavesNoUser(t *testing.T) {
	f := &fakeWatcherFactory{err: errors.New("dial failed")}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", "INBOX"); err == nil {
		t.Fatal("Acquire succeeded despite a factory error")
	}
	m.mu.Lock()
	users := len(m.users)
	m.mu.Unlock()
	if users != 0 {
		t.Fatalf("users = %d after factory error, want 0", users)
	}
}

// TestWatcherManagerEmptyMailboxRejected proves an empty mailbox is refused
// before any watcher is built.
func TestWatcherManagerEmptyMailboxRejected(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, _, err := m.Acquire("alice", "pw", ""); err == nil {
		t.Fatal("Acquire with an empty mailbox succeeded")
	}
	if got := f.count(); got != 0 {
		t.Fatalf("watcher count = %d, want 0", got)
	}
}

// TestWatcherManagerFactoryErrorRearsIdleTimer covers the refs->0 failure path
// (review-34): a re-subscribe to a new mailbox stops the old watcher, the
// factory then fails, and no session is left. The entry must not be stranded in
// the map with an open bus and no timer, so the grace timer is re-armed.
func TestWatcherManagerFactoryErrorRearsIdleTimer(t *testing.T) {
	var calls atomic.Int32
	factory := func(_, _, mailbox string, _ *updates.Bus) (Watcher, error) {
		if calls.Add(1) == 1 {
			return &fakeWatcher{mailbox: mailbox}, nil
		}
		return nil, errors.New("dial failed")
	}
	m := NewWatcherManager(factory, WatcherManagerOptions{IdleTimeout: time.Hour, Logger: discardLogger()})
	t.Cleanup(m.Close)

	if _, rel, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire INBOX: %v", err)
	} else {
		rel() // arms the grace timer, keeping the entry in the map
	}

	if _, _, err := m.Acquire("alice", "pw", "Sent"); err == nil {
		t.Fatal("Acquire Sent succeeded despite a factory error")
	}

	m.mu.Lock()
	u := m.users["alice"]
	armed := u != nil && u.idleTimer != nil
	watcherNil := u != nil && u.watchers["INBOX"] == nil
	m.mu.Unlock()
	if u == nil {
		t.Fatal("user entry dropped on factory error; want it retained and scheduled")
	}
	if watcherNil {
		t.Error("INBOX watcher dropped after the other mailbox's factory failure")
	}
	if !armed {
		t.Fatal("idle timer not re-armed after factory error with refs==0; entry and bus stranded")
	}
}

// TestWatcherManagerIdleTimeoutRearmsOnResubscribe covers the timeout re-arm
// path (review-34): after the last session leaves, the grace timer is armed;
// re-subscribing before it fires cancels the pending stop and keeps the same
// watcher running.
func TestWatcherManagerIdleTimeoutRearmsOnResubscribe(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: 50 * time.Millisecond, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, rel1, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #1: %v", err)
	}
	rel1()

	_, rel2, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #2: %v", err)
	}
	defer rel2()

	if got := f.count(); got != 1 {
		t.Fatalf("watcher count = %d, want 1 (reused, not restarted)", got)
	}
	if got := f.watcher(0).stopped.Load(); got != 0 {
		t.Fatalf("watcher stopped = %d right after re-subscribe, want 0", got)
	}
	// Wait past the original grace window: the cancelled timer must not fire.
	time.Sleep(150 * time.Millisecond)
	if got := f.watcher(0).stopped.Load(); got != 0 {
		t.Fatalf("watcher stopped = %d despite the re-subscribe, want 0", got)
	}
	if !watcherRunning(m, f.watcher(0)) {
		t.Fatal("re-subscribed entry unarmed or watcher gone")
	}
}

// TestWatcherManagerIdleTimeoutExpiresWatcher covers the grace-period expire
// path (review-34): no re-subscribe, so the timer fires, the watcher stops, its
// goroutine exits, and the user entry is reaped.
func TestWatcherManagerIdleTimeoutExpiresWatcher(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: 20 * time.Millisecond, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, rel, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire: %v", err)
	}
	rel()

	deadline := time.Now().Add(2 * time.Second)
	for {
		m.mu.Lock()
		_, still := m.users["alice"]
		m.mu.Unlock()
		if f.watcher(0).stopped.Load() == 1 && !still {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher not reaped after grace period (stopped=%d, entry=%v)",
				f.watcher(0).stopped.Load(), still)
		}
		time.Sleep(time.Millisecond)
	}
	if !f.watcher(0).closed() {
		t.Fatal("watcher goroutine still running after grace-period expire (leak)")
	}
}

// TestWatcherManagerClientDisconnectKeepsWatcherForRemainingSession covers the
// client-disconnect path (review-34): when one of two sessions disconnects the
// watcher stays live and the remaining session still receives events; the last
// disconnect is what arms the grace timer rather than stopping the watcher.
func TestWatcherManagerClientDisconnectKeepsWatcherForRemainingSession(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: time.Hour, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, rel1, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #1: %v", err)
	}
	sub2, rel2, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire #2: %v", err)
	}
	w := f.watcher(0)

	rel1() // session 1 disconnects
	if got := w.stopped.Load(); got != 0 {
		t.Fatalf("watcher stopped = %d while a session remains, want 0", got)
	}
	f.bus(0).Publish(updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 1})
	select {
	case ev := <-sub2.Events():
		if ev.NumMessages != 1 {
			t.Errorf("remaining session event = %+v, want the published event", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("remaining session never received the event after the other disconnected")
	}

	rel2() // last session disconnects: grace timer armed, watcher not yet stopped
	if got := w.stopped.Load(); got != 0 {
		t.Fatalf("watcher stopped = %d immediately after last disconnect, want 0 (grace)", got)
	}
}

// TestWatcherManagerIsolatesUsers covers cross-user isolation (review-34): each
// user gets a private bus, so publishing on alice's bus never reaches bob's
// subscription.
func TestWatcherManagerIsolatesUsers(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	alice, relA, err := m.Acquire("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire alice: %v", err)
	}
	defer relA()
	bob, relB, err := m.Acquire("bob", "pw", "INBOX")
	if err != nil {
		t.Fatalf("Acquire bob: %v", err)
	}
	defer relB()

	if f.bus(0) == f.bus(1) {
		t.Fatal("users share one bus; isolation is impossible")
	}
	f.bus(0).Publish(updates.Event{Mailbox: "INBOX", Kind: updates.KindNew, NumMessages: 3})

	select {
	case ev := <-alice.Events():
		if ev.NumMessages != 3 {
			t.Errorf("alice event = %+v, want the published message count", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("alice never received her own event")
	}
	select {
	case ev := <-bob.Events():
		t.Fatalf("bob received alice's event: %+v", ev)
	case <-time.After(50 * time.Millisecond):
	}
}

// watcherRunning reports whether the manager still holds alice's INBOX entry
// with the given watcher and no pending stop timer.
func watcherRunning(m *WatcherManager, w *fakeWatcher) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users["alice"]
	return u != nil && u.watchers["INBOX"] != nil && u.watchers["INBOX"].watcher == w && u.idleTimer == nil
}

// TestAcquireFreshReportsStartedOnlyForNewWatchers proves the poll's reconcile
// gate: the first Acquire for a mailbox (re)starts a watcher and reports
// started=true, but a re-arm while the watcher is live reports false. Without
// that, an immediate-swap answer would re-arm into another reconcile and
// hot-loop.
func TestAcquireFreshReportsStartedOnlyForNewWatchers(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, rel, started, watching, err := m.AcquireFresh("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("first AcquireFresh: %v", err)
	}
	if !started {
		t.Error("first AcquireFresh started = false, want true (watcher created)")
	}
	if !watching {
		t.Error("first AcquireFresh watching = false, want true (INBOX watcher is live)")
	}
	_, _, started2, watching2, err := m.AcquireFresh("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("second AcquireFresh: %v", err)
	}
	if started2 {
		t.Error("second AcquireFresh started = true, want false (watcher already live)")
	}
	if !watching2 {
		t.Error("second AcquireFresh watching = false, want true (the live watcher is reused)")
	}
	rel()
}

// TestAcquireFreshReportsWatchingWhenTheWatcherIsCreated proves the second
// folder is reported live on the very poll that created its watcher. watching
// means "no event can arrive for this folder", and the fresh watcher is already
// running, so reporting false here would make the caller reconcile every poll
// for a folder it is in fact subscribed to.
func TestAcquireFreshReportsWatchingWhenTheWatcherIsCreated(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)

	_, relINBOX, _, _, err := m.AcquireFresh("alice", "pw", "INBOX")
	if err != nil {
		t.Fatalf("AcquireFresh INBOX: %v", err)
	}
	t.Cleanup(relINBOX)

	_, rel, started, watching, err := m.AcquireFresh("alice", "pw", "Archive")
	if err != nil {
		t.Fatalf("AcquireFresh Archive: %v", err)
	}
	defer rel()
	if !started {
		t.Error("Archive AcquireFresh started = false, want true (watcher created)")
	}
	if !watching {
		t.Error("Archive AcquireFresh watching = false, want true (the watcher it just created is live)")
	}
}

// TestWatcherManagerStopDoesNotHoldTheMutex proves a slow Stop cannot freeze the
// manager. Stop waits for the watcher's IDLE goroutine, and a half-open socket
// can hold that wait open; if the stop ran inside the manager's critical section,
// every Acquire from every open mail page would queue behind it and realtime
// would stop for the whole process.
func TestWatcherManagerStopDoesNotHoldTheMutex(t *testing.T) {
	gate := make(chan struct{})
	f := &fakeWatcherFactory{stopGate: gate, stopStarted: make(chan struct{})}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: -1, Logger: discardLogger()})
	t.Cleanup(m.Close)
	t.Cleanup(func() { close(gate) }) // runs first, so Close cannot block either

	// The subscription's release is deliberately not deferred: release takes the
	// manager's mutex, which is the mutex this test is about.
	if _, _, err := m.Acquire("alice", "pw", "INBOX"); err != nil {
		t.Fatalf("Acquire: %v", err)
	}

	stopped := make(chan struct{})
	go func() {
		m.StopUser("alice")
		close(stopped)
	}()
	select {
	case <-f.watcher(0).stopStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("StopUser never reached the watcher's Stop")
	}

	acquired := make(chan error, 1)
	go func() {
		_, rel, _, _, err := m.AcquireFresh("alice", "pw", "INBOX")
		acquired <- err
		// Released after the result is reported: the release stops the fresh
		// watcher, which is held on the same gate as the stop under test.
		if rel != nil {
			rel()
		}
	}()
	select {
	case err := <-acquired:
		if err != nil {
			t.Fatalf("AcquireFresh: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AcquireFresh did not complete while a watcher's Stop was in flight: the manager holds its mutex across Stop")
	}
}

// TestWatcherManagerDoesNotChurnWatchersAcrossAlternatingAcquires reproduces the
// churn the ticket reports. Two mail tabs on different folders each re-arm their
// poll every 25 seconds; the idle grace is longer than that, so a watcher is
// meant to survive between re-arms. At HEAD the cap plus the LRU eviction means
// every poll of the other folder tears this one's IDLE connection down: twenty
// polls cost twenty dial+LOGIN+SELECT round trips, from one idle browser.
//
// The count is a creation count, not an observation of a mail server — the
// 25-second cadence is read from the code, not captured.
func TestWatcherManagerDoesNotChurnWatchersAcrossAlternatingAcquires(t *testing.T) {
	f := &fakeWatcherFactory{}
	m := NewWatcherManager(f.new, WatcherManagerOptions{IdleTimeout: time.Minute, Logger: discardLogger()})
	t.Cleanup(m.Close)

	const polls = 20
	for i := range polls {
		mailbox := "Archive"
		if i%2 == 1 {
			mailbox = "Sent"
		}
		_, release, _, _, err := m.AcquireFresh("alice", "pw", mailbox)
		if err != nil {
			t.Fatalf("AcquireFresh %s: %v", mailbox, err)
		}
		release()
	}

	if got := f.count(); got > DefaultMaxWatchersPerUser {
		t.Fatalf("watchers created = %d across %d polls, want at most the cap %d: a poll must not tear down the other folder's IDLE connection",
			got, polls, DefaultMaxWatchersPerUser)
	}
}
