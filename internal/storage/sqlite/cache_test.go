package sqlite

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/cache"
)

// cache flag bits, mirroring internal/imap's FlagSeen/FlagFlagged.
const (
	cacheFlagSeen    int32 = 1 << 0
	cacheFlagFlagged int32 = 1 << 3
)

// envelopeFor builds an envelope row with distinct field values so a
// round-trip can prove each column survives.
func envelopeFor(userID int64, mailbox string, uidValidity, uid uint32, internalDate time.Time) cache.Envelope {
	return cache.Envelope{
		UserID:       userID,
		Mailbox:      mailbox,
		UIDValidity:  uidValidity,
		UID:          uid,
		Flags:        9, // seen|flagged
		Envelope:     []byte(`{"subject":"hello","from":"alice@example.test"}`),
		ModSeq:       123456789,
		Size:         4096,
		InternalDate: internalDate,
	}
}

// TestIndexRepositoryGetMissing pins the not-found contract.
func TestIndexRepositoryGetMissing(t *testing.T) {
	db := newTestDB(t)
	repo := NewIndexRepository(db)
	if _, err := repo.Get(t.Context(), 1, "INBOX"); !errors.Is(err, cache.ErrNotFound) {
		t.Errorf("Get(missing) error = %v, want cache.ErrNotFound", err)
	}
}

// TestIndexRepositoryUpdateIsIdempotent pins the mailbox_index upsert: a second
// update replaces the sync values rather than inserting a second row.
func TestIndexRepositoryUpdateIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewIndexRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "index@example.org")

	first := cache.MailboxState{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 10,
		HighestModSeq: 5, Exists: 9, Syncing: true,
	}
	if err := repo.Update(ctx, first); err != nil {
		t.Fatalf("first Update: %v", err)
	}
	second := first
	second.UIDNext = 20
	second.Exists = 19
	second.Syncing = false
	if err := repo.Update(ctx, second); err != nil {
		t.Fatalf("second Update: %v", err)
	}

	got, err := repo.Get(ctx, userID, "INBOX")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != second {
		t.Errorf("state = %+v, want %+v", got, second)
	}
}

// TestEnvelopeUpsertIsIdempotent pins the composite key: a repeated upsert
// updates the existing row instead of duplicating it.
func TestEnvelopeUpsertIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "envelopes@example.org")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	first := envelopeFor(userID, "INBOX", 1000, 10, when)
	if err := repo.Upsert(ctx, first); err != nil {
		t.Fatalf("first Upsert: %v", err)
	}
	second := first
	second.Envelope = []byte(`{"subject":"updated"}`)
	second.Flags = 1
	second.ModSeq = 2
	second.Size = 99
	if err := repo.Upsert(ctx, second); err != nil {
		t.Fatalf("second Upsert: %v", err)
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("List returned %d rows, want 1", len(got))
	}
	if got[0].Flags != 1 || got[0].ModSeq != 2 || got[0].Size != 99 {
		t.Errorf("row = %+v, want the second upsert's values", got[0])
	}
	if string(got[0].Envelope) != `{"subject":"updated"}` {
		t.Errorf("envelope = %s, want the second upsert's JSON", got[0].Envelope)
	}
}

