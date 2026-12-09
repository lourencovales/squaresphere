package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeLease stands in for an *imap.Lease in the store-level tests. The embedded
// *imap.Conn is nil: the fake syncer never touches the connection, so its
// promoted methods exist only to make *fakeLease satisfy mailboxLease. Release
// is overridden so it does not dereference the nil connection.
type fakeLease struct {
	*imap.Conn
	released atomic.Bool
}

// Release records that the store returned the connection, as *imap.Lease does.
func (l *fakeLease) Release() { l.released.Store(true) }

// fakeAcquirer is the leaseAcquirer seam: it hands the store a prebuilt lease
// without a registry or a live server.
type fakeAcquirer struct{ lease mailboxLease }

// Acquire returns the prebuilt lease, ignoring the request context so the test
// observes how the store uses that context, not how the acquirer reacts to it.
func (a fakeAcquirer) Acquire(context.Context, string, string) (mailboxLease, error) {
	return a.lease, nil
}

// fakeIndex is the mailboxIndex seam. state and err let a test make the folder
// look cold (cache.ErrNotFound) or complete.
type fakeIndex struct {
	state cache.MailboxState
	err   error
}

// Get returns the configured sync state, mapping a cold folder to ErrNotFound.
func (f fakeIndex) Get(context.Context, int64, string) (cache.MailboxState, error) {
	return f.state, f.err
}

// Update is the syncer's bookkeeping write; the store-level tests do not assert
// on it.
func (f fakeIndex) Update(context.Context, cache.MailboxState) error { return nil }

// Invalidate is the move flow's write; the store-level tests do not move.
func (f fakeIndex) Invalidate(context.Context, int64, string) error { return nil }

// RecordExpunged is the delete and move flow's count adjustment; the
// store-level tests do not expunge.
func (f fakeIndex) RecordExpunged(context.Context, int64, string, uint32) error { return nil }

// fakeFolderSyncer is the folderSyncer seam. Its hooks let a test observe how
// SyncFolder drives the progressive cold sync: the context the background fill
// receives and how many begins/fills run.
type fakeFolderSyncer struct {
	startColdSync func(ctx context.Context) (*imap.ColdSync, error)
	fillColdSync  func(ctx context.Context) (int, bool, error)
	// planResult is the ladder verdict the store routes on, and syncResult what
	// the execute half reports, so a test can drive the store's changed flag and
	// its handoff through each branch.
	planResult imap.SyncPlan
	syncResult imap.SyncResult
	// executes counts the branches carried out inside the request; a test
	// asserts it stays zero for a rebuild or a wipe. The background fill runs on
	// its own goroutine, so the count is atomic.
	executes atomic.Int32
}

// Plan is the ladder verdict, which the store routes on.
func (f *fakeFolderSyncer) Plan(context.Context, imap.MailboxConn, int64, string) (imap.SyncPlan, error) {
	return f.planResult, nil
}

// Execute is the branch the store decided it could finish inside the request.
func (f *fakeFolderSyncer) Execute(context.Context, imap.MailboxConn, int64, string, int, imap.SyncPlan) (imap.SyncResult, error) {
	f.executes.Add(1)
	return f.syncResult, nil
}

// StartColdSync runs the begin hook, which writes page 1 in production.
func (f *fakeFolderSyncer) StartColdSync(ctx context.Context, _ imap.MailboxConn, _ int64, _ string, _ int, _ imap.SyncBranch) (*imap.ColdSync, error) {
	return f.startColdSync(ctx)
}

// FillColdSync runs the fill hook, which writes the older pages in production.
func (f *fakeFolderSyncer) FillColdSync(ctx context.Context, _ imap.MailboxConn, _ *imap.ColdSync) (int, bool, error) {
	return f.fillColdSync(ctx)
}

// coldStore builds a CachedMessageStore wired to the fakes with a cold mailbox
// index, so SyncFolder takes the progressive cold path without a live server.
func coldStore(syncer folderSyncer) *CachedMessageStore {
	return &CachedMessageStore{
		leases: fakeAcquirer{lease: &fakeLease{}},
		index:  fakeIndex{err: cache.ErrNotFound},
		flight: newSingleFlight(),
		syncer: syncer,
	}
}

// coldQuery is a first-page request for a folder the fake index reports cold.
func coldQuery() MessageQuery {
	return MessageQuery{
		UserID:   7,
		Username: "test1@example.test",
		Password: "s3cret",
		Mailbox:  "INBOX",
		Page:     1,
		PageSize: 50,
	}
}

