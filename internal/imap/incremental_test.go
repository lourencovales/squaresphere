package imap_test

import (
	"slices"
	"testing"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// syncedIndex is the mailbox_index a prior sync recorded for the ladder tests:
// UIDVALIDITY 1000, 5 messages, UIDNEXT 11, HIGHESTMODSEQ 42.
func syncedIndex() imap.MailboxState {
	return imap.MailboxState{
		UserID:        7,
		Mailbox:       "INBOX",
		UIDValidity:   1000,
		UIDNext:       11,
		HighestModSeq: 42,
		Exists:        5,
	}
}

// TestSyncFirstSyncRebuilds proves a mailbox with no index row is a cold
// rebuild: the cache is defensively wiped and every message is fetched.
func TestSyncFirstSyncRebuilds(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 3, NumMessages: 2, HighestModSeq: 9},
		uids:       []goimap.UID{2, 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := new(fakeIndexWriter) // stored == nil: no index yet

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild {
		t.Errorf("branch = %v, want rebuild", result.Branch)
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1 (a rebuild clears rows even without an index row)", env.wipes)
	}
	if len(env.records) != 2 {
		t.Errorf("wrote %d records, want 2", len(env.records))
	}
	if len(conn.changedSince) != 0 {
		t.Errorf("CONDSTORE fetches = %v, want none on a cold sync", conn.changedSince)
	}
}

// TestSyncRebuildWipesRowsLeftByCrashedSync proves a rebuild with no index row
// still clears the cache, so rows a prior cold sync left behind when it crashed
// before recording its index row cannot survive a shrink.
func TestSyncRebuildWipesRowsLeftByCrashedSync(t *testing.T) {
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 3, NumMessages: 2, HighestModSeq: 9},
		uids:       []goimap.UID{2, 1},
	}
	env := &fakeEnvelopeWriter{records: []imap.EnvelopeRecord{{UID: 99}, {UID: 98}, {UID: 97}}}
	idx := new(fakeIndexWriter) // no index row: the prior sync crashed before recording it

	if _, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1 so stale rows from the crashed sync are cleared", env.wipes)
	}
	wantUIDs := []uint32{2, 1}
	if len(env.records) != len(wantUIDs) {
		t.Fatalf("records = %+v, want just the %d fresh rows", env.records, len(wantUIDs))
	}
	for i, want := range wantUIDs {
		if env.records[i].UID != want {
			t.Errorf("record %d uid = %d, want %d", i, env.records[i].UID, want)
		}
	}
}

// TestSyncValidBranchSkipsFetch proves an unchanged HIGHESTMODSEQ leaves the
// cache alone: no fetch is issued and no row is written.
func TestSyncValidBranchSkipsFetch(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 5, HighestModSeq: 42},
		uids:       []goimap.UID{10, 9, 8, 7, 6},
		changed:    []imap.FetchedMessage{{UID: 10}},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchValid || result.Rung != imap.RungHighestModSeq {
		t.Errorf("branch = %v (rung %s), want valid (rung %s)", result.Branch, result.Rung, imap.RungHighestModSeq)
	}
	if result.Cached != 0 || len(env.records) != 0 {
		t.Errorf("cached %d rows, want 0 on the valid branch", result.Cached)
	}
	if len(conn.fetched) != 0 || len(conn.changedSince) != 0 {
		t.Errorf("fetches = %v / %v, want none on the valid branch", conn.fetched, conn.changedSince)
	}
	if env.wipes != 0 {
		t.Errorf("wipes = %d, want 0", env.wipes)
	}
	if idx.state == nil || idx.state.HighestModSeq != 42 {
		t.Errorf("index = %+v, want refreshed with the unchanged state", idx.state)
	}
}

