package imap_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// fakeMailboxConn is a MailboxConn whose fetches are recorded so the pagination
// windows sync asks for can be asserted without a server, and whose incremental
// fetch is canned so each ladder branch can be driven.
type fakeMailboxConn struct {
	selectData *goimap.SelectData
	uids       []goimap.UID
	fetched    [][]goimap.UID

	// listUIDsErr makes ListUIDs fail, so a test can stop a cold sync between
	// the wipe and the first page.
	listUIDsErr error

	// changedSince records the mod-sequence each CONDSTORE fetch was bound by,
	// and changed is the canned response such a fetch returns.
	changedSince []uint64
	changed      []imap.FetchedMessage

	// degraded marks UIDs whose fetch reports a salvaged header block, so a test
	// can put an undecodable message in a page.
	degraded map[goimap.UID]string
}

func (f *fakeMailboxConn) Select(context.Context, string) (*goimap.SelectData, error) {
	return f.selectData, nil
}

func (f *fakeMailboxConn) ListUIDs(context.Context) ([]goimap.UID, error) {
	return f.uids, f.listUIDsErr
}

func (f *fakeMailboxConn) FetchListMetadata(uids []goimap.UID) ([]imap.FetchedMessage, error) {
	f.fetched = append(f.fetched, slices.Clone(uids))
	out := make([]imap.FetchedMessage, 0, len(uids))
	for _, uid := range uids {
		out = append(out, imap.FetchedMessage{
			UID:       uid,
			Envelope:  []byte(`{"subject":"m"}`),
			DecodeErr: f.degraded[uid],
		})
	}
	return out, nil
}

func (f *fakeMailboxConn) FetchChangedListMetadata(since uint64) ([]imap.FetchedMessage, error) {
	f.changedSince = append(f.changedSince, since)
	return f.changed, nil
}

// fakeEnvelopeWriter records the envelope rows written and the wipes sync ran.
type fakeEnvelopeWriter struct {
	records []imap.EnvelopeRecord
	wipes   int
	// calls is the shared cold-sync call log a test uses to assert the order of
	// the wipe against the index writes. Nil means no recording.
	calls *callLog
}

func (f *fakeEnvelopeWriter) Upsert(_ context.Context, record imap.EnvelopeRecord) error {
	f.records = append(f.records, record)
	return nil
}

// UpsertBatch appends a whole page's records in order, mirroring the
// one-transaction-per-page adapter.
func (f *fakeEnvelopeWriter) UpsertBatch(_ context.Context, records []imap.EnvelopeRecord) error {
	f.records = append(f.records, records...)
	return nil
}

func (f *fakeEnvelopeWriter) DeleteMailbox(_ context.Context, _ int64, _ string) (int64, error) {
	f.calls.record("wipe")
	f.wipes++
	f.records = nil
	return 0, nil
}

// Delete drops one message's row, the EnvelopeDeleter seam a delete and a move
// call. It is what makes the expunge reproduction's cache shrink like the real
// one: the row set the sync ladder writes back describes fewer messages.
func (f *fakeEnvelopeWriter) Delete(_ context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	f.records = slices.DeleteFunc(f.records, func(r imap.EnvelopeRecord) bool {
		return r.UserID == userID && r.Mailbox == mailbox && r.UIDValidity == uidValidity && r.UID == uid
	})
	return nil
}

// fakeIndexWriter records the last mailbox index written and serves a preset
// index to Get, so the ladder can be exercised branch by branch.
type fakeIndexWriter struct {
	state *imap.MailboxState
	// stored is what Get returns; nil means the mailbox has no index yet.
	stored *imap.MailboxState
	// calls is the shared cold-sync call log. Nil means no recording.
	calls *callLog
	// invalidated is every mailbox a caller invalidated, in call order.
	invalidated []string
}

func (f *fakeIndexWriter) Update(_ context.Context, state imap.MailboxState) error {
	if state.Syncing {
		f.calls.record("mark syncing")
	} else {
		f.calls.record("mark complete")
	}
	f.state = &state
	f.stored = &state
	return nil
}