// TestCachedMessageStoreBackgroundFillSurvivesRequestCancel proves the
// background fill runs on a context detached from the request: the request
// context is cancelled after the cold sync starts, yet the fill still sees a
// live, bounded context. It is the store-level guard against a regression from
// context.WithoutCancel back to the raw request context, which would cancel the
// fill the moment the response that started it finished.
func TestCachedMessageStoreBackgroundFillSurvivesRequestCancel(t *testing.T) {
	reqCtx, cancel := context.WithCancel(t.Context())
	defer cancel()

	beginStarted := make(chan struct{})
	releaseBegin := make(chan struct{})
	fillStarted := make(chan struct{})
	type fillObservation struct {
		err      error
		deadline bool
	}
	fillResult := make(chan fillObservation, 1)

	syncer := &fakeFolderSyncer{
		startColdSync: func(context.Context) (*imap.ColdSync, error) {
			close(beginStarted)
			<-releaseBegin
			return &imap.ColdSync{}, nil
		},
		fillColdSync: func(ctx context.Context) (int, bool, error) {
			_, deadline := ctx.Deadline()
			fillResult <- fillObservation{err: ctx.Err(), deadline: deadline}
			close(fillStarted)
			return 0, true, nil
		},
	}
	store := coldStore(syncer)

	syncDone := make(chan error, 1)
	go func() { _, err := store.SyncFolder(reqCtx, coldQuery()); syncDone <- err }()

	<-beginStarted
	// Cancel the request while the cold sync is in progress and before the
	// detached fill begins: a fill tied to the request would observe it.
	cancel()
	close(releaseBegin)
	if err := <-syncDone; err != nil {
		t.Fatalf("SyncFolder: %v", err)
	}
	<-fillStarted

	got := <-fillResult
	if got.err != nil {
		t.Errorf("background fill context is cancelled (%v); it must be detached from the request", got.err)
	}
	if !got.deadline {
		t.Error("background fill context has no deadline; backgroundSyncTimeout must bound it")
	}
}

// TestCachedMessageStoreColdSyncSharedAcrossConcurrentCalls proves the
// store-level single flight: while one cold sync's background fill is still
// running, a second request for the same folder joins it instead of starting
// another begin and another fill.
func TestCachedMessageStoreColdSyncSharedAcrossConcurrentCalls(t *testing.T) {
	fillStarted := make(chan struct{})
	releaseFill := make(chan struct{})
	firstFillDone := make(chan struct{})

	var begins, fills atomic.Int32
	syncer := &fakeFolderSyncer{
		startColdSync: func(context.Context) (*imap.ColdSync, error) {
			begins.Add(1)
			return &imap.ColdSync{}, nil
		},
		fillColdSync: func(context.Context) (int, bool, error) {
			if fills.Add(1) == 1 {
				close(fillStarted)
				defer close(firstFillDone)
			}
			// Block so the run stays in flight while the second call arrives.
			<-releaseFill
			return 0, true, nil
		},
	}
	store := coldStore(syncer)
	q := coldQuery()

	if _, err := store.SyncFolder(t.Context(), q); err != nil {
		t.Fatalf("first SyncFolder: %v", err)
	}
	<-fillStarted

	if _, err := store.SyncFolder(t.Context(), q); err != nil {
		t.Fatalf("second SyncFolder: %v", err)
	}
	if got := begins.Load(); got != 1 {
		t.Errorf("begin ran %d times, want 1 shared across both calls", got)
	}
	if got := fills.Load(); got != 1 {
		t.Errorf("fill ran %d times, want 1 shared across both calls", got)
	}

	close(releaseFill)
	<-firstFillDone
	if got := fills.Load(); got != 1 {
		t.Errorf("fill ran %d times after release, want exactly 1 (no double fill)", got)
	}
}

// TestCachedMessageStoreIncrementalSyncReportsChange proves the warm path's
// boolean tracks the validation ladder: only a branch that finished inside the
// request and was not valid changed the cache, so a realtime poll arming knows
// whether a re-read is worthwhile. A rebuild reports no change because it is
// handed to the progressive path unfinished.
func TestCachedMessageStoreIncrementalSyncReportsChange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		branch    imap.SyncBranch
		want      bool
		wantInReq bool
	}{
		{"valid", imap.BranchValid, false, true},
		{"patch", imap.BranchPatch, true, true},
		{"rebuild", imap.BranchRebuild, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			syncer := &fakeFolderSyncer{
				planResult:    imap.SyncPlan{Branch: tc.branch},
				syncResult:    imap.SyncResult{Branch: tc.branch},
				startColdSync: func(context.Context) (*imap.ColdSync, error) { return &imap.ColdSync{}, nil },
				fillColdSync:  func(context.Context) (int, bool, error) { return 0, true, nil },
			}
			store := &CachedMessageStore{
				leases: fakeAcquirer{lease: &fakeLease{}},
				index:  fakeIndex{state: cache.MailboxState{UIDValidity: 1, Exists: 3}},
				flight: newSingleFlight(),
				syncer: syncer,
			}
			changed, err := store.SyncFolder(t.Context(), coldQuery())
			if err != nil {
				t.Fatalf("SyncFolder: %v", err)
			}
			if changed != tc.want {
				t.Errorf("branch %s: changed = %v, want %v", tc.branch, changed, tc.want)
			}
			if got := syncer.executes.Load() > 0; got != tc.wantInReq {
				t.Errorf("branch %s: executed on the request = %v, want %v", tc.branch, got, tc.wantInReq)
			}
		})
	}
}

