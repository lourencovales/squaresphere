package sqlite

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
)

// sqliteFilteredUIDs lists the UIDs of a filtered page in order.
func sqliteFilteredUIDs(rows []cache.Envelope) []uint32 {
	out := make([]uint32, len(rows))
	for i, r := range rows {
		out[i] = r.UID
	}
	return out
}

// TestListFilteredMatchesSubjectOrSender proves the quick filter's one field is
// the OR the UI promises: a term only in a subject matches, a term only in a
// sender's display name matches, and the count agrees with the page.
func TestListFilteredMatchesSubjectOrSender(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "filtered@example.org")
	seedSearchRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	bySubject, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "invoice"}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(subject): %v", err)
	}
	if got := sqliteFilteredUIDs(bySubject); len(got) != 1 || got[0] != 12 {
		t.Errorf("subject filter uids = %v, want [12]", got)
	}

	bySender, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "carol"}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(sender): %v", err)
	}
	if got := sqliteFilteredUIDs(bySender); len(got) != 1 || got[0] != 11 {
		t.Errorf("sender filter uids = %v, want [11]", got)
	}

	n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "invoice"})
	if err != nil {
		t.Fatalf("CountFiltered: %v", err)
	}
	if n != len(bySubject) {
		t.Errorf("CountFiltered = %d, want %d (page and count must agree)", n, len(bySubject))
	}
}

// TestListFilteredHonoursFlags proves the state chips narrow the page by the
// flag bitmask, both with and without a flag.
func TestListFilteredHonoursFlags(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "filtered-flags@example.org")
	seedSearchRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	flagged, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{HasFlags: cacheFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(flagged): %v", err)
	}
	if got := sqliteFilteredUIDs(flagged); len(got) != 1 || got[0] != 11 {
		t.Errorf("flagged uids = %v, want [11]", got)
	}

	unseen, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{NotFlags: cacheFlagSeen}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(unseen): %v", err)
	}
	if got := sqliteFilteredUIDs(unseen); len(got) != 1 || got[0] != 12 {
		t.Errorf("unseen uids = %v, want [12]", got)
	}

	n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{HasFlags: cacheFlagFlagged})
	if err != nil {
		t.Fatalf("CountFiltered(flagged): %v", err)
	}
	if n != 1 {
		t.Errorf("flagged count = %d, want 1", n)
	}
}

// TestListFilteredRejectsBadPaging pins the guard that keeps a malformed page
// request from becoming a huge query.
func TestListFilteredRejectsBadPaging(t *testing.T) {
	db := newTestDB(t)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()

	if _, err := repo.ListFiltered(ctx, 1, "INBOX", 1000, cache.ListFilter{}, 0, 0); err == nil {
		t.Error("ListFiltered(limit 0) returned no error")
	}
	if _, err := repo.ListFiltered(ctx, 1, "INBOX", 1000, cache.ListFilter{}, 10, -1); err == nil {
		t.Error("ListFiltered(offset -1) returned no error")
	}
}

// TestSetFlagsAppliesOneBatch pins the bulk flag write the selection bar uses:
// every listed UID changes, an uncached UID is tolerated rather than an error,
// and an empty selection does no work.
func TestSetFlagsAppliesOneBatch(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "bulk-flags@example.org")
	seedSearchRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	n, err := repo.SetFlags(ctx, userID, "INBOX", 1000, []uint32{10, 12, 999}, cacheFlagFlagged, true)
	if err != nil {
		t.Fatalf("SetFlags(on): %v", err)
	}
	if n != 2 {
		t.Errorf("SetFlags matched %d rows, want 2 (uid 999 has no cached row)", n)
	}
	flagged, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{HasFlags: cacheFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered after set: %v", err)
	}
	if len(flagged) != 3 {
		t.Errorf("flagged rows = %d, want 3 after the batch", len(flagged))
	}

	n, err = repo.SetFlags(ctx, userID, "INBOX", 1000, []uint32{10, 12}, cacheFlagFlagged, false)
	if err != nil {
		t.Fatalf("SetFlags(off): %v", err)
	}
	if n != 2 {
		t.Errorf("SetFlags(off) matched %d rows, want 2", n)
	}
	flagged, err = repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{HasFlags: cacheFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered after clear: %v", err)
	}
	if got := sqliteFilteredUIDs(flagged); len(got) != 1 || got[0] != 11 {
		t.Errorf("flagged after clear = %v, want [11]", got)
	}

	n, err = repo.SetFlags(ctx, userID, "INBOX", 1000, nil, cacheFlagFlagged, true)
	if err != nil {
		t.Fatalf("SetFlags(empty): %v", err)
	}
	if n != 0 {
		t.Errorf("SetFlags(empty) matched %d rows, want 0", n)
	}
}