// RecordExpunged subtracts n from the served row's count, the ExpungeRecorder
// seam a delete and a move call. It mirrors the production column's floor: the
// count cannot go below zero.
func (f *fakeIndexWriter) RecordExpunged(_ context.Context, _ int64, mailbox string, n uint32) error {
	if f.stored == nil || f.stored.Mailbox != mailbox {
		return nil
	}
	f.stored.Exists -= min(n, f.stored.Exists)
	f.state = f.stored
	return nil
}

// Invalidate drops the row Get serves, the MailboxIndex seam a move
// calls for its destination. It drops it only when the named mailbox is the one
// the fake serves, so invalidating a destination leaves the source's row alone,
// as the real repository does. A mailbox with no row is not an error.
func (f *fakeIndexWriter) Invalidate(_ context.Context, _ int64, mailbox string) error {
	f.invalidated = append(f.invalidated, mailbox)
	if f.stored != nil && f.stored.Mailbox == mailbox {
		f.stored = nil
	}
	return nil
}

// callLog records the order in which the sync fakes were called, so a test can
// assert that the folder is marked syncing before its rows are wiped. The zero
// value is usable, and a nil *callLog records nothing.
type callLog struct {
	mu    sync.Mutex
	calls []string
}

// record appends one call name. A nil log is a no-op, so a fake built without
// one behaves exactly as before.
func (l *callLog) record(call string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
}

// String renders the recorded order for a failure message.
func (l *callLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return fmt.Sprint(l.calls)
}

func (f *fakeIndexWriter) Get(_ context.Context, _ int64, _ string) (imap.MailboxState, error) {
	if f.stored == nil {
		return imap.MailboxState{}, imap.ErrNotIndexed
	}
	return *f.stored, nil
}

// TestSyncerPagesWithLookahead proves sync fetches pageSize+1 UIDs per page to
// detect the next page, writes every message once, and records the mailbox
// index. With 5 messages and page size 2 the windows are [u0..u2], [u2..u4] and
// [u4].
func TestSyncerPagesWithLookahead(t *testing.T) {
	uids := []goimap.UID{10, 9, 8, 7, 6}
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 5, HighestModSeq: 42},
		uids:       uids,
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 2)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if result.UIDValidity != 1000 || result.Exists != 5 || result.Cached != 5 {
		t.Errorf("result = %+v, want uidvalidity 1000, exists 5, cached 5", result)
	}

	wantFetches := [][]goimap.UID{{10, 9, 8}, {8, 7, 6}, {6}}
	if len(conn.fetched) != len(wantFetches) {
		t.Fatalf("fetch calls = %v, want %v", conn.fetched, wantFetches)
	}
	for i, want := range wantFetches {
		if !slices.Equal(conn.fetched[i], want) {
			t.Errorf("fetch %d = %v, want %v", i, conn.fetched[i], want)
		}
	}

	wantUIDs := []uint32{10, 9, 8, 7, 6}
	if len(env.records) != len(wantUIDs) {
		t.Fatalf("wrote %d records, want %d", len(env.records), len(wantUIDs))
	}
	for i, want := range wantUIDs {
		if env.records[i].UID != want {
			t.Errorf("record %d uid = %d, want %d", i, env.records[i].UID, want)
		}
		if env.records[i].UserID != 7 || env.records[i].Mailbox != "INBOX" || env.records[i].UIDValidity != 1000 {
			t.Errorf("record %d key = %+v, want user 7/INBOX/1000", i, env.records[i])
		}
	}

	if idx.state == nil {
		t.Fatal("mailbox index was not written")
	}
	want := imap.MailboxState{UserID: 7, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, HighestModSeq: 42, Exists: 5}
	if *idx.state != want {
		t.Errorf("index = %+v, want %+v", *idx.state, want)
	}
}