// TestSyncPatchBranchAppends proves appended messages are patched through a
// CHANGEDSINCE fetch bound by the cached HIGHESTMODSEQ, not a full re-fetch.
func TestSyncPatchBranchAppends(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 13, NumMessages: 7, HighestModSeq: 50},
		uids:       []goimap.UID{12, 11, 10, 9, 8, 7, 6},
		changed: []imap.FetchedMessage{
			{UID: 11, Envelope: []byte(`{"subject":"new 1"}`)},
			{UID: 12, Flags: imap.FlagSeen, Envelope: []byte(`{"subject":"new 2"}`)},
		},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchPatch {
		t.Fatalf("branch = %v, want patch", result.Branch)
	}
	if result.Cached != 2 || len(env.records) != 2 {
		t.Fatalf("cached %d rows, want just the 2 appended", result.Cached)
	}
	if len(conn.fetched) != 0 {
		t.Errorf("full fetches = %v, want none on the patch branch", conn.fetched)
	}
	if !slices.Equal(conn.changedSince, []uint64{42}) {
		t.Errorf("CONDSTORE fetches = %v, want one bound at 42", conn.changedSince)
	}
	if env.wipes != 0 {
		t.Errorf("wipes = %d, want 0", env.wipes)
	}
	wantUIDs := []uint32{11, 12}
	for i, want := range wantUIDs {
		if env.records[i].UID != want || env.records[i].UIDValidity != 1000 {
			t.Errorf("record %d = %+v, want uid %d under uidvalidity 1000", i, env.records[i], want)
		}
	}
	if idx.state == nil || idx.state.UIDNext != 13 || idx.state.Exists != 7 || idx.state.HighestModSeq != 50 {
		t.Errorf("index = %+v, want uidnext 13, exists 7, highestmodseq 50", idx.state)
	}
}

// TestSyncPatchBranchFlagOnlyChange proves a changed flag with no new messages
// still patches: the count and UIDNEXT are unchanged, so the ladder treats it as
// append-only and fetches the changed message through CHANGEDSINCE.
func TestSyncPatchBranchFlagOnlyChange(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 5, HighestModSeq: 45},
		changed: []imap.FetchedMessage{
			{UID: 8, Flags: imap.FlagFlagged | imap.FlagSeen, ModSeq: 45, Envelope: []byte(`{"subject":"m"}`)},
		},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchPatch {
		t.Fatalf("branch = %v, want patch", result.Branch)
	}
	if !slices.Equal(conn.changedSince, []uint64{42}) {
		t.Errorf("CONDSTORE fetches = %v, want one bound at 42", conn.changedSince)
	}
	if len(env.records) != 1 || env.records[0].UID != 8 {
		t.Fatalf("records = %+v, want just uid 8", env.records)
	}
	if env.records[0].Flags&imap.FlagFlagged == 0 {
		t.Errorf("flags = %d, want \\Flagged reflected", env.records[0].Flags)
	}
}

// TestSyncRebuildBranchWhenExpunged proves a shrinking message count (a
// possible expunge) forces a rebuild: the cache is wiped and the mailbox is
// re-listed, since the delta cannot account for a deletion.
func TestSyncRebuildBranchWhenExpunged(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 4, HighestModSeq: 50},
		uids:       []goimap.UID{10, 9, 8, 7},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild || result.Rung != imap.RungFallthrough {
		t.Fatalf("branch = %v (rung %s), want rebuild (rung %s): an expunge the app did not perform leaves nothing to patch",
			result.Branch, result.Rung, imap.RungFallthrough)
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1 (a rebuild clears stale rows)", env.wipes)
	}
	if len(conn.changedSince) != 0 {
		t.Errorf("CONDSTORE fetches = %v, want none on a rebuild", conn.changedSince)
	}
	if len(env.records) != 4 {
		t.Errorf("wrote %d records, want the 4 surviving messages", len(env.records))
	}
}