// TestSearchAllSpansMailboxesAndPages proves the cross-folder search: rows keep
// their own mailbox, the order is total across folders (newest first) and a page
// is one window of it.
func TestSearchAllSpansMailboxesAndPages(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "search-all@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	rows := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 10,
			Envelope:     searchEnvelope("Quarterly report", "Alice", "alice", "Bob", "bob"),
			InternalDate: base.Add(3 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "Sent", UIDValidity: 2000, UID: 5,
			Envelope:     searchEnvelope("Quarterly reply", "Me", "me", "Alice", "alice"),
			InternalDate: base.Add(2 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "Archive", UIDValidity: 3000, UID: 7,
			Envelope:     searchEnvelope("Old quarterly", "Carol", "carol", "Me", "me"),
			InternalDate: base.Add(1 * time.Hour),
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 11,
			Envelope:     searchEnvelope("Lunch", "Dave", "dave", "Me", "me"),
			InternalDate: base.Add(4 * time.Hour),
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert %s/%d: %v", e.Mailbox, e.UID, err)
		}
	}

	all, err := repo.SearchAll(ctx, userID, cache.SearchFilter{Subject: "quarterly"}, 10, 0)
	if err != nil {
		t.Fatalf("SearchAll: %v", err)
	}
	var mailboxes []string
	for _, e := range all {
		mailboxes = append(mailboxes, e.Mailbox)
	}
	if len(mailboxes) != 3 || mailboxes[0] != "INBOX" || mailboxes[1] != "Sent" || mailboxes[2] != "Archive" {
		t.Errorf("SearchAll mailboxes = %v, want [INBOX Sent Archive] newest first", mailboxes)
	}

	page, err := repo.SearchAll(ctx, userID, cache.SearchFilter{Subject: "quarterly"}, 1, 1)
	if err != nil {
		t.Fatalf("SearchAll page: %v", err)
	}
	if len(page) != 1 || page[0].Mailbox != "Sent" {
		t.Errorf("second page = %+v, want one row from Sent", page)
	}

	if _, err := repo.SearchAll(ctx, userID, cache.SearchFilter{}, 0, 0); err == nil {
		t.Error("SearchAll(limit 0) returned no error")
	}
	if _, err := repo.SearchAll(ctx, userID, cache.SearchFilter{}, 10, -1); err == nil {
		t.Error("SearchAll(offset -1) returned no error")
	}
}

// TestIndexInvalidateDropsTheRow proves a move can force the destination to
// cold-sync, and that invalidating an unsynced mailbox is not an error.
func TestIndexInvalidateDropsTheRow(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewIndexRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "invalidate@example.org")

	if err := repo.Update(ctx, cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10,
		HighestModSeq: 5, Exists: 9,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := repo.Invalidate(ctx, userID, "INBOX"); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}
	if _, err := repo.Get(ctx, userID, "INBOX"); !errors.Is(err, cache.ErrNotFound) {
		t.Errorf("Get after Invalidate = %v, want cache.ErrNotFound", err)
	}
	if err := repo.Invalidate(ctx, userID, "INBOX"); err != nil {
		t.Errorf("second Invalidate = %v, want no error", err)
	}
}

// TestSessionDeleteRemovesAndIsIdempotent pins logout: the row is gone, and a
// replayed delete (two tabs, or a retried request) is not an error.
func TestSessionDeleteRemovesAndIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewSessionRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "session-delete@example.org")

	if _, err := repo.Create(ctx, newSession("s1", userID)); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Delete(ctx, "s1"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := repo.Get(ctx, "s1"); err == nil {
		t.Error("Get after Delete returned a session")
	}
	if err := repo.Delete(ctx, "s1"); err != nil {
		t.Errorf("second Delete = %v, want no error", err)
	}
}