// TestSyncerDefaultsPageSize proves a non-positive page size falls back to the
// default and the whole mailbox still syncs in one window when it fits.
func TestSyncerDefaultsPageSize(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 5, NumMessages: 3},
		uids:       []goimap.UID{3, 2, 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	if _, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 1, "INBOX", 0); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(conn.fetched) != 1 || !slices.Equal(conn.fetched[0], []goimap.UID{3, 2, 1}) {
		t.Errorf("fetches = %v, want a single window of all uids", conn.fetched)
	}
	if len(env.records) != 3 {
		t.Errorf("wrote %d records, want 3", len(env.records))
	}
}

// TestSyncerEmptyMailbox proves a mailbox with no messages writes no envelopes
// but still records the index, so a later reconnect has a valid baseline.
func TestSyncerEmptyMailbox(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 9, UIDNext: 1, NumMessages: 0},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 2, "INBOX", 10)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Cached != 0 || len(env.records) != 0 {
		t.Errorf("cached %d records, want 0", result.Cached)
	}
	if idx.state == nil || idx.state.UIDValidity != 9 {
		t.Errorf("index = %+v, want uidvalidity 9 recorded", idx.state)
	}
}

// TestStartColdSyncWritesNewestPageOnly proves a progressive cold sync writes
// just the newest page and records the mailbox as syncing, so page 1 can paint
// while the older pages are still pending.
func TestStartColdSyncWritesNewestPageOnly(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 6, NumMessages: 5, HighestModSeq: 42},
		uids:       []goimap.UID{5, 4, 3, 2, 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	cs, err := imap.NewSyncer(env, idx).StartColdSync(t.Context(), conn, 7, "INBOX", 2, imap.BranchRebuild)
	if err != nil {
		t.Fatalf("StartColdSync: %v", err)
	}
	if cs.Done() {
		t.Fatal("Done = true, want false with three pages pending")
	}
	if cs.Cached() != 2 || cs.Exists() != 5 {
		t.Errorf("cached/exists = %d/%d, want 2/5", cs.Cached(), cs.Exists())
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1", env.wipes)
	}
	wantUIDs := []uint32{5, 4}
	if len(env.records) != len(wantUIDs) {
		t.Fatalf("wrote %d records, want %d (the newest page only)", len(env.records), len(wantUIDs))
	}
	for i, want := range wantUIDs {
		if env.records[i].UID != want {
			t.Errorf("record %d uid = %d, want %d", i, env.records[i].UID, want)
		}
	}
	if len(conn.fetched) != 1 || !slices.Equal(conn.fetched[0], []goimap.UID{5, 4, 3}) {
		t.Errorf("fetches = %v, want a single newest-page window [5 4 3]", conn.fetched)
	}
	if idx.state == nil || !idx.state.Syncing || idx.state.Exists != 5 || idx.state.UIDValidity != 1000 {
		t.Errorf("index = %+v, want syncing with uidvalidity 1000 and exists 5", idx.state)
	}
}

// TestFillColdSyncFillsOlderPagesNewestToOldest proves the background fill
// writes the remaining pages newest-first and clears the syncing marker on the
// last one.
func TestFillColdSyncFillsOlderPagesNewestToOldest(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 6, NumMessages: 5, HighestModSeq: 42},
		uids:       []goimap.UID{5, 4, 3, 2, 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)
	syncer := imap.NewSyncer(env, idx)

	cs, err := syncer.StartColdSync(t.Context(), conn, 7, "INBOX", 2, imap.BranchRebuild)
	if err != nil {
		t.Fatalf("StartColdSync: %v", err)
	}

	if n, done, err := syncer.FillColdSync(t.Context(), conn, cs); err != nil || done || n != 2 {
		t.Fatalf("FillColdSync 1 = (%d, %v, %v), want (2, false, nil)", n, done, err)
	}
	if !idx.state.Syncing {
		t.Error("index is no longer syncing mid-fill, want syncing until the last page")
	}
	if n, done, err := syncer.FillColdSync(t.Context(), conn, cs); err != nil || !done || n != 1 {
		t.Fatalf("FillColdSync 2 = (%d, %v, %v), want (1, true, nil)", n, done, err)
	}
	if !cs.Done() {
		t.Error("Done = false, want true after the last page")
	}
	if idx.state.Syncing {
		t.Error("index still syncing after the last page, want complete")
	}

	wantUIDs := []uint32{5, 4, 3, 2, 1}
	for i, want := range wantUIDs {
		if env.records[i].UID != want {
			t.Errorf("record %d uid = %d, want %d", i, env.records[i].UID, want)
		}
	}
	wantFetches := [][]goimap.UID{{5, 4, 3}, {3, 2, 1}, {1}}
	for i, want := range wantFetches {
		if !slices.Equal(conn.fetched[i], want) {
			t.Errorf("fetch %d = %v, want %v", i, conn.fetched[i], want)
		}
	}
}

