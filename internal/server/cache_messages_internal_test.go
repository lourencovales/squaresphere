package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	goimap "github.com/emersion/go-imap/v2"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// envelopeJSON marshals a cached envelope document the way sync stores it.
func envelopeJSON(t *testing.T, env imap.Envelope) []byte {
	t.Helper()
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal envelope: %v", err)
	}
	return b
}

func TestMailMessagesEmptyIsNil(t *testing.T) {
	got, err := mailMessages(nil)
	if err != nil {
		t.Fatalf("mailMessages(nil): %v", err)
	}
	if got != nil {
		t.Fatalf("mailMessages(nil) = %v, want nil", got)
	}
}

// TestMailMessagesDecodesRow is the round-trip of the writer side: a cached
// envelope document decodes back into the list row, with INTERNALDATE preferred
// over the Date header and the flag bitmask mapped to unread/flagged.
func TestMailMessagesDecodesRow(t *testing.T) {
	internal := time.Date(2026, time.March, 4, 10, 0, 0, 0, time.UTC)
	headerDate := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	rows := []cache.Envelope{{
		UserID:       7,
		Mailbox:      "INBOX",
		UIDValidity:  100,
		UID:          42,
		Flags:        imap.FlagSeen | imap.FlagFlagged,
		Size:         2048,
		InternalDate: internal,
		Envelope: envelopeJSON(t, imap.Envelope{
			Subject:       "hello",
			Date:          headerDate,
			From:          []imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}},
			HasAttachment: true,
		}),
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	m := got[0]
	if m.UID != 42 || m.Subject != "hello" || m.Size != 2048 {
		t.Errorf("row = %+v, want uid 42, subject hello, size 2048", m)
	}
	if !m.Date.Equal(internal) {
		t.Errorf("Date = %v, want the INTERNALDATE %v", m.Date, internal)
	}
	if m.From != "Alice" {
		t.Errorf("From = %q, want Alice", m.From)
	}
	if m.Unread {
		t.Error("Unread = true, want false with FlagSeen set")
	}
	if !m.Flagged {
		t.Error("Flagged = false, want true with FlagFlagged set")
	}
	if !m.HasAttachment {
		t.Error("HasAttachment = false, want true")
	}
}