// TestPingReportsAHealthyDatabase proves the readiness probe's underlying call
// on an open database.
func TestPingReportsAHealthyDatabase(t *testing.T) {
	db := newTestDB(t)
	if err := db.Ping(t.Context()); err != nil {
		t.Errorf("Ping = %v, want nil", err)
	}
}

// TestListFilteredMatchesAttachmentVerdict is the SQLite half of the Attachments
// chip's regression guard: the verdict is the envelope document's
// has_attachment, so the criterion matches a row that carries it and skips one
// that does not, and the count agrees with the page.
func TestListFilteredMatchesAttachmentVerdict(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "filtered-attachments@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	withAttachment := bytes.Replace(
		searchEnvelope("Invoice with a PDF", "Alice Example", "alice", "Bob", "bob"),
		[]byte("{"), []byte(`{"has_attachment":true,`), 1)
	rows := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 20,
			Flags:        cacheFlagSeen,
			Envelope:     withAttachment,
			InternalDate: base.Add(time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 21,
			Flags:        cacheFlagSeen,
			Envelope:     searchEnvelope("Plain note", "Carol Example", "carol", "Bob", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Attachments: true}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(attachments): %v", err)
	}
	if uids := sqliteFilteredUIDs(got); len(uids) != 1 || uids[0] != 20 {
		t.Errorf("attachment filter uids = %v, want [20]", uids)
	}

	n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, cache.ListFilter{Attachments: true})
	if err != nil {
		t.Fatalf("CountFiltered(attachments): %v", err)
	}
	if n != 1 {
		t.Errorf("attachment count = %d, want 1", n)
	}
}

// TestListFilteredPageCountsOnePass is the SQLite half of the one-pass page and
// count: 25 matching rows at page size 10, so a total that tracked LIMIT (10)
// or the rows a page happened to return (0 past the end) is visible.
func TestListFilteredPageCountsOnePass(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "filtered-page@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for i := range 25 {
		e := cache.Envelope{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: uint32(100 + i),
			Envelope:     searchEnvelope("Invoice "+strconv.Itoa(i), "Alice Example", "alice", "Bob", "bob"),
			InternalDate: base.Add(time.Duration(i) * time.Minute),
		}
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
	f := cache.ListFilter{Text: "invoice"}

	full, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, f, 50, 0)
	if err != nil {
		t.Fatalf("ListFiltered: %v", err)
	}
	if len(full) != 25 {
		t.Fatalf("ListFiltered returned %d rows, want 25", len(full))
	}

	cases := []struct {
		name         string
		limit        int
		offset       int
		wantRows     int
		wantMatching int
	}{
		{"first page", 10, 0, 10, 25},
		{"last partial page", 10, 20, 5, 25},
		{"past the end", 10, 25, 0, 25},
		{"well past the end", 10, 40, 0, 25},
	}
	for _, tc := range cases {
		page, err := repo.ListFilteredPage(ctx, userID, "INBOX", 1000, f, tc.limit, tc.offset)
		if err != nil {
			t.Fatalf("%s: ListFilteredPage: %v", tc.name, err)
		}
		if len(page.Envelopes) != tc.wantRows {
			t.Errorf("%s: rows = %d, want %d", tc.name, len(page.Envelopes), tc.wantRows)
		}
		if page.Matching != tc.wantMatching {
			t.Errorf("%s: matching = %d, want %d", tc.name, page.Matching, tc.wantMatching)
		}
		start := min(tc.offset, len(full))
		want := sqliteFilteredUIDs(full[start : start+tc.wantRows])
		if got := sqliteFilteredUIDs(page.Envelopes); !slices.Equal(got, want) {
			t.Errorf("%s: uids = %v, want %v (order must match ListFiltered)", tc.name, got, want)
		}
	}

	empty, err := repo.ListFilteredPage(ctx, userID, "INBOX", 1000, cache.ListFilter{Text: "absent"}, 10, 0)
	if err != nil {
		t.Fatalf("ListFilteredPage(no match): %v", err)
	}
	if len(empty.Envelopes) != 0 || empty.Matching != 0 {
		t.Errorf("no match: rows = %d, matching = %d, want 0 and 0", len(empty.Envelopes), empty.Matching)
	}
}
