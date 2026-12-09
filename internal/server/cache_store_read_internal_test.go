package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// fakeEnvelopes is the envelope-cache seam for the read-path tests. It serves a
// canned page and count, and records the writes and counts it is asked for, so a
// test can prove the store did (or did not) consult a path.
type fakeEnvelopes struct {
	rows     []cache.Envelope
	count    int
	matches  int
	listErr  error
	countErr error

	countCalls     int
	filteredLists  int
	filteredCounts int
	lastFilter     cache.ListFilter
	// searchAllCalls and lastSearch count and record the cross-mailbox search
	// path, so a test can prove a scope choice reached SearchAll (and that a
	// folder search did not).
	searchAllCalls int
	lastSearch     cache.SearchFilter
	upserts        []cache.Envelope
	batches        [][]cache.Envelope
	deleted        []string
	// deletedRows records each per-UID Delete's key, so a test can prove the
	// draft path drops exactly the rows the expunge named.
	deletedRows []deletedEnvelopeRow
	snippets    []fakeSnippet
	snippetErr  error
}

// fakeSnippet is one recorded SetSnippet write.
type fakeSnippet struct {
	Mailbox     string
	UIDValidity uint32
	UID         uint32
	Text        string
}

func (f *fakeEnvelopes) Upsert(_ context.Context, e cache.Envelope) error {
	f.upserts = append(f.upserts, e)
	return nil
}

func (f *fakeEnvelopes) UpsertBatch(_ context.Context, records []cache.Envelope) error {
	f.batches = append(f.batches, records)
	return nil
}

func (f *fakeEnvelopes) List(context.Context, int64, string, uint32, int, int) ([]cache.Envelope, error) {
	return f.rows, f.listErr
}

func (f *fakeEnvelopes) ListFiltered(_ context.Context, _ int64, _ string, _ uint32, filter cache.ListFilter, _, _ int) ([]cache.Envelope, error) {
	f.filteredLists++
	f.lastFilter = filter
	return f.rows, f.listErr
}

func (f *fakeEnvelopes) ListFilteredPage(_ context.Context, _ int64, _ string, _ uint32, filter cache.ListFilter, _, _ int) (cache.EnvelopePage, error) {
	f.filteredLists++
	f.lastFilter = filter
	return cache.EnvelopePage{Envelopes: f.rows, Matching: f.matches}, f.listErr
}

func (f *fakeEnvelopes) CountFiltered(_ context.Context, _ int64, _ string, _ uint32, filter cache.ListFilter) (int, error) {
	f.filteredCounts++
	f.lastFilter = filter
	return f.matches, f.countErr
}

func (f *fakeEnvelopes) Count(context.Context, int64, string, uint32) (int, error) {
	f.countCalls++
	return f.count, f.countErr
}

func (f *fakeEnvelopes) Search(context.Context, int64, string, uint32, cache.SearchFilter, int, int) ([]cache.Envelope, error) {
	return f.rows, f.listErr
}

func (f *fakeEnvelopes) SearchAll(_ context.Context, _ int64, filter cache.SearchFilter, _, _ int) ([]cache.Envelope, error) {
	f.searchAllCalls++
	f.lastSearch = filter
	return f.rows, f.listErr
}

func (f *fakeEnvelopes) SetFlag(context.Context, int64, string, uint32, uint32, int32, bool) error {
	return nil
}

func (f *fakeEnvelopes) SetFlags(context.Context, int64, string, uint32, []uint32, int32, bool) (int64, error) {
	return 0, nil
}

// SetSnippet records the preview write-back so a test can assert what the
// message-open path stored for a body it had already decoded.
func (f *fakeEnvelopes) SetSnippet(_ context.Context, _ int64, mailbox string, uidValidity, uid uint32, snippet string) (int64, error) {
	f.snippets = append(f.snippets, fakeSnippet{Mailbox: mailbox, UIDValidity: uidValidity, UID: uid, Text: snippet})
	return 1, f.snippetErr
}

func (f *fakeEnvelopes) Delete(_ context.Context, userID int64, mailbox string, uidValidity, uid uint32) error {
	f.deletedRows = append(f.deletedRows, deletedEnvelopeRow{userID: userID, mailbox: mailbox, uidValidity: uidValidity, uid: uid})
	return nil
}