// TestMailMessagesFallsBackToHeaderDate covers a row whose server reported no
// INTERNALDATE (stored NULL): the decoded Date header supplies the date column.
func TestMailMessagesFallsBackToHeaderDate(t *testing.T) {
	headerDate := time.Date(2026, time.January, 1, 12, 30, 0, 0, time.UTC)
	rows := []cache.Envelope{{
		UID:      1,
		Envelope: envelopeJSON(t, imap.Envelope{Date: headerDate}),
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 || !got[0].Date.Equal(headerDate) {
		t.Fatalf("Date = %v, want header date %v", got[0].Date, headerDate)
	}
	if !got[0].Unread {
		t.Error("Unread = false, want true when FlagSeen is clear")
	}
}

// TestMailMessagesEmptyEnvelopeDocument covers a row cached before the decoded
// document was written: an empty Envelope blob must not fail the page.
func TestMailMessagesEmptyEnvelopeDocument(t *testing.T) {
	got, err := mailMessages([]cache.Envelope{{UID: 9}})
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 1 || got[0].UID != 9 || !got[0].Date.IsZero() {
		t.Fatalf("row = %+v, want uid 9 and a zero date", got)
	}
}

// TestMailMessagesRendersDegradedRow proves a message sync had to salvage still
// reaches the list: the row is written with whatever headers survived, so a page
// containing one renders the rest of its metadata instead of failing, and a
// degraded row whose whole block was unreadable renders blank rather than as an
// error. This is the read half of ticket 11's bookkeeping — the row set and the
// list's cached count keep agreeing because the message is cached, not skipped.
func TestMailMessagesRendersDegradedRow(t *testing.T) {
	rows := []cache.Envelope{{
		UID:            7,
		Envelope:       envelopeJSON(t, imap.Envelope{Subject: "Survivor", From: []imap.Address{{Name: "Ana"}}}),
		DecodeState:    imap.DecodeStateDegraded,
		DecodeErr:      "line 2 is not a header field",
		DecodeAttempts: 1,
	}, {
		UID:            6,
		Envelope:       envelopeJSON(t, imap.Envelope{}),
		DecodeState:    imap.DecodeStateDegraded,
		DecodeErr:      "line 1 is a continuation with no field before it",
		DecodeAttempts: 1,
	}}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("rendered %d rows, want both degraded rows", len(got))
	}
	if got[0].Subject != "Survivor" || got[0].From != "Ana" {
		t.Errorf("row = %+v, want the salvaged subject and sender", got[0])
	}
	if got[1].Subject != "" || got[1].From != "" {
		t.Errorf("row = %+v, want a blank row for an unreadable block", got[1])
	}
}

// TestMailMessagesCorruptEnvelopeFails proves a row whose JSON cannot decode
// surfaces as an error rather than a silently blank row.
func TestMailMessagesCorruptEnvelopeFails(t *testing.T) {
	_, err := mailMessages([]cache.Envelope{{UID: 3, Envelope: []byte(`{"subject":`)}})
	if err == nil {
		t.Fatal("mailMessages(corrupt) = nil error, want a decode error")
	}
	if !strings.Contains(err.Error(), "decode cached envelope") {
		t.Errorf("error = %v, want it to name the decode failure", err)
	}
}

func TestAddressLabel(t *testing.T) {
	tests := map[string]struct {
		addrs []imap.Address
		want  string
	}{
		"empty":            {nil, ""},
		"display name":     {[]imap.Address{{Name: "Alice", Mailbox: "alice", Host: "example.com"}}, "Alice"},
		"mailbox and host": {[]imap.Address{{Mailbox: "bob", Host: "example.com"}}, "bob@example.com"},
		"mailbox only":     {[]imap.Address{{Mailbox: "carol"}}, "carol"},
		"first of many":    {[]imap.Address{{Name: "First"}, {Name: "Second"}}, "First"},
	}
	for name, tc := range tests {
		if got := addressLabel(tc.addrs); got != tc.want {
			t.Errorf("%s: addressLabel = %q, want %q", name, got, tc.want)
		}
	}
}

// TestMailMessagesCarriesTheSnippet covers the read half of the preview path: the
// cached snippet reaches the render model, and a row the cache has no body text
// for (SQL NULL, read back as the empty string) leaves it empty so the row
// renders subject-only.
func TestMailMessagesCarriesTheSnippet(t *testing.T) {
	rows := []cache.Envelope{
		{UID: 42, Envelope: envelopeJSON(t, imap.Envelope{Subject: "hello"}), Snippet: "a preview line"},
		{UID: 41, Envelope: envelopeJSON(t, imap.Envelope{Subject: "no body"})},
	}

	got, err := mailMessages(rows)
	if err != nil {
		t.Fatalf("mailMessages: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Snippet != "a preview line" {
		t.Errorf("Snippet = %q, want the cached preview", got[0].Snippet)
	}
	if got[1].Snippet != "" {
		t.Errorf("Snippet = %q, want empty for a row with no cached body", got[1].Snippet)
	}
}

// rebuildLease is the mailboxLease the rebuild reproduction drives: the
// connection surfaces are answered from memory, so the store's sync runs against
// a folder whose state the test controls without a server. Release comes from
// fakeLease; the move and flag surfaces are never called on this path.
type rebuildLease struct {
	*fakeLease
	conn *rebuildConn
}

// Select reports the folder's server state.
func (l *rebuildLease) Select(context.Context, string) (*goimap.SelectData, error) {
	return l.conn.selectData, nil
}

// ListUIDs reports the folder's UIDs, newest first.
func (l *rebuildLease) ListUIDs(context.Context) ([]goimap.UID, error) {
	return l.conn.uids, nil
}

// FetchListMetadata answers one page of list metadata and runs the page hook.
func (l *rebuildLease) FetchListMetadata(uids []goimap.UID) ([]imap.FetchedMessage, error) {
	l.conn.pageFetched()
	if l.conn.fetchErr != nil {
		return nil, l.conn.fetchErr
	}
	out := make([]imap.FetchedMessage, 0, len(uids))
	for _, uid := range uids {
		out = append(out, imap.FetchedMessage{UID: uid, Envelope: []byte(`{"subject":"m"}`)})
	}
	return out, nil
}

// FetchChangedListMetadata reports nothing changed; the ladder never reaches the
// patch rung in these tests.
func (l *rebuildLease) FetchChangedListMetadata(uint64) ([]imap.FetchedMessage, error) {
	return nil, nil
}

// rebuildConn is the folder state the rebuild reproduction syncs: a complete
// index row whose message count no longer matches the server, so the ladder
// picks rebuild.
type rebuildConn struct {
	selectData *goimap.SelectData
	uids       []goimap.UID
	// pageFetched runs on every metadata fetch, so a test can expire the
	// request's context mid-fill — the deadline the ticket describes.
	pageFetched func()
	// fetchErr makes every fetch fail, which is how the reproduction stops the
	// detached fill after page 1.
	fetchErr error
}

// newRebuildConn builds a folder of messages messages, of which the server has
// quietly gained a newer HIGHESTMODSEQ than the index records.
func newRebuildConn(messages int) *rebuildConn {
	uids := make([]goimap.UID, messages)
	for i := range messages {
		uids[i] = goimap.UID(messages - i) // newest first
	}
	return &rebuildConn{
		selectData: &goimap.SelectData{
			UIDValidity:   1000,
			UIDNext:       goimap.UID(messages + 1),
			NumMessages:   uint32(messages),
			HighestModSeq: 90,
		},
		uids:        uids,
		pageFetched: func() {},
	}
}

// rebuildIndex is the mailbox_index seam with a real, mutable row: the store and
// the syncer read and write the same state, so a test can assert what the
// request left behind.
type rebuildIndex struct {
	mu      sync.Mutex
	state   cache.MailboxState
	missing bool
	updates []cache.MailboxState
	// complete is closed the first time a write marks the folder complete, so a
	// test can wait for the detached fill to settle without polling.
	complete chan struct{}
}

// done is the channel that closes when the folder is marked complete.
func (i *rebuildIndex) done() <-chan struct{} {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.completeLocked()
}

// completeLocked returns the completion channel, creating it on first use. The
// caller must hold i.mu.
func (i *rebuildIndex) completeLocked() chan struct{} {
	if i.complete == nil {
		i.complete = make(chan struct{})
	}
	return i.complete
}

// Get returns the row, or the not-found the store maps to ErrFolderNotSynced.
func (i *rebuildIndex) Get(context.Context, int64, string) (cache.MailboxState, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.missing {
		return cache.MailboxState{}, cache.ErrNotFound
	}
	return i.state, nil
}

// Update records the row the sync wrote.
func (i *rebuildIndex) Update(_ context.Context, s cache.MailboxState) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.state = s
	i.missing = false
	i.updates = append(i.updates, s)
	if !s.Syncing {
		// Closing the completion channel is the fill's last write; guard against
		// a second complete write.
		complete := i.completeLocked()
		select {
		case <-complete:
		default:
			close(complete)
		}
	}
	return nil
}

// Invalidate drops the row.
func (i *rebuildIndex) Invalidate(context.Context, int64, string) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.missing = true
	return nil
}