// TestSyncRebuildsWithoutModSeqTracking proves a cache written before CONDSTORE
// tracking (HIGHESTMODSEQ 0) cannot patch: even with matching counts the ladder
// rebuilds rather than issuing a CHANGEDSINCE 0 that would fetch everything.
func TestSyncRebuildsWithoutModSeqTracking(t *testing.T) {
	prev := syncedIndex()
	prev.HighestModSeq = 0
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 5, HighestModSeq: 7},
		uids:       []goimap.UID{10, 9, 8, 7, 6},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild {
		t.Errorf("branch = %v, want rebuild", result.Branch)
	}
	if len(conn.changedSince) != 0 {
		t.Errorf("CONDSTORE fetches = %v, want none", conn.changedSince)
	}
}

// TestSyncRebuildsWhenSelectHasNoModSeq proves a NOMODSEQ server cannot take the
// patch branch: the fresh SELECT reports HIGHESTMODSEQ 0 even though the cached
// value is non-zero, so the ladder rebuilds rather than issuing CHANGEDSINCE
// against a server that cannot answer it.
func TestSyncRebuildsWhenSelectHasNoModSeq(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 12, NumMessages: 6, HighestModSeq: 0},
		uids:       []goimap.UID{11, 10, 9, 8, 7, 6},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild {
		t.Fatalf("branch = %v, want rebuild (no modseq to patch against)", result.Branch)
	}
	if len(conn.changedSince) != 0 {
		t.Errorf("CONDSTORE fetches = %v, want none", conn.changedSince)
	}
}

// TestSyncRebuildsWhenUIDNextGoesBackwards proves a UIDNEXT that went backwards
// is not append-only, so the ladder rebuilds rather than patching: the delta
// cannot account for a mailbox whose UID space moved backwards.
func TestSyncRebuildsWhenUIDNextGoesBackwards(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 9, NumMessages: 5, HighestModSeq: 50},
		uids:       []goimap.UID{8, 7, 6, 5, 4},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild {
		t.Fatalf("branch = %v, want rebuild (UIDNEXT moved backwards)", result.Branch)
	}
	if len(conn.changedSince) != 0 {
		t.Errorf("CONDSTORE fetches = %v, want none on a rebuild", conn.changedSince)
	}
}

// TestSyncWipeBranchOnUIDValidityChange proves a UIDVALIDITY change wipes the
// mailbox cache before rebuilding, so no row survives under the old key.
func TestSyncWipeBranchOnUIDValidityChange(t *testing.T) {
	prev := syncedIndex()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 2000, UIDNext: 1, NumMessages: 0, HighestModSeq: 1},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchWipe || result.Rung != imap.RungUIDValidity {
		t.Fatalf("branch = %v (rung %s), want wipe (rung %s)", result.Branch, result.Rung, imap.RungUIDValidity)
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1", env.wipes)
	}
	if len(env.records) != 0 {
		t.Errorf("wrote %d records, want 0 for an empty rebuilt mailbox", len(env.records))
	}
	if idx.state == nil || idx.state.UIDValidity != 2000 {
		t.Errorf("index = %+v, want uidvalidity 2000 recorded", idx.state)
	}
}

// TestSyncSyncingIndexRebuilds proves a mailbox left mid-progressive-sync is
// rebuilt rather than trusted: the ladder must not take a valid or patch rung
// against a half-filled cache.
func TestSyncSyncingIndexRebuilds(t *testing.T) {
	prev := syncedIndex()
	prev.Syncing = true
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 5, HighestModSeq: 42},
		uids:       []goimap.UID{10, 9, 8, 7, 6},
	}
	env := new(fakeEnvelopeWriter)
	idx := &fakeIndexWriter{stored: &prev}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchRebuild || result.Rung != imap.RungSyncing {
		t.Errorf("branch = %v (rung %s), want rebuild (rung %s) for a syncing index",
			result.Branch, result.Rung, imap.RungSyncing)
	}
	if env.wipes != 1 {
		t.Errorf("wipes = %d, want 1 so the partial cache is cleared", env.wipes)
	}
	if len(env.records) != 5 {
		t.Errorf("wrote %d records, want the full 5-message rebuild", len(env.records))
	}
	if idx.state == nil || idx.state.Syncing {
		t.Errorf("index = %+v, want the rebuild to leave it complete", idx.state)
	}
}