// deletedEnvelopeRow is one recorded Delete key.
type deletedEnvelopeRow struct {
	userID      int64
	mailbox     string
	uidValidity uint32
	uid         uint32
}

func (f *fakeEnvelopes) DeleteMailbox(_ context.Context, _ int64, mailbox string) (int64, error) {
	f.deleted = append(f.deleted, mailbox)
	return int64(len(f.deleted)), nil
}

// fakeIndexRepo is a mutable mailbox-index seam, unlike the package's value-typed
// fakeIndex, because the adapter tests need to change the stored state between
// calls.
type fakeIndexRepo struct {
	state    cache.MailboxState
	err      error
	updated  cache.MailboxState
	updates  int
	expunged []expungedCount
}

// expungedCount is one recorded RecordExpunged call.
type expungedCount struct {
	mailbox string
	n       uint32
}

func (f *fakeIndexRepo) Get(context.Context, int64, string) (cache.MailboxState, error) {
	return f.state, f.err
}

func (f *fakeIndexRepo) Update(_ context.Context, s cache.MailboxState) error {
	f.updated = s
	f.updates++
	return nil
}

// Invalidate is the move flow's write; these read-path tests do not move.
func (f *fakeIndexRepo) Invalidate(context.Context, int64, string) error { return nil }

// RecordExpunged is the delete and move flow's count adjustment.
func (f *fakeIndexRepo) RecordExpunged(_ context.Context, _ int64, mailbox string, n uint32) error {
	f.expunged = append(f.expunged, expungedCount{mailbox: mailbox, n: n})
	return nil
}

// oneEnvelope builds a cached row carrying a decodable envelope document.
func oneEnvelope(t *testing.T, uid uint32, subject string) cache.Envelope {
	t.Helper()
	doc, err := json.Marshal(imap.Envelope{
		Subject: subject,
		From:    []imap.Address{{Name: "Ann", Mailbox: "ann", Host: "example.org"}},
	})
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return cache.Envelope{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, UID: uid, Envelope: doc, Size: 42}
}

func listQuery() MessageQuery { return MessageQuery{UserID: 1, Mailbox: "INBOX"} }

// --- ListMessages: the read path -----------------------------------------

// TestListMessagesReportsFolderNotSynced pins the distinction the list handler
// depends on: no index row at all is a cold folder, which is different from a
// folder still filling.
func TestListMessagesReportsFolderNotSynced(t *testing.T) {
	store := &CachedMessageStore{index: &fakeIndexRepo{err: cache.ErrNotFound}, envelopes: &fakeEnvelopes{}}
	if _, err := store.ListMessages(t.Context(), listQuery(), 50, 0); !errors.Is(err, ErrFolderNotSynced) {
		t.Fatalf("ListMessages = %v, want ErrFolderNotSynced", err)
	}
}

// TestListMessagesFilteredReadsFilteredRowsAndMatchCount proves the store takes
// the filtered page — rows and match count from one statement — when the
// request carries a quick filter, so the header cannot report a number the rows
// disagree with and the folder is not scanned twice.
func TestListMessagesFilteredReadsFilteredRowsAndMatchCount(t *testing.T) {
	env := &fakeEnvelopes{rows: []cache.Envelope{oneEnvelope(t, 5, "invoice")}, matches: 2}
	store := &CachedMessageStore{
		index:     &fakeIndexRepo{state: cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, Exists: 12}},
		envelopes: env,
	}
	q := listQuery()
	q.Filter = cache.ListFilter{Text: "invoice", NotFlags: imap.FlagSeen}
	q.Filtering = true

	page, err := store.ListMessages(t.Context(), q, 50, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if env.filteredLists != 1 {
		t.Errorf("filtered list queries = %d, want 1", env.filteredLists)
	}
	if env.filteredCounts != 0 {
		// The page carries its own match total, so a filtered request must not
		// pay for a second statement: a separate count would scan the table
		// again for a number the page already has.
		t.Errorf("filtered count queries = %d, want 0 (the page carries the total)", env.filteredCounts)
	}
	if env.lastFilter != q.Filter {
		t.Errorf("store filter = %+v, want %+v", env.lastFilter, q.Filter)
	}
	if page.Matches != 2 {
		t.Errorf("Matches = %d, want 2", page.Matches)
	}
	if page.Exists != 12 {
		t.Errorf("Exists = %d, want the folder total 12", page.Exists)
	}
	// A complete folder caches the server's count; the unfiltered count query is
	// not issued, because it would answer a different question.
	if env.countCalls != 0 {
		t.Errorf("unfiltered count queries = %d, want 0", env.countCalls)
	}
}