// RecordExpunged subtracts n from the row, mirroring the production floor.
func (i *rebuildIndex) RecordExpunged(_ context.Context, _ int64, _ string, n uint32) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.state.Exists -= min(n, i.state.Exists)
	return nil
}

// snapshot is the row as the last write left it.
func (i *rebuildIndex) snapshot() cache.MailboxState {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.state
}

// stagedAcquirer hands out leases in order and repeats the last one, so a test
// can make the detached fill the one caller that cannot get a working
// connection — the fill's failure is the clean way to stop it before the
// assertions, without racing a healthy worker.
type stagedAcquirer struct {
	mu     sync.Mutex
	leases []mailboxLease
	calls  int
}

// Acquire returns the next staged lease.
func (a *stagedAcquirer) Acquire(context.Context, string, string) (mailboxLease, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	lease := a.leases[min(a.calls, len(a.leases)-1)]
	a.calls++
	return lease, nil
}

// rebuildStore wires the production Syncer over the fakes, so the reproduction
// drives the real validation ladder and the real progressive sync rather than a
// stand-in for either.
func rebuildStore(leases *stagedAcquirer, index *rebuildIndex, envelopes *rebuildEnvelopes) *CachedMessageStore {
	return &CachedMessageStore{
		leases:    leases,
		index:     index,
		envelopes: nil, // SyncFolder never reads the envelope repository
		flight:    newSingleFlight(),
		syncer:    imap.NewSyncer(envelopes, indexWriter{repo: index}),
	}
}

