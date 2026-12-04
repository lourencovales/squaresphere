package cache

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// Cache flag bits, mirroring internal/imap's FlagSeen/FlagFlagged.
const (
	testFlagSeen    int32 = 1 << 0
	testFlagFlagged int32 = 1 << 3
)

// seedFilteredRows stores three INBOX messages whose subjects and sender names
// differ, so the quick filter's OR (subject or sender) is distinguishable from
// either half alone.
func seedFilteredRows(t *testing.T, repo *EnvelopeRepository, userID int64, uidValidity uint32, base time.Time) {
	t.Helper()
	rows := []Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 10,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("Quarterly invoice", "Alice Example", "alice", "Bob", "bob"),
			InternalDate: base.Add(1 * time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 11,
			Flags:        testFlagSeen | testFlagFlagged,
			Envelope:     searchEnvelope("Weekly sync", "Carol Invoice", "carol", "Bob", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 12,
			Flags:        0,
			Envelope:     searchEnvelope("Unrelated note", "Dave Example", "dave", "Erin", "erin"),
			InternalDate: base.Add(3 * time.Hour), Size: 300,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(t.Context(), e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
}

func filteredUIDs(rows []Envelope) []uint32 {
	out := make([]uint32, len(rows))
	for i, r := range rows {
		out[i] = r.UID
	}
	return out
}

// TestEnvelopeListFilteredMatchesSubjectOrSender proves the quick filter's one
// field is the OR of the two places the UI says it searches: a term found only
// in a sender's display name must match, and so must one only in the subject.
func TestEnvelopeListFilteredMatchesSubjectOrSender(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered")
	seedFilteredRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	rows, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{Text: "INVOICE"}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered: %v", err)
	}
	if got := filteredUIDs(rows); len(got) != 2 || got[0] != 11 || got[1] != 10 {
		t.Errorf("filtered uids = %v, want [11 10] (subject match then sender match, newest first)", got)
	}

	count, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, ListFilter{Text: "invoice"})
	if err != nil {
		t.Fatalf("CountFiltered: %v", err)
	}
	if count != len(rows) {
		t.Errorf("CountFiltered = %d, want %d (the count and the page must agree)", count, len(rows))
	}
}

// TestEnvelopeListFilteredHonoursFlags proves the chips narrow the page by the
// flag bitmask, including the "without this flag" half.
func TestEnvelopeListFilteredHonoursFlags(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered-flags")
	seedFilteredRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	flagged, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{HasFlags: testFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(flagged): %v", err)
	}
	if got := filteredUIDs(flagged); len(got) != 1 || got[0] != 11 {
		t.Errorf("flagged uids = %v, want [11]", got)
	}

	unseen, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{NotFlags: testFlagSeen}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(unseen): %v", err)
	}
	if got := filteredUIDs(unseen); len(got) != 1 || got[0] != 12 {
		t.Errorf("unseen uids = %v, want [12]", got)
	}

	n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, ListFilter{NotFlags: testFlagSeen})
	if err != nil {
		t.Fatalf("CountFiltered(unseen): %v", err)
	}
	if n != 1 {
		t.Errorf("unseen count = %d, want 1", n)
	}
}

// TestEnvelopeListFilteredRejectsBadPaging pins the guard the handler relies on
// to turn a malformed page request into an error instead of a huge query.
func TestEnvelopeListFilteredRejectsBadPaging(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered-paging")

	if _, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{}, 0, 0); err == nil {
		t.Error("ListFiltered(limit 0) returned no error")
	}
	if _, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{}, 10, -1); err == nil {
		t.Error("ListFiltered(offset -1) returned no error")
	}
}

// TestEnvelopeSetFlagsAppliesOneBatch pins the bulk flag write the selection bar
// uses: every listed UID changes, a UID with no cached row is tolerated, and an
// empty selection does no work.
func TestEnvelopeSetFlagsAppliesOneBatch(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "bulk-flags")
	seedFilteredRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	n, err := repo.SetFlags(ctx, userID, "INBOX", 1000, []uint32{10, 12, 999}, testFlagFlagged, true)
	if err != nil {
		t.Fatalf("SetFlags(on): %v", err)
	}
	if n != 2 {
		t.Errorf("SetFlags matched %d rows, want 2 (uid 999 has no cached row)", n)
	}
	flagged, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{HasFlags: testFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered after set: %v", err)
	}
	if len(flagged) != 3 {
		t.Errorf("flagged rows = %d, want 3 after the batch", len(flagged))
	}

	n, err = repo.SetFlags(ctx, userID, "INBOX", 1000, []uint32{10, 12}, testFlagFlagged, false)
	if err != nil {
		t.Fatalf("SetFlags(off): %v", err)
	}
	if n != 2 {
		t.Errorf("SetFlags(off) matched %d rows, want 2", n)
	}
	flagged, err = repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{HasFlags: testFlagFlagged}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered after clear: %v", err)
	}
	if got := filteredUIDs(flagged); len(got) != 1 || got[0] != 11 {
		t.Errorf("flagged after clear = %v, want [11]", got)
	}

	n, err = repo.SetFlags(ctx, userID, "INBOX", 1000, nil, testFlagFlagged, true)
	if err != nil {
		t.Fatalf("SetFlags(empty): %v", err)
	}
	if n != 0 {
		t.Errorf("SetFlags(empty) matched %d rows, want 0", n)
	}
}