// TestListMessagesUnfilteredSkipsTheFilteredQueries proves a plain folder list
// costs no extra queries: the filter path is opt-in, not a second read.
func TestListMessagesUnfilteredSkipsTheFilteredQueries(t *testing.T) {
	env := &fakeEnvelopes{rows: []cache.Envelope{oneEnvelope(t, 5, "hi")}}
	store := &CachedMessageStore{
		index:     &fakeIndexRepo{state: cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, Exists: 1}},
		envelopes: env,
	}

	if _, err := store.ListMessages(t.Context(), listQuery(), 50, 0); err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if env.filteredLists != 0 || env.filteredCounts != 0 {
		t.Errorf("filtered queries = %d list / %d count, want 0 / 0", env.filteredLists, env.filteredCounts)
	}
}

// TestListMessagesReportsPartialCountWhileSyncing proves a still-filling folder
// is served with its partial rows and a progress signal, rather than being
// presented as empty or complete.
func TestListMessagesReportsPartialCountWhileSyncing(t *testing.T) {
	env := &fakeEnvelopes{rows: []cache.Envelope{oneEnvelope(t, 5, "hi")}, count: 3}
	store := &CachedMessageStore{
		index:     &fakeIndexRepo{state: cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, Exists: 12, Syncing: true}},
		envelopes: env,
	}

	page, err := store.ListMessages(t.Context(), listQuery(), 50, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if !page.Syncing {
		t.Error("Syncing = false, want true for a folder still filling")
	}
	if page.Cached != 3 {
		t.Errorf("Cached = %d, want the cached row count 3", page.Cached)
	}
	if page.Exists != 12 {
		t.Errorf("Exists = %d, want 12", page.Exists)
	}
	if len(page.Messages) != 1 || page.Messages[0].Subject != "hi" {
		t.Errorf("Messages = %+v, want the one cached row", page.Messages)
	}
}

// TestListMessagesCompleteFolderCachesTheServerCount proves a complete folder
// reports the server's count without asking the cache, because for a complete
// folder the two must agree.
func TestListMessagesCompleteFolderCachesTheServerCount(t *testing.T) {
	env := &fakeEnvelopes{}
	store := &CachedMessageStore{
		index:     &fakeIndexRepo{state: cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, Exists: 7}},
		envelopes: env,
	}

	page, err := store.ListMessages(t.Context(), listQuery(), 50, 0)
	if err != nil {
		t.Fatalf("ListMessages: %v", err)
	}
	if page.Cached != 7 {
		t.Errorf("Cached = %d, want the server count 7", page.Cached)
	}
	if env.countCalls != 0 {
		t.Errorf("the cache was counted %d times for a complete folder; it must not be", env.countCalls)
	}
}

func TestListMessagesSurfacesIndexError(t *testing.T) {
	boom := errors.New("database is down")
	store := &CachedMessageStore{index: &fakeIndexRepo{err: boom}, envelopes: &fakeEnvelopes{}}
	if _, err := store.ListMessages(t.Context(), listQuery(), 50, 0); !errors.Is(err, boom) {
		t.Fatalf("ListMessages = %v, want the index error", err)
	}
}

// TestListMessagesSurfacesCorruptEnvelope proves a row whose document cannot be
// decoded fails the page rather than rendering a blank list row.
func TestListMessagesSurfacesCorruptEnvelope(t *testing.T) {
	env := &fakeEnvelopes{rows: []cache.Envelope{{
		UserID: 1, Mailbox: "INBOX", UIDValidity: 9, UID: 1, Envelope: []byte("{not json"),
	}}}
	store := &CachedMessageStore{
		index:     &fakeIndexRepo{state: cache.MailboxState{UIDValidity: 9}},
		envelopes: env,
	}
	if _, err := store.ListMessages(t.Context(), listQuery(), 50, 0); err == nil {
		t.Fatal("ListMessages with a corrupt envelope = nil error, want a decode error")
	}
}