// TestEnvelopeListOrdersByInternalDateDescending pins the list order, including
// that a NULL INTERNALDATE sorts after every dated row.
func TestEnvelopeListOrdersByInternalDateDescending(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "ordering@example.org")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	rows := []cache.Envelope{
		envelopeFor(userID, "INBOX", 1000, 10, base),
		envelopeFor(userID, "INBOX", 1000, 11, base.Add(time.Hour)),
		envelopeFor(userID, "INBOX", 1000, 12, time.Time{}), // no INTERNALDATE
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("Upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 50, 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []uint32{11, 10, 12}
	if len(got) != len(want) {
		t.Fatalf("List returned %d rows, want %d", len(got), len(want))
	}
	for i, uid := range want {
		if got[i].UID != uid {
			t.Errorf("row %d uid = %d, want %d (newest first, NULL last)", i, got[i].UID, uid)
		}
	}

	// The undated row scans back as the zero time, not year 1.
	if !got[2].InternalDate.IsZero() {
		t.Errorf("undated row InternalDate = %v, want the zero time", got[2].InternalDate)
	}
	if count, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || count != 3 {
		t.Errorf("Count = (%d, %v), want (3, nil)", count, err)
	}
}

// TestEnvelopeUpsertBatchIsIdempotent pins that a batch upsert replaces
// same-key rows exactly like the single-row upsert.
func TestEnvelopeUpsertBatchIsIdempotent(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "batch@example.org")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	batch := []cache.Envelope{
		envelopeFor(userID, "INBOX", 1000, 10, when),
		envelopeFor(userID, "INBOX", 1000, 11, when),
	}
	if err := repo.UpsertBatch(ctx, batch); err != nil {
		t.Fatalf("first UpsertBatch: %v", err)
	}
	if err := repo.UpsertBatch(ctx, batch); err != nil {
		t.Fatalf("second UpsertBatch: %v", err)
	}
	if count, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || count != 2 {
		t.Errorf("Count = (%d, %v), want (2, nil)", count, err)
	}
	if err := repo.UpsertBatch(ctx, nil); err != nil {
		t.Errorf("empty UpsertBatch: %v", err)
	}
}

// TestEnvelopeSetFlagAndDelete pins the bitwise flag update and the delete.
func TestEnvelopeSetFlagAndDelete(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "flags@example.org")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	e := envelopeFor(userID, "INBOX", 1000, 10, when)
	e.Flags = cacheFlagSeen
	if err := repo.Upsert(ctx, e); err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 10, cacheFlagFlagged, true); err != nil {
		t.Fatalf("SetFlag on: %v", err)
	}
	got, err := repo.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got[0].Flags != cacheFlagSeen|cacheFlagFlagged {
		t.Errorf("flags = %d, want seen|flagged", got[0].Flags)
	}
	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 10, cacheFlagSeen, false); err != nil {
		t.Fatalf("SetFlag off: %v", err)
	}
	got, err = repo.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if got[0].Flags != cacheFlagFlagged {
		t.Errorf("flags = %d, want only flagged", got[0].Flags)
	}

	if err := repo.Delete(ctx, userID, "INBOX", 1000, 10); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := repo.Delete(ctx, userID, "INBOX", 1000, 10); err != nil {
		t.Errorf("Delete idempotent: %v", err)
	}
	if count, _ := repo.Count(ctx, userID, "INBOX", 1000); count != 0 {
		t.Errorf("Count after delete = %d, want 0", count)
	}
}

// TestEnvelopeDeleteMailboxIgnoresUIDValidity pins the whole-mailbox wipe.
func TestEnvelopeDeleteMailboxIgnoresUIDValidity(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "wipe@example.org")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for _, uid := range []uint32{10, 11} {
		if err := repo.Upsert(ctx, envelopeFor(userID, "INBOX", 1000, uid, when)); err != nil {
			t.Fatalf("Upsert: %v", err)
		}
	}
	if err := repo.Upsert(ctx, envelopeFor(userID, "INBOX", 2000, 12, when)); err != nil {
		t.Fatalf("Upsert stale: %v", err)
	}

	n, err := repo.DeleteMailbox(ctx, userID, "INBOX")
	if err != nil {
		t.Fatalf("DeleteMailbox: %v", err)
	}
	if n != 3 {
		t.Errorf("deleted = %d, want 3 (both UIDVALIDITYs)", n)
	}
}

// searchEnvelope builds a valid envelope JSON document with address arrays.
func searchEnvelope(subject, fromName, fromMailbox, toName, toMailbox string) []byte {
	return fmt.Appendf(nil,
		`{"subject":%q,"from":[{"name":%q,"mailbox":%q,"host":"example.test"}],"to":[{"name":%q,"mailbox":%q,"host":"example.test"}]}`,
		subject, fromName, fromMailbox, toName, toMailbox)
}