// TestIndexInvalidateDropsTheRowAndIsIdempotent proves a move can force the
// destination to cold-sync: the row is gone, and invalidating again is not an
// error because the mailbox may never have been synced.
func TestIndexInvalidateDropsTheRowAndIsIdempotent(t *testing.T) {
	pool := testPool(t)
	repo := NewIndexRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "invalidate")

	if err := repo.Update(ctx, MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10,
		HighestModSeq: 5, Exists: 9,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := repo.Invalidate(ctx, userID, "INBOX"); err != nil {
		t.Fatalf("Invalidate: %v", err)
	}
	if _, err := repo.Get(ctx, userID, "INBOX"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Invalidate = %v, want ErrNotFound", err)
	}
	if err := repo.Invalidate(ctx, userID, "INBOX"); err != nil {
		t.Errorf("second Invalidate = %v, want no error", err)
	}
}

// TestEnvelopeSearchAllSpansMailboxesAndPages proves the cross-folder search:
// rows keep their own mailbox, the order is total across folders (newest first,
// then uid, then mailbox) and a page is one window of it.
func TestEnvelopeSearchAllSpansMailboxesAndPages(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "search-all")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	rows := []Envelope{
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

	all, err := repo.SearchAll(ctx, userID, SearchFilter{Subject: "quarterly"}, 10, 0)
	if err != nil {
		t.Fatalf("SearchAll: %v", err)
	}
	var got []string
	for _, e := range all {
		got = append(got, e.Mailbox)
	}
	if len(got) != 3 || got[0] != "INBOX" || got[1] != "Sent" || got[2] != "Archive" {
		t.Errorf("SearchAll mailboxes = %v, want [INBOX Sent Archive] newest first", got)
	}
	if all[0].Mailbox != "INBOX" || all[0].UID != 10 {
		t.Errorf("first row = %s/%d, want INBOX/10", all[0].Mailbox, all[0].UID)
	}

	page, err := repo.SearchAll(ctx, userID, SearchFilter{Subject: "quarterly"}, 1, 1)
	if err != nil {
		t.Fatalf("SearchAll page: %v", err)
	}
	if len(page) != 1 || page[0].Mailbox != "Sent" {
		t.Errorf("second page = %+v, want one row from Sent", page)
	}

	if _, err := repo.SearchAll(ctx, userID, SearchFilter{}, 0, 0); err == nil {
		t.Error("SearchAll(limit 0) returned no error")
	}
	if _, err := repo.SearchAll(ctx, userID, SearchFilter{}, 10, -1); err == nil {
		t.Error("SearchAll(offset -1) returned no error")
	}
}

// TestEnvelopeListFilteredMatchesAttachmentVerdict is the regression guard for
// the Attachments chip returning nothing: the verdict is the envelope document's
// has_attachment, which sync writes, and the filter reads it there rather than
// from a flag bit no writer ever set. A message the classifier called an
// attachment must come back, and one it did not must not — the criterion is in
// the join between the filter and the stored row, so this test spans it.
func TestEnvelopeListFilteredMatchesAttachmentVerdict(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered-attachments")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	withAttachment := searchEnvelope("Invoice with a PDF", "Alice Example", "alice", "Bob", "bob")
	withAttachment = bytes.Replace(withAttachment, []byte("{"), []byte(`{"has_attachment":true,`), 1)
	rows := []Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 20,
			Flags:        testFlagSeen,
			Envelope:     withAttachment,
			InternalDate: base.Add(time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 21,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("Plain note", "Carol Example", "carol", "Bob", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{Attachments: true}, 10, 0)
	if err != nil {
		t.Fatalf("ListFiltered(attachments): %v", err)
	}
	if uids := filteredUIDs(got); len(uids) != 1 || uids[0] != 20 {
		t.Errorf("attachment filter uids = %v, want [20] (the row whose verdict is true)", uids)
	}

	n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, ListFilter{Attachments: true})
	if err != nil {
		t.Fatalf("CountFiltered(attachments): %v", err)
	}
	if n != 1 {
		t.Errorf("attachment count = %d, want 1", n)
	}
}