// TestCachedMessageStoreColdSyncReportsNoChange proves a cold or still-filling
// folder reports changed=false. The poll re-arms on load, so an arm that
// reported a change for cold-sync progress would answer with a swap, re-arm
// immediately, and hot-loop until the background fill finished.
func TestCachedMessageStoreColdSyncReportsNoChange(t *testing.T) {
	syncer := &fakeFolderSyncer{
		startColdSync: func(context.Context) (*imap.ColdSync, error) { return &imap.ColdSync{}, nil },
		fillColdSync:  func(context.Context) (int, bool, error) { return 0, true, nil },
	}
	store := coldStore(syncer)

	changed, err := store.SyncFolder(t.Context(), coldQuery())
	if err != nil {
		t.Fatalf("SyncFolder: %v", err)
	}
	if changed {
		t.Error("cold sync reported changed=true; a still-filling folder would hot-loop the poll")
	}
}

// updateRecorder is the mailboxIndex seam with a record of every write, so a test
// can prove the store left a folder's index alone.
type updateRecorder struct {
	fakeIndex
	updates []cache.MailboxState
}

// Update records the state the store asked for.
func (r *updateRecorder) Update(_ context.Context, s cache.MailboxState) error {
	r.updates = append(r.updates, s)
	return nil
}

// failingAcquirer is the leaseAcquirer seam with no connection to hand out, so a
// test can drive the background fill's acquire failure.
type failingAcquirer struct{ err error }

// Acquire fails with the configured error.
func (a failingAcquirer) Acquire(context.Context, string, string) (mailboxLease, error) {
	return nil, a.err
}

// TestCachedMessageStoreLogsBackgroundFillFailure proves the background fill's
// failures are no longer silent (ticket 11): a failing FillColdSync is one error
// line naming the account and folder, the fill stops instead of retrying the same
// page in a tight loop, and the mailbox index is left marked syncing so the next
// list request restarts it. Before the fix both exits returned without a line, so
// a folder truncated at page 1 read exactly like a folder with no older mail.
func TestCachedMessageStoreLogsBackgroundFillFailure(t *testing.T) {
	t.Run("fill fails", func(t *testing.T) {
		var logs bytes.Buffer
		var fills atomic.Int32
		syncer := &fakeFolderSyncer{
			fillColdSync: func(context.Context) (int, bool, error) {
				fills.Add(1)
				return 0, false, errors.New("imap: sync \"INBOX\": fetch uids 50..1: broken connection")
			},
		}
		idx := &updateRecorder{fakeIndex: fakeIndex{err: cache.ErrNotFound}}
		store := &CachedMessageStore{
			leases: fakeAcquirer{lease: &fakeLease{}},
			index:  idx,
			flight: newSingleFlight(),
			syncer: syncer,
			log:    slog.New(slog.NewTextHandler(&logs, nil)),
		}

		store.fillColdSync(t.Context(), coldQuery(), &imap.ColdSync{})

		got := logs.String()
		if !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "background folder fill failed") {
			t.Errorf("logged %q, want one ERROR line for the failed fill", got)
		}
		if !strings.Contains(got, "mailbox=INBOX") || !strings.Contains(got, "user_id=7") {
			t.Errorf("logged %q, want the account and folder named", got)
		}
		if n := fills.Load(); n != 1 {
			t.Errorf("fill ran %d times after failing, want 1 (a failure must not retry in place)", n)
		}
		if len(idx.updates) != 0 {
			t.Errorf("the store wrote the mailbox index %+v; a failed fill must leave the folder syncing", idx.updates)
		}
	})

	t.Run("lease fails", func(t *testing.T) {
		var logs bytes.Buffer
		store := &CachedMessageStore{
			leases: failingAcquirer{err: errors.New("imap: pool exhausted")},
			index:  &updateRecorder{fakeIndex: fakeIndex{err: cache.ErrNotFound}},
			flight: newSingleFlight(),
			syncer: &fakeFolderSyncer{},
			log:    slog.New(slog.NewTextHandler(&logs, nil)),
		}

		store.fillColdSync(t.Context(), coldQuery(), &imap.ColdSync{})

		got := logs.String()
		if !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "could not acquire a connection") {
			t.Errorf("logged %q, want one ERROR line for the failed lease", got)
		}
	})
}