// seedSearchRows stores a small, fixed set of envelopes for the search tests.
func seedSearchRows(t *testing.T, repo *EnvelopeRepository, userID int64, uidValidity uint32, base time.Time) {
	t.Helper()
	rows := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 10,
			Flags:        cacheFlagSeen,
			Envelope:     searchEnvelope("Quarterly report", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(1 * time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 11,
			Flags:        cacheFlagSeen | cacheFlagFlagged,
			Envelope:     searchEnvelope("Weekly sync notes", "Carol Example", "carol", "Bob Example", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 12,
			Flags:        0,
			Envelope:     searchEnvelope("Unrelated invoice", "Dave Example", "dave", "Erin Example", "erin"),
			InternalDate: base.Add(3 * time.Hour), Size: 300,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(t.Context(), e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
}

// TestEnvelopeSearchPartialWordMatches is the regression guard for the change
// from the substr scan to the trigram index: a term that is only part of a word
// ("exam" inside "example.test", "eport" inside "report") must still match. A
// whole-token index (unicode61) would drop these.
func TestEnvelopeSearchPartialWordMatches(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "partial@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	for _, tc := range []struct {
		name   string
		filter cache.SearchFilter
		want   []uint32
	}{
		{"from partial word", cache.SearchFilter{From: "exam"}, []uint32{12, 11, 10}},
		{"subject partial word", cache.SearchFilter{Subject: "eport"}, []uint32{10}},
		{"subject mid-word", cache.SearchFilter{Subject: "port"}, []uint32{10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.Search(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			uids := make([]uint32, 0, len(got))
			for _, e := range got {
				uids = append(uids, e.UID)
			}
			if !slices.Equal(uids, tc.want) {
				t.Fatalf("uids = %v, want %v", uids, tc.want)
			}
		})
	}
}

// TestEnvelopeSearchShortTermFallsBackToScan covers the criteria the trigram
// index cannot answer: a term shorter than three characters has no trigram, so
// Search must fall back to the JSON scan and still match it as a substring.
func TestEnvelopeSearchShortTermFallsBackToScan(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "shortterm@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	// "po" is a substring of "report" but too short to index; "bo" of "bob".
	subject, err := repo.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{Subject: "po"}, 50, 0)
	if err != nil {
		t.Fatalf("short subject search: %v", err)
	}
	if len(subject) != 1 || subject[0].UID != 10 {
		t.Fatalf("short subject search = %+v, want only uid 10", subject)
	}
	to, err := repo.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{To: "bo"}, 50, 0)
	if err != nil {
		t.Fatalf("short to search: %v", err)
	}
	if len(to) != 2 || to[0].UID != 11 || to[1].UID != 10 {
		t.Fatalf("short to search = %+v, want uids 11, 10", to)
	}
}

// TestEnvelopeSearchIndexTracksWrites pins the trigger maintenance: a chnaged
// envelope replaces its index row, a deleted one is gone, and a flag change is
// visible to the flag filter without reindexing the text.
func TestEnvelopeSearchIndexTracksWrites(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "track@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	search := func(f cache.SearchFilter) []uint32 {
		t.Helper()
		got, err := repo.Search(ctx, userID, "INBOX", 1000, f, 50, 0)
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		uids := make([]uint32, 0, len(got))
		for _, e := range got {
			uids = append(uids, e.UID)
		}
		return uids
	}

	// A re-upsert with a new subject drops the old text from the index.
	e := cache.Envelope{
		UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UID: 10,
		Flags: cacheFlagSeen, Envelope: searchEnvelope("Island holiday", "Alice Example", "alice", "Bob Example", "bob"),
		InternalDate: base.Add(time.Hour), Size: 100,
	}
	if err := repo.Upsert(ctx, e); err != nil {
		t.Fatalf("re-upsert: %v", err)
	}
	if got := search(cache.SearchFilter{Subject: "report"}); len(got) != 0 {
		t.Errorf("search for the replaced subject = %v, want none", got)
	}
	if got := search(cache.SearchFilter{Subject: "holiday"}); len(got) != 1 || got[0] != 10 {
		t.Errorf("search for the new subject = %v, want [10]", got)
	}

	// Deleting an envelope removes it from a later search.
	if err := repo.Delete(ctx, userID, "INBOX", 1000, 11); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := search(cache.SearchFilter{Subject: "sync"}); len(got) != 0 {
		t.Errorf("search for a deleted envelope's subject = %v, want none", got)
	}
	// DeleteMailbox empties the index for the mailbox.
	if _, err := repo.DeleteMailbox(ctx, userID, "INBOX"); err != nil {
		t.Fatalf("DeleteMailbox: %v", err)
	}
	if got := search(cache.SearchFilter{Subject: "holiday"}); len(got) != 0 {
		t.Errorf("search after DeleteMailbox = %v, want none", got)
	}

	// A flag change moves a row in and out of the flag-filtered result without
	// touching the text index.
	seedSearchRows(t, repo, userID, 1000, base)
	if got := search(cache.SearchFilter{NotFlags: cacheFlagSeen}); len(got) != 1 || got[0] != 12 {
		t.Fatalf("unread before flag change = %v, want [12]", got)
	}
	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 12, cacheFlagSeen, true); err != nil {
		t.Fatalf("SetFlag: %v", err)
	}
	if got := search(cache.SearchFilter{NotFlags: cacheFlagSeen}); len(got) != 0 {
		t.Errorf("unread after marking uid 12 seen = %v, want none", got)
	}
	// The text index is untouched by the flag write.
	if got := search(cache.SearchFilter{Subject: "invoice"}); len(got) != 1 || got[0] != 12 {
		t.Errorf("subject search after flag change = %v, want [12]", got)
	}
}