// TestSyncTakesPatchRungAfterLocalExpunge proves the sync that follows a delete
// or a move the app performed itself patches the folder instead of rebuilding
// it. Both actions drop the affected envelope rows, so nothing has to be
// re-fetched; only the index's message count has to stop claiming the expunged
// messages.
//
// At HEAD it fails with branch=rebuild: neither DeleteMany nor Move touches
// mailbox_index, so the ladder's append-only rung cannot reconcile the server's
// smaller EXISTS with the cached one and falls through to a whole-mailbox
// rebuild — on a 5,000-message INBOX, 5,000 header fetches for one deleted
// newsletter.
func TestSyncTakesPatchRungAfterLocalExpunge(t *testing.T) {
	t.Run("after a local delete", func(t *testing.T) {
		prev := syncedIndex()
		idx := &fakeIndexWriter{stored: &prev}
		env := new(fakeEnvelopeWriter)
		conn := &fakeDeleteConn{uidPlus: true, uidValidity: 1000, uids: []goimap.UID{6, 7, 8, 9, 10}}

		if _, err := imap.NewDeleter(env, idx).DeleteMany(t.Context(), conn, 7, "INBOX", []goimap.UID{9}); err != nil {
			t.Fatalf("DeleteMany: %v", err)
		}
		if got := idx.stored.Exists; got != 4 {
			t.Errorf("index exists_count = %d after expunging one of five, want 4: the count the ladder reads must drop with the message",
				got)
		}
		assertNextSyncPatches(t, idx, env)
	})

	t.Run("after a local move", func(t *testing.T) {
		prev := syncedIndex()
		idx := &fakeIndexWriter{stored: &prev}
		env := new(fakeEnvelopeWriter)
		conn := &fakeMoveConn{supports: true, uidPlus: true, uidValidity: 1000}

		if _, err := imap.NewMover(env, idx, nil).Move(t.Context(), conn, 7, "INBOX", []uint32{9}, "Archive"); err != nil {
			t.Fatalf("Move: %v", err)
		}
		if got := idx.stored.Exists; got != 4 {
			t.Errorf("index exists_count = %d after moving one of five, want 4: the source's count must drop with the message",
				got)
		}
		assertNextSyncPatches(t, idx, env)
	})
}

// assertNextSyncPatches runs the sync that follows a local expunge against the
// server state one message smaller — the expunge also bumped HIGHESTMODSEQ, as a
// CONDSTORE server does — and asserts the ladder patches instead of rebuilding:
// no wipe, no full fetch, and one CHANGEDSINCE fetch bound at the cached
// mod-sequence.
func assertNextSyncPatches(t *testing.T, idx *fakeIndexWriter, env *fakeEnvelopeWriter) {
	t.Helper()
	conn := &fakeMailboxConn{
		selectData: &goimap.SelectData{UIDValidity: 1000, UIDNext: 11, NumMessages: 4, HighestModSeq: 50},
		uids:       []goimap.UID{10, 8, 7, 6},
		changed:    []imap.FetchedMessage{{UID: 10}},
	}

	result, err := imap.NewSyncer(env, idx).Sync(t.Context(), conn, 7, "INBOX", 50)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if result.Branch != imap.BranchPatch {
		t.Fatalf("branch = %v (rung %s), want patch (rung %s): a local expunge must not force a whole-mailbox rebuild",
			result.Branch, result.Rung, imap.RungAppendOnly)
	}
	if env.wipes != 0 {
		t.Errorf("wipes = %d, want 0: a patch must not clear the cache", env.wipes)
	}
	if len(conn.fetched) != 0 {
		t.Errorf("full fetches = %v, want none: only the changed set crosses the wire", conn.fetched)
	}
	if !slices.Equal(conn.changedSince, []uint64{42}) {
		t.Errorf("CONDSTORE fetches = %v, want one bound at the cached 42", conn.changedSince)
	}
}
