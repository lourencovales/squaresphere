package server

import (
	"context"
	"sync/atomic"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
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

// fakeFolderSyncer is the folderSyncer seam. Its hooks let a test observe how
// SyncFolder drives the progressive cold sync: the context the background fill
// receives and how many begins/fills run.
type fakeFolderSyncer struct {
	startColdSync func(ctx context.Context) (*imap.ColdSync, error)
	fillColdSync  func(ctx context.Context) (int, bool, error)
}

// Sync is the incremental path; the store-level tests exercise the cold path.
func (f *fakeFolderSyncer) Sync(context.Context, imap.MailboxConn, int64, string, int) (imap.SyncResult, error) {
	return imap.SyncResult{}, nil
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
	go func() { syncDone <- store.SyncFolder(reqCtx, coldQuery()) }()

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

	if err := store.SyncFolder(t.Context(), q); err != nil {
		t.Fatalf("first SyncFolder: %v", err)
	}
	<-fillStarted

	if err := store.SyncFolder(t.Context(), q); err != nil {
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