// TestEnvelopeListFilteredTextIsLiteral pins what the quick filter's one field
// matches, because the Postgres predicate that answers it (strpos on a lowered
// subject and sender, internal/cache/envelopes.go listFilterConds) is the part
// of the search path a performance rewrite is most likely to touch. A
// LIKE/ILIKE form reads % and _ as wildcards and \ as an escape, so a search
// for "50%" would start matching "5075" — a wider result set is a regression
// whether or not it is faster. Case is folded today and diacritics are not;
// both are pinned here so a rewrite that changes either fails a test.
func TestEnvelopeListFilteredTextIsLiteral(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered-literal")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	rows := []Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 30,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("Budget 50% off", "Ana Example", "ana", "Bob", "bob"),
			InternalDate: base.Add(1 * time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 31,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("Budget 5075", "Bruno Example", "bruno", "Bob", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 32,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("file_name.txt", "Carla Example", "carla", "Bob", "bob"),
			InternalDate: base.Add(3 * time.Hour), Size: 300,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 33,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope(`path x\y on disk`, "Diogo Example", "diogo", "Bob", "bob"),
			InternalDate: base.Add(4 * time.Hour), Size: 400,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 34,
			Flags:        testFlagSeen,
			Envelope:     searchEnvelope("AÇÃO necessária", "Eva Example", "eva", "Bob", "bob"),
			InternalDate: base.Add(5 * time.Hour), Size: 500,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	cases := []struct {
		name string
		text string
		want []uint32
	}{
		{"newest first", "budget", []uint32{31, 30}},
		{"percent is literal", "50%", []uint32{30}},
		{"underscore is literal", "file_name", []uint32{32}},
		{"backslash is literal", `x\y`, []uint32{33}},
		{"case is folded", "aÇÃo", []uint32{34}},
		{"diacritics are not folded", "acao", nil},
	}
	for _, tc := range cases {
		got, err := repo.ListFiltered(ctx, userID, "INBOX", 1000, ListFilter{Text: tc.text}, 10, 0)
		if err != nil {
			t.Fatalf("%s: ListFiltered: %v", tc.name, err)
		}
		if uids := filteredUIDs(got); !slices.Equal(uids, tc.want) {
			t.Errorf("%s: text %q matched %v, want %v", tc.name, tc.text, uids, tc.want)
		}
		n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, ListFilter{Text: tc.text})
		if err != nil {
			t.Fatalf("%s: CountFiltered: %v", tc.name, err)
		}
		if n != len(tc.want) {
			t.Errorf("%s: text %q counted %d, want %d", tc.name, tc.text, n, len(tc.want))
		}
	}
}

// TestEnvelopeListFilteredPageCountsOnePass pins the one-pass page and count: a
// windowed count is the predicate's whole match count, not the page size, and
// it survives an empty page and an offset past the end. The corpus is 25
// matching rows at a page size of 10, so a total that tracked LIMIT would read
// 10 and one that only counted rows returned would read 0 on the last page.
func TestEnvelopeListFilteredPageCountsOnePass(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "filtered-page")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	for i := range 25 {
		e := Envelope{
			UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: uint32(100 + i),
			Envelope:     searchEnvelope("Invoice "+fmt.Sprint(i), "Alice Example", "alice", "Bob", "bob"),
			InternalDate: base.Add(time.Duration(i) * time.Minute),
		}
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
	f := ListFilter{Text: "invoice"}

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
		if got, want := filteredUIDs(page.Envelopes), filteredUIDs(full[start:start+tc.wantRows]); !slices.Equal(got, want) {
			t.Errorf("%s: uids = %v, want %v (order must match ListFiltered)", tc.name, got, want)
		}
	}

	// A filter that matches nothing: no rows carry a window value, so the total
	// must come from the fallback count and be 0 rather than absent.
	empty, err := repo.ListFilteredPage(ctx, userID, "INBOX", 1000, ListFilter{Text: "absent"}, 10, 0)
	if err != nil {
		t.Fatalf("ListFilteredPage(no match): %v", err)
	}
	if len(empty.Envelopes) != 0 || empty.Matching != 0 {
		t.Errorf("no match: rows = %d, matching = %d, want 0 and 0", len(empty.Envelopes), empty.Matching)
	}

	// A whole-corpus page agrees with CountFiltered, so the one-pass total and
	// the standalone count cannot drift.
	whole, err := repo.ListFilteredPage(ctx, userID, "INBOX", 1000, f, 100, 0)
	if err != nil {
		t.Fatalf("ListFilteredPage(whole): %v", err)
	}
	if n, err := repo.CountFiltered(ctx, userID, "INBOX", 1000, f); err != nil || whole.Matching != n {
		t.Errorf("whole page matching = %d, CountFiltered = %d (err %v), want equal", whole.Matching, n, err)
	}
}