// TestStartColdSyncSinglePageIsAlreadyDone proves a mailbox that fits one page
// is marked complete at once, so no worker is needed for it.
func TestStartColdSyncSinglePageIsAlreadyDone(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 3, NumMessages: 2, HighestModSeq: 9},
		uids:       []goimap.UID{2, 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	cs, err := imap.NewSyncer(env, idx).StartColdSync(t.Context(), conn, 7, "INBOX", 50, imap.BranchRebuild)
	if err != nil {
		t.Fatalf("StartColdSync: %v", err)
	}
	if !cs.Done() {
		t.Error("Done = false, want true when the whole mailbox fits one page")
	}
	if idx.state.Syncing {
		t.Error("index is syncing, want complete for a one-page mailbox")
	}
}

// TestStartColdSyncEmptyMailboxCompletes proves an empty mailbox still records
// a complete, non-syncing index so a later reconnect has a valid baseline.
func TestStartColdSyncEmptyMailboxCompletes(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 9, UIDNext: 1, NumMessages: 0},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	cs, err := imap.NewSyncer(env, idx).StartColdSync(t.Context(), conn, 2, "INBOX", 50, imap.BranchRebuild)
	if err != nil {
		t.Fatalf("StartColdSync: %v", err)
	}
	if !cs.Done() || idx.state.Syncing || idx.state.UIDValidity != 9 {
		t.Errorf("cs done = %v, index = %+v, want done with a complete uidvalidity 9 index", cs.Done(), idx.state)
	}
	if len(env.records) != 0 {
		t.Errorf("wrote %d records, want 0", len(env.records))
	}
}

// TestSyncerWritesEveryRowOfAPageWithOneDegradedMessage proves a message whose
// header block could not be decoded costs its own metadata and nothing more: the
// whole page is written, the sync returns nil, and the degraded row records the
// failure instead of looking like a message with no subject.
func TestSyncerWritesEveryRowOfAPageWithOneDegradedMessage(t *testing.T) {
	const decodeErr = "line 2 is not a header field"
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 4, NumMessages: 3, HighestModSeq: 42},
		uids:       []goimap.UID{3, 2, 1},
		degraded:   map[goimap.UID]string{2: decodeErr},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Cached != 3 || len(env.records) != 3 {
		t.Fatalf("cached %d records (wrote %d), want all 3 of the page", result.Cached, len(env.records))
	}
	for _, r := range env.records {
		if r.UID == 2 {
			if r.DecodeState != imap.DecodeStateDegraded {
				t.Errorf("degraded row state = %d, want %d", r.DecodeState, imap.DecodeStateDegraded)
			}
			if r.DecodeErr != decodeErr {
				t.Errorf("degraded row error = %q, want %q", r.DecodeErr, decodeErr)
			}
			if r.DecodeAttempts != 1 {
				t.Errorf("degraded row attempts = %d, want 1", r.DecodeAttempts)
			}
			continue
		}
		if r.DecodeState != 0 || r.DecodeErr != "" || r.DecodeAttempts != 0 {
			t.Errorf("uid %d carries decode bookkeeping %+v, want none for a readable message", r.UID, r)
		}
	}
	if idx.state == nil || idx.state.Syncing {
		t.Errorf("index = %+v, want a completed sync", idx.state)
	}
}