// TestRebuildSearchIndexReproducesIndex clears the index behind the
// repository's back and proves RebuildSearchIndex reconstructs it from
// envelope_cache.
func TestRebuildSearchIndexReproducesIndex(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "rebuild@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	uids := func(f cache.SearchFilter) []uint32 {
		t.Helper()
		got, err := repo.Search(ctx, userID, "INBOX", 1000, f, 50, 0)
		if err != nil {
			t.Fatalf("Search: %v", err)
		}
		out := make([]uint32, 0, len(got))
		for _, e := range got {
			out = append(out, e.UID)
		}
		return out
	}

	before := uids(cache.SearchFilter{From: "carol"})
	if _, err := db.sql().ExecContext(ctx, `DELETE FROM envelope_fts`); err != nil {
		t.Fatalf("clear index: %v", err)
	}
	if got := uids(cache.SearchFilter{From: "carol"}); len(got) != 0 {
		t.Fatalf("search with a cleared index = %v, want none", got)
	}
	if err := repo.RebuildSearchIndex(ctx); err != nil {
		t.Fatalf("RebuildSearchIndex: %v", err)
	}
	if got := uids(cache.SearchFilter{From: "carol"}); !slices.Equal(got, before) {
		t.Errorf("search after rebuild = %v, want the pre-rebuild %v", got, before)
	}
}

// TestEnvelopeSearchMatchesFields pins subject (case-insensitive), from and to
// address matching, and exclusion of an unmatched row.
func TestEnvelopeSearchMatchesFields(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "searcher@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	cases := []struct {
		name   string
		filter cache.SearchFilter
		want   []uint32
	}{
		{"subject substring", cache.SearchFilter{Subject: "report"}, []uint32{10}},
		{"subject case-insensitive", cache.SearchFilter{Subject: "REPORT"}, []uint32{10}},
		{"subject no match", cache.SearchFilter{Subject: "absent"}, nil},
		{"from display name", cache.SearchFilter{From: "carol"}, []uint32{11}},
		{"from address domain", cache.SearchFilter{From: "example.test"}, []uint32{12, 11, 10}},
		{"to address", cache.SearchFilter{To: "bob"}, []uint32{11, 10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.Search(ctx, userID, "INBOX", 1000, tc.filter, 50, 0)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			uids := make([]uint32, 0, len(got))
			for _, e := range got {
				uids = append(uids, e.UID)
			}
			if len(uids) != len(tc.want) {
				t.Fatalf("uids = %v, want %v", uids, tc.want)
			}
			for i := range uids {
				if uids[i] != tc.want[i] {
					t.Fatalf("uids = %v, want %v (newest first)", uids, tc.want)
				}
			}
		})
	}
}