// --- the syncer adapters -------------------------------------------------

// TestEnvelopeWriterMapsRecordsToTheCache pins the field-by-field mapping the
// Syncer depends on; a dropped field would silently corrupt the cache.
func TestEnvelopeWriterMapsRecordsToTheCache(t *testing.T) {
	repo := &fakeEnvelopes{}
	w := envelopeWriter{repo: repo}
	rec := imap.EnvelopeRecord{
		UserID: 1, Mailbox: "INBOX", UIDValidity: 9, UID: 4, Flags: 2,
		Envelope: []byte(`{"subject":"s"}`), ModSeq: 8, Size: 100,
		InternalDate: time.Unix(1000, 0),
	}

	if err := w.Upsert(t.Context(), rec); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if len(repo.upserts) != 1 {
		t.Fatalf("upserts = %d, want 1", len(repo.upserts))
	}
	got := repo.upserts[0]
	if got.UserID != 1 || got.Mailbox != "INBOX" || got.UIDValidity != 9 || got.UID != 4 ||
		got.Flags != 2 || got.ModSeq != 8 || got.Size != 100 || !got.InternalDate.Equal(time.Unix(1000, 0)) {
		t.Errorf("mapped envelope = %+v", got)
	}
	if string(got.Envelope) != `{"subject":"s"}` {
		t.Errorf("Envelope = %s, want it carried through unchanged", got.Envelope)
	}

	if err := w.UpsertBatch(t.Context(), []imap.EnvelopeRecord{rec, rec}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	if len(repo.batches) != 1 || len(repo.batches[0]) != 2 {
		t.Errorf("batches = %+v, want one batch of two", repo.batches)
	}

	if _, err := w.DeleteMailbox(t.Context(), 1, "INBOX"); err != nil {
		t.Fatalf("DeleteMailbox: %v", err)
	}
	if len(repo.deleted) != 1 || repo.deleted[0] != "INBOX" {
		t.Errorf("deleted = %v, want [INBOX]", repo.deleted)
	}
}

// TestIndexWriterMapsStateAndNotIndexed pins the two mappings the incremental
// ladder reads: the bookkeeping fields, and a missing row becoming the Syncer's
// ErrNotIndexed so a first sync is treated as cold.
func TestIndexWriterMapsStateAndNotIndexed(t *testing.T) {
	repo := &fakeIndexRepo{}
	w := indexWriter{repo: repo}

	if err := w.Update(t.Context(), imap.MailboxState{
		UserID: 1, Mailbox: "INBOX", UIDValidity: 9, UIDNext: 5, HighestModSeq: 8, Exists: 4, Syncing: true,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if repo.updates != 1 {
		t.Fatalf("updates = %d, want 1", repo.updates)
	}
	if got := repo.updated; got.UIDValidity != 9 || got.UIDNext != 5 || got.HighestModSeq != 8 || got.Exists != 4 || !got.Syncing {
		t.Errorf("mapped state = %+v", got)
	}

	repo.state = cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9, UIDNext: 5, Exists: 4}
	got, err := w.Get(t.Context(), 1, "INBOX")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.UIDNext != 5 || got.Exists != 4 {
		t.Errorf("Get = %+v, want the stored bookkeeping", got)
	}

	repo.err = cache.ErrNotFound
	if _, err := w.Get(t.Context(), 1, "INBOX"); !errors.Is(err, imap.ErrNotIndexed) {
		t.Errorf("Get on a cold folder = %v, want imap.ErrNotIndexed", err)
	}

	boom := errors.New("database is down")
	repo.err = boom
	if _, err := w.Get(t.Context(), 1, "INBOX"); !errors.Is(err, boom) {
		t.Errorf("Get on a failing store = %v, want the driver error", err)
	}
}

// TestNewCachedMessageStoreWiresTheSeams pins the constructor: every seam the
// read and sync paths dereference must be set.
func TestNewCachedMessageStoreWiresTheSeams(t *testing.T) {
	store := NewCachedMessageStore(nil, &fakeIndexRepo{}, &fakeEnvelopes{})
	if store.leases == nil || store.index == nil || store.envelopes == nil || store.flight == nil || store.syncer == nil {
		t.Errorf("NewCachedMessageStore left a seam unset: %+v", store)
	}
}

// --- the search store's cache path ---------------------------------------

func TestSearchAnswersFromTheCacheWhenIndexed(t *testing.T) {
	env := &fakeEnvelopes{rows: []cache.Envelope{oneEnvelope(t, 5, "hi")}}
	store := NewCachedSearchStore(nil, &fakeIndexRepo{
		state: cache.MailboxState{UserID: 1, Mailbox: "INBOX", UIDValidity: 9},
	}, env)

	res, err := store.Search(t.Context(), SearchQuery{UserID: 1, Mailbox: "INBOX", Subject: "hi"}, 20, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res.Source != SearchSourceCache {
		t.Errorf("Source = %v, want the cache", res.Source)
	}
	if len(res.Messages) != 1 || res.Messages[0].Subject != "hi" {
		t.Errorf("Messages = %+v, want the cached row", res.Messages)
	}
}

func TestSearchSurfacesIndexError(t *testing.T) {
	boom := errors.New("database is down")
	store := NewCachedSearchStore(nil, &fakeIndexRepo{err: boom}, &fakeEnvelopes{})
	if _, err := store.Search(t.Context(), SearchQuery{UserID: 1, Mailbox: "INBOX", Subject: "hi"}, 20, 0); !errors.Is(err, boom) {
		t.Fatalf("Search = %v, want the index error rather than a fallback", err)
	}
}

// TestSearchAllFoldersReadsTheCrossMailboxCache proves the All folders scope is
// answered from the envelope cache across mailboxes — no mailbox index needed,
// no IMAP — and that each result carries the folder it came from so the page can
// label and link it.
func TestSearchAllFoldersReadsTheCrossMailboxCache(t *testing.T) {
	inbox := oneEnvelope(t, 5, "Quarterly report")
	archive := oneEnvelope(t, 9, "Quarterly report archived")
	archive.Mailbox = "Archive"
	archive.UIDValidity = 10
	env := &fakeEnvelopes{rows: []cache.Envelope{archive, inbox}}
	// No index rows: an All folders search must not need per-mailbox state.
	store := NewCachedSearchStore(nil, &fakeIndexRepo{err: errors.New("index must not be read")}, env)

	res, err := store.Search(t.Context(), SearchQuery{UserID: 1, Mailbox: "INBOX", AllFolders: true, Subject: "report"}, 20, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res.Source != SearchSourceCache {
		t.Errorf("Source = %v, want the cache", res.Source)
	}
	if env.searchAllCalls != 1 {
		t.Errorf("SearchAll calls = %d, want 1", env.searchAllCalls)
	}
	if env.lastSearch.Subject != "report" {
		t.Errorf("SearchAll filter subject = %q, want report", env.lastSearch.Subject)
	}
	if len(res.Messages) != 2 {
		t.Fatalf("Messages = %+v, want both rows", res.Messages)
	}
	for i, want := range []string{"Archive", "INBOX"} {
		if res.Messages[i].Folder != want {
			t.Errorf("message %d folder = %q, want %q", i, res.Messages[i].Folder, want)
		}
	}
}

// TestSearchAllFoldersRefusesABodyTerm proves the store keeps the folder
// boundary the page states: a body term has no cross-mailbox answer, so the
// store refuses it instead of dropping the term or fanning IMAP SEARCH out.
func TestSearchAllFoldersRefusesABodyTerm(t *testing.T) {
	env := &fakeEnvelopes{}
	store := NewCachedSearchStore(nil, &fakeIndexRepo{}, env)

	_, err := store.Search(t.Context(), SearchQuery{UserID: 1, Mailbox: "INBOX", AllFolders: true, Text: "hello"}, 20, 0)
	if err == nil {
		t.Fatal("a cross-mailbox body search returned no error")
	}
	if env.searchAllCalls != 0 {
		t.Errorf("SearchAll calls = %d, want 0", env.searchAllCalls)
	}
}

func TestNewCachedSearchStoreWiresTheSeams(t *testing.T) {
	store := NewCachedSearchStore(nil, &fakeIndexRepo{}, &fakeEnvelopes{})
	if store.index == nil || store.envelopes == nil {
		t.Errorf("NewCachedSearchStore left a seam unset: %+v", store)
	}
}