// TestSyncerPatchAdvancesModSeqPastADegradedMessage proves the incremental path
// is not stuck: a changed message that decodes badly is still written and the
// index's HIGHESTMODSEQ advances past it, so the next sync does not recompute
// the same CHANGEDSINCE window and fail on it forever.
func TestSyncerPatchAdvancesModSeqPastADegradedMessage(t *testing.T) {
	const decodeErr = "line 1 is a continuation with no field before it"
	prev := imap.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, HighestModSeq: 42, Exists: 2}
	idx := &fakeIndexWriter{stored: &prev}
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 12, NumMessages: 3, HighestModSeq: 50},
		changed: []imap.FetchedMessage{
			{UID: 11, Envelope: []byte(`{"subject":"new"}`), DecodeErr: decodeErr},
			{UID: 2, Envelope: []byte(`{"subject":"flagged"}`)},
		},
	}
	env := new(fakeEnvelopeWriter)

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 1, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchPatch {
		t.Fatalf("branch = %s, want patch", result.Branch)
	}
	if idx.state == nil {
		t.Fatal("patch did not update the mailbox index")
	}
	if idx.state.HighestModSeq != 50 {
		t.Errorf("HIGHESTMODSEQ = %d, want 50 so the next patch skips this window", idx.state.HighestModSeq)
	}
	if len(env.records) != 2 {
		t.Fatalf("wrote %d records, want both changed messages", len(env.records))
	}
	got := env.records[0]
	if got.UID != 11 || got.DecodeState != imap.DecodeStateDegraded || got.DecodeErr != decodeErr || got.DecodeAttempts != 1 {
		t.Errorf("degraded patch record = %+v, want uid 11 with the decode mark and %q", got, decodeErr)
	}
}

// TestStartColdSyncMarksSyncingBeforeWiping pins the order a rebuild commits its
// two cache writes in: the mailbox index says "syncing" before the rows are
// wiped, and the mark survives a failure between the two. Between a wipe and a
// mark the index describes a complete folder over zero rows; a failure there
// would leave the next open trusting a folder whose messages are gone.
func TestStartColdSyncMarksSyncingBeforeWiping(t *testing.T) {
	sel := &goimap.SelectData{UIDValidity: 1000, UIDNext: 3, NumMessages: 2, HighestModSeq: 9}

	t.Run("uid listing fails", func(t *testing.T) {
		log := new(callLog)
		env := &fakeEnvelopeWriter{calls: log}
		idx := &fakeIndexWriter{calls: log}
		conn := &fakeMailboxConn{selectData: sel, listUIDsErr: errors.New("uid search failed")}

		if _, err := imap.NewSyncer(env, idx).StartColdSync(t.Context(), conn, 7, "INBOX", 50, imap.BranchRebuild); err == nil {
			t.Fatal("StartColdSync = nil error, want the uid listing failure")
		}
		if got, want := log.String(), "[mark syncing wipe]"; got != want {
			t.Errorf("call order = %s, want %s (the mark must come first)", got, want)
		}
		if idx.state == nil || !idx.state.Syncing {
			t.Errorf("index = %+v, want it left syncing so the next request re-enters the progressive path", idx.state)
		}
		if env.wipes != 1 {
			t.Errorf("wipes = %d, want 1", env.wipes)
		}
	})

	t.Run("first page succeeds", func(t *testing.T) {
		log := new(callLog)
		env := &fakeEnvelopeWriter{calls: log}
		idx := &fakeIndexWriter{calls: log}
		conn := &fakeMailboxConn{selectData: sel, uids: []goimap.UID{2, 1}}

		cs, err := imap.NewSyncer(env, idx).StartColdSync(t.Context(), conn, 7, "INBOX", 50, imap.BranchRebuild)
		if err != nil {
			t.Fatalf("StartColdSync: %v", err)
		}
		if got, want := log.String(), "[mark syncing wipe mark complete]"; got != want {
			t.Errorf("call order = %s, want %s", got, want)
		}
		if !cs.Done() || idx.state == nil || idx.state.Syncing {
			t.Errorf("cold sync = (done=%v, index=%+v), want it completed", cs.Done(), idx.state)
		}
	})
}