// TestEnvelopeSearchDateRange proves the INTERNALDATE bounds are
// inclusive/exclusive as documented.
func TestEnvelopeSearchDateRange(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "dater@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	got, err := repo.Search(ctx, userID, "INBOX", 1000,
		cache.SearchFilter{Since: base.Add(2 * time.Hour), Before: base.Add(3 * time.Hour)}, 50, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 1 || got[0].UID != 11 {
		t.Fatalf("date-range search = %+v, want only uid 11", got)
	}
}

// TestEnvelopeSearchFlags proves the flag bitmask criteria.
func TestEnvelopeSearchFlags(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "flagsearch@example.org")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	unread, err := repo.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{NotFlags: cacheFlagSeen}, 50, 0)
	if err != nil {
		t.Fatalf("search unread: %v", err)
	}
	if len(unread) != 1 || unread[0].UID != 12 {
		t.Fatalf("unread search = %+v, want only uid 12", unread)
	}
	flagged, err := repo.Search(ctx, userID, "INBOX", 1000, cache.SearchFilter{HasFlags: cacheFlagFlagged}, 50, 0)
	if err != nil {
		t.Fatalf("search flagged: %v", err)
	}
	if len(flagged) != 1 || flagged[0].UID != 11 {
		t.Fatalf("flagged search = %+v, want only uid 11", flagged)
	}
}

// TestRenderCacheRoundTrip pins the render cache, including the UIDVALIDITY
// fold and the miss when the mailbox has no index row.
func TestRenderCacheRoundTrip(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	index := NewIndexRepository(db)
	repo := NewRenderRepository(db)
	ctx := t.Context()
	userID := newUser(t, st, "render@example.org")

	key := cache.RenderKey{UserID: userID, Mailbox: "INBOX", UID: 10, SanitizeVersion: 1}
	if err := repo.Put(ctx, key, cache.RenderEntry{Body: "<p>hi</p>", Blocked: true}); err != nil {
		t.Fatalf("Put without index row: %v", err)
	}
	if _, ok, err := repo.Get(ctx, key); err != nil || ok {
		t.Fatalf("Get without index row = (ok=%v, err=%v), want a miss", ok, err)
	}

	if err := index.Update(ctx, cache.MailboxState{UserID: userID, Mailbox: "INBOX", UIDValidity: 1000, UIDNext: 11, Exists: 1}); err != nil {
		t.Fatalf("Update index: %v", err)
	}
	want := cache.RenderEntry{Body: "<p>hi</p>", Blocked: true}
	if err := repo.Put(ctx, key, want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, ok, err := repo.Get(ctx, key)
	if err != nil || !ok {
		t.Fatalf("Get = (ok=%v, err=%v), want a hit", ok, err)
	}
	if got != want {
		t.Errorf("entry = %+v, want %+v", got, want)
	}

	// A different images_allowed is a different key.
	other := key
	other.ImagesAllowed = true
	if _, ok, err := repo.Get(ctx, other); err != nil || ok {
		t.Errorf("Get(other images_allowed) = (ok=%v, err=%v), want a miss", ok, err)
	}

	// A UIDVALIDITY bump under the same mailbox makes every older render
	// unreachable.
	if err := index.Update(ctx, cache.MailboxState{UserID: userID, Mailbox: "INBOX", UIDValidity: 2000, UIDNext: 11, Exists: 1}); err != nil {
		t.Fatalf("Update index bumped: %v", err)
	}
	if _, ok, err := repo.Get(ctx, key); err != nil || ok {
		t.Errorf("Get after UIDVALIDITY bump = (ok=%v, err=%v), want a miss", ok, err)
	}
}