// TestSyncFolderRebuildWithExpiredContextLeavesAReadablePage proves a rebuild
// reached from a render never runs on the request's budget. The folder has a
// complete index row whose ladder picks rebuild (the server's HIGHESTMODSEQ moved
// on), and the request's context expires during the fill: the render must still
// answer, with what page 1 could write and the folder marked syncing so the next
// poll continues. At HEAD the whole rebuild runs inside Sync on the request's
// context, so the deadline surfaces as an error and the render says the folder
// could not be loaded — with the cache wiped and only page 1 written, so the next
// render re-enters and wipes again.
//
// The folder is 120 messages, three pages of the syncer's default page size: the
// report's 20,000 is a hypothesis, not an acceptance value.
func TestSyncFolderRebuildWithExpiredContextLeavesAReadablePage(t *testing.T) {
	const messages = 120

	reqCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	conn := newRebuildConn(messages)
	// Expire the request halfway through: page 1 has been fetched, and whatever
	// runs next is the work the ticket says must not run on this context.
	var pages int
	conn.pageFetched = func() {
		pages++
		if pages == 2 {
			cancel()
		}
	}
	// The detached fill gets a lease that cannot fetch, so it stops after page 1
	// instead of racing the assertions below — its failure is logged, not
	// returned to the caller.
	fillConn := newRebuildConn(messages)
	fillConn.fetchErr = errors.New("fill connection dropped")
	leases := &stagedAcquirer{leases: []mailboxLease{
		&rebuildLease{fakeLease: &fakeLease{}, conn: conn},
		&rebuildLease{fakeLease: &fakeLease{}, conn: conn},
		&rebuildLease{fakeLease: &fakeLease{}, conn: fillConn},
	}}
	// The index is complete but wrong the way a local expunge used to leave it:
	// it claims three messages the folder no longer holds, so the appending rung
	// cannot reconcile it with the server and the ladder falls through to
	// rebuild.
	index := &rebuildIndex{state: cache.MailboxState{
		UserID: 7, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: messages + 1, HighestModSeq: 42, Exists: messages + 3,
	}}
	envelopes := new(rebuildEnvelopes)
	store := rebuildStore(leases, index, envelopes)
	q := coldQuery()
	q.PageSize = 50

	_, err := store.SyncFolder(reqCtx, q)
	if err != nil {
		t.Fatalf("SyncFolder = %v, want nil: a rebuild must not fail the request it was reached from", err)
	}
	if got := envelopes.wipeCount(); got != 1 {
		t.Errorf("DeleteMailbox calls = %d, want 1: the rebuild wipes once, on the detached begin", got)
	}
	if got := envelopes.rowCount(); got != 50 {
		t.Errorf("cached %d rows, want the 50 of page 1: the request wrote page 1, the fill owns the rest", got)
	}
	state := index.snapshot()
	if !state.Syncing {
		t.Error("index is not marked syncing; the next poll would re-run the ladder instead of continuing the fill")
	}
	if state.Exists != messages {
		t.Errorf("index exists = %d, want %d as the server reported", state.Exists, messages)
	}
}

// TestSyncFolderRebuildWipesOnceAcrossTwoRenders pins the other half of the
// handoff: a rebuild reached from a render leaves the folder syncing, and the
// next render continues from what page 1 wrote instead of wiping the folder a
// second time.
func TestSyncFolderRebuildWipesOnceAcrossTwoRenders(t *testing.T) {
	const messages = 120

	conn := newRebuildConn(messages)
	leases := &stagedAcquirer{leases: []mailboxLease{
		&rebuildLease{fakeLease: &fakeLease{}, conn: conn},
	}}
	// A complete row that disagrees with the server's count, as above.
	index := &rebuildIndex{state: cache.MailboxState{
		UserID: 7, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: messages + 1, HighestModSeq: 42, Exists: messages + 3,
	}}
	envelopes := new(rebuildEnvelopes)
	store := rebuildStore(leases, index, envelopes)
	q := coldQuery()

	if _, err := store.SyncFolder(t.Context(), q); err != nil {
		t.Fatalf("first SyncFolder: %v", err)
	}
	select {
	case <-index.done():
	case <-time.After(5 * time.Second):
		t.Fatal("the background fill never completed; the folder would stay syncing")
	}
	if _, err := store.SyncFolder(t.Context(), q); err != nil {
		t.Fatalf("second SyncFolder: %v", err)
	}
	if got := envelopes.wipeCount(); got != 1 {
		t.Errorf("DeleteMailbox calls = %d, want 1 across two renders: the second must continue, not re-wipe", got)
	}
	if got := index.snapshot().Syncing; got {
		t.Error("index still marked syncing after the fill completed")
	}
}

// rebuildEnvelopes is the EnvelopeWriter the rebuild reproduction syncs through:
// it counts the rows written and the mailboxes wiped, under a mutex because the
// detached fill writes while the test reads.
type rebuildEnvelopes struct {
	mu      sync.Mutex
	records int
	wipes   int
}

// Upsert records one written row.
func (e *rebuildEnvelopes) Upsert(context.Context, imap.EnvelopeRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.records++
	return nil
}

// UpsertBatch records a whole page in one write.
func (e *rebuildEnvelopes) UpsertBatch(_ context.Context, records []imap.EnvelopeRecord) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.records += len(records)
	return nil
}

// DeleteMailbox records a wipe and drops the rows it removed.
func (e *rebuildEnvelopes) DeleteMailbox(context.Context, int64, string) (int64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.wipes++
	dropped := e.records
	e.records = 0
	return int64(dropped), nil
}

// rowCount is the number of rows the cache holds.
func (e *rebuildEnvelopes) rowCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.records
}

// wipeCount is the number of DeleteMailbox calls made.
func (e *rebuildEnvelopes) wipeCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.wipes
}
