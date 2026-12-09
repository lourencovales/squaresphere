package cache

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// envelopeFor builds an envelope row with distinct field values so a
// round-trip can prove each column survives.
func envelopeFor(userID int64, mailbox string, uidValidity, uid uint32, internalDate time.Time) Envelope {
	return Envelope{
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

// TestEnvelopeRepositoryUpsertAndList stores two messages and lists them back
// with every field intact.
func TestEnvelopeRepositoryUpsertAndList(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	older := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	newer := older.Add(time.Hour)
	for _, e := range []Envelope{
		envelopeFor(userID, "INBOX", 1000, 10, older),
		envelopeFor(userID, "INBOX", 1000, 11, newer),
	} {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("list returned %d rows, want 2", len(got))
	}
	single, err := repo.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		t.Fatalf("list single: %v", err)
	}
	if len(single) != 1 {
		t.Fatalf("list single returned %d rows, want 1", len(single))
	}
	if single[0].UID != 11 {
		t.Errorf("newest uid = %d, want 11", single[0].UID)
	}
	if single[0].Flags != 9 {
		t.Errorf("flags = %d, want 9", single[0].Flags)
	}
	if single[0].ModSeq != 123456789 {
		t.Errorf("modseq = %d, want 123456789", single[0].ModSeq)
	}
	if single[0].Size != 4096 {
		t.Errorf("size = %d, want 4096", single[0].Size)
	}
	if !single[0].InternalDate.Equal(newer) {
		t.Errorf("internaldate = %v, want %v", single[0].InternalDate, newer)
	}
	assertSameJSON(t, single[0].Envelope, []byte(`{"subject":"hello","from":"alice@example.test"}`))
}

// TestEnvelopeRepositoryUpsertOverwritesCompositeKey proves the
// (user_id, mailbox, uidvalidity, uid) key is unique: a repeated upsert
// updates the existing row.
func TestEnvelopeRepositoryUpsertOverwritesCompositeKey(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	first := envelopeFor(userID, "INBOX", 1000, 10, when)
	if err := repo.Upsert(ctx, first); err != nil {
		t.Fatalf("first upsert: %v", err)
	}
	second := first
	second.Envelope = []byte(`{"subject":"updated"}`)
	second.Flags = 1
	second.ModSeq = 2
	second.Size = 99
	if err := repo.Upsert(ctx, second); err != nil {
		t.Fatalf("second upsert: %v", err)
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("list returned %d rows, want 1 (upsert must overwrite, not duplicate)", len(got))
	}
	if got[0].Flags != 1 || got[0].ModSeq != 2 || got[0].Size != 99 {
		t.Errorf("row = %+v, want the second upsert's values", got[0])
	}
	assertSameJSON(t, got[0].Envelope, []byte(`{"subject":"updated"}`))
}

// TestEnvelopeRepositoryListIsUIDValidityScoped proves rows cached under a
// stale UIDVALIDITY are never served for the current one, even when the bare
// UID collides.
func TestEnvelopeRepositoryListIsUIDValidityScoped(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	stale := envelopeFor(userID, "INBOX", 1000, 10, when)
	stale.Envelope = []byte(`{"subject":"stale"}`)
	if err := repo.Upsert(ctx, stale); err != nil {
		t.Fatalf("upsert stale: %v", err)
	}
	current := envelopeFor(userID, "INBOX", 2000, 10, when)
	current.Envelope = []byte(`{"subject":"current"}`)
	if err := repo.Upsert(ctx, current); err != nil {
		t.Fatalf("upsert current: %v", err)
	}

	got, err := repo.List(ctx, userID, "INBOX", 2000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("list returned %d rows, want 1 (only the matching uidvalidity)", len(got))
	}
	assertSameJSON(t, got[0].Envelope, []byte(`{"subject":"current"}`))
}

// TestEnvelopeRepositoryListOrdersNewestFirst covers pagination ordering:
// internaldate descending, then UID descending to break date ties.
func TestEnvelopeRepositoryListOrdersNewestFirst(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	// uid 10 is the newest by date; uid 11 and 12 share the oldest date, so
	// uid 12 must sort before uid 11.
	rows := []Envelope{
		envelopeFor(userID, "INBOX", 1000, 11, base),
		envelopeFor(userID, "INBOX", 1000, 12, base),
		envelopeFor(userID, "INBOX", 1000, 10, base.Add(time.Hour)),
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	wantUIDs := []uint32{10, 12, 11}
	if len(got) != len(wantUIDs) {
		t.Fatalf("list returned %d rows, want %d", len(got), len(wantUIDs))
	}
	for i, want := range wantUIDs {
		if got[i].UID != want {
			t.Errorf("row %d uid = %d, want %d", i, got[i].UID, want)
		}
	}
}

// TestEnvelopeRepositoryNullInternalDateRoundTrip pins the SQL NULL
// representation of a zero InternalDate: a message with no reported
// INTERNALDATE must round-trip as the zero time rather than failing to scan or
// materializing a bogus year-1 timestamp.
func TestEnvelopeRepositoryNullInternalDateRoundTrip(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	if err := repo.Upsert(ctx, envelopeFor(userID, "INBOX", 1000, 10, time.Time{})); err != nil {
		t.Fatalf("upsert zero internaldate: %v", err)
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("list returned %d rows, want 1", len(got))
	}
	if !got[0].InternalDate.IsZero() {
		t.Errorf("internaldate = %v, want the zero time", got[0].InternalDate)
	}

	// The column really holds SQL NULL, not a stored epoch or year-1 value.
	var isNull bool
	if err := pool.QueryRow(ctx,
		`SELECT internaldate IS NULL FROM envelope_cache WHERE user_id = $1 AND uid = $2`,
		userID, 10).Scan(&isNull); err != nil {
		t.Fatalf("read internaldate nullness: %v", err)
	}
	if !isNull {
		t.Error("internaldate column is not NULL for a zero InternalDate")
	}
}

// TestEnvelopeRepositoryUpsertNilEnvelopeFails documents the failure mode for a
// message whose decoded headers were never encoded: a nil envelope is sent as
// SQL NULL and the jsonb NOT NULL column rejects the row. Callers must supply
// at least an empty document, never a nil byte slice.
func TestEnvelopeRepositoryUpsertNilEnvelopeFails(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	e := envelopeFor(userID, "INBOX", 1000, 10, time.Now())
	e.Envelope = nil
	err := repo.Upsert(ctx, e)
	if err == nil {
		t.Fatal("upsert with a nil envelope error = nil, want a not-null violation")
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23502" {
		t.Errorf("upsert nil envelope error = %v, want SQLSTATE 23502 not-null violation", err)
	}
}

// TestEnvelopeRepositoryListRejectsBadPaging covers the paging guards: a limit
// below 1 and a negative offset must fail before touching the database rather
// than silently returning a surprising page.
func TestEnvelopeRepositoryListRejectsBadPaging(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")

	for _, tc := range []struct {
		name   string
		limit  int
		offset int
	}{
		{"zero limit", 0, 0},
		{"negative limit", -1, 0},
		{"negative offset", 10, -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := repo.List(ctx, userID, "INBOX", 1000, tc.limit, tc.offset); err == nil {
				t.Errorf("List(limit=%d, offset=%d) error = nil, want a validation error", tc.limit, tc.offset)
			}
		})
	}
}

// TestEnvelopeRepositoryListPlacesUndatedLast proves the newest-first order is
// not a lie for rows with no INTERNALDATE: with NULLS LAST they sort after every
// dated row instead of Postgres's default NULLS FIRST for DESC.
func TestEnvelopeRepositoryListPlacesUndatedLast(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	rows := []Envelope{
		envelopeFor(userID, "INBOX", 1000, 10, time.Time{}), // undated
		envelopeFor(userID, "INBOX", 1000, 11, base),        // dated
		envelopeFor(userID, "INBOX", 1000, 12, base.Add(time.Hour)),
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	wantUIDs := []uint32{12, 11, 10}
	if len(got) != len(wantUIDs) {
		t.Fatalf("list returned %d rows, want %d", len(got), len(wantUIDs))
	}
	for i, want := range wantUIDs {
		if got[i].UID != want {
			t.Errorf("row %d uid = %d, want %d (undated rows must sort last)", i, got[i].UID, want)
		}
	}
}

// TestEnvelopeRepositoryListPaginates walks pages with limit/offset and shows
// pages do not overlap.
func TestEnvelopeRepositoryListPaginates(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for uid := range uint32(5) {
		e := envelopeFor(userID, "INBOX", 1000, 100+uid, base.Add(time.Duration(uid)*time.Minute))
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}

	page1, err := repo.List(ctx, userID, "INBOX", 1000, 2, 0)
	if err != nil {
		t.Fatalf("list page 1: %v", err)
	}
	page2, err := repo.List(ctx, userID, "INBOX", 1000, 2, 2)
	if err != nil {
		t.Fatalf("list page 2: %v", err)
	}
	if len(page1) != 2 || len(page2) != 2 {
		t.Fatalf("page sizes = %d, %d, want 2, 2", len(page1), len(page2))
	}
	// Newest first: uids 104, 103 on page 1; 102, 101 on page 2.
	wantUIDs := []uint32{104, 103, 102, 101}
	got := append(page1, page2...)
	for i, want := range wantUIDs {
		if got[i].UID != want {
			t.Errorf("row %d uid = %d, want %d", i, got[i].UID, want)
		}
	}
}

// TestEnvelopeRepositoryListScopesByUserAndMailbox keeps one mailbox's list
// from leaking another user's or mailbox's rows.
func TestEnvelopeRepositoryListScopesByUserAndMailbox(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")
	bob := createUser(t, pool, "bob")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	rows := []Envelope{
		{UserID: alice, Mailbox: "INBOX", UIDValidity: 1000, UID: 10, Envelope: []byte(`{}`), Size: 1, InternalDate: when},
		{UserID: alice, Mailbox: "Sent", UIDValidity: 1000, UID: 11, Envelope: []byte(`{}`), Size: 1, InternalDate: when},
		{UserID: bob, Mailbox: "INBOX", UIDValidity: 1000, UID: 12, Envelope: []byte(`{}`), Size: 1, InternalDate: when},
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}

	got, err := repo.List(ctx, alice, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 || got[0].UID != 10 {
		t.Fatalf("list = %+v, want only alice/INBOX uid 10", got)
	}
}

// TestEnvelopeRepositoryDeleteRemovesKeyedRow deletes exactly one
// (user, mailbox, uidvalidity, uid) row and leaves its neighbours.
func TestEnvelopeRepositoryDeleteRemovesKeyedRow(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "alice")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	for uid := range uint32(3) {
		if err := repo.Upsert(ctx, envelopeFor(userID, "INBOX", 1000, 10+uid, when)); err != nil {
			t.Fatalf("upsert uid %d: %v", 10+uid, err)
		}
	}

	if err := repo.Delete(ctx, userID, "INBOX", 1000, 11); err != nil {
		t.Fatalf("delete: %v", err)
	}
	got, err := repo.List(ctx, userID, "INBOX", 1000, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("list returned %d rows, want 2", len(got))
	}
	for _, e := range got {
		if e.UID == 11 {
			t.Errorf("uid 11 still present after delete")
		}
	}

	// Deleting a missing row is not an error: expunge and wipe can race.
	if err := repo.Delete(ctx, userID, "INBOX", 1000, 11); err != nil {
		t.Fatalf("second delete = %v, want nil (idempotent)", err)
	}
}

// TestEnvelopeRepositoryDeleteMailboxWipesAllUIDValidities covers the
// UIDVALIDITY-change wipe: every row for the mailbox goes, across all
// UIDVALIDITY values, while other mailboxes and users are untouched.
func TestEnvelopeRepositoryDeleteMailboxWipesAllUIDValidities(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	alice := createUser(t, pool, "alice")
	bob := createUser(t, pool, "bob")
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	rows := []Envelope{
		envelopeFor(alice, "INBOX", 1000, 10, when),
		envelopeFor(alice, "INBOX", 1000, 11, when),
		envelopeFor(alice, "INBOX", 2000, 10, when),
		envelopeFor(alice, "Sent", 1000, 10, when),
		envelopeFor(bob, "INBOX", 1000, 10, when),
	}
	for _, e := range rows {
		if err := repo.Upsert(ctx, e); err != nil {
			t.Fatalf("upsert: %v", err)
		}
	}

	n, err := repo.DeleteMailbox(ctx, alice, "INBOX")
	if err != nil {
		t.Fatalf("delete mailbox: %v", err)
	}
	if n != 3 {
		t.Errorf("deleted %d rows, want 3", n)
	}

	remaining := []struct {
		userID   int64
		mailbox  string
		validity uint32
		want     int
	}{
		{alice, "INBOX", 1000, 0},
		{alice, "INBOX", 2000, 0},
		{alice, "Sent", 1000, 1},
		{bob, "INBOX", 1000, 1},
	}
	for _, tc := range remaining {
		got, err := repo.List(ctx, tc.userID, tc.mailbox, tc.validity, 10, 0)
		if err != nil {
			t.Fatalf("list %d/%s/%d: %v", tc.userID, tc.mailbox, tc.validity, err)
		}
		if len(got) != tc.want {
			t.Errorf("list %d/%s/%d returned %d rows, want %d", tc.userID, tc.mailbox, tc.validity, len(got), tc.want)
		}
	}
}

// TestEnvelopeRepositoryUpsertBatch proves a whole page is written in one
// transaction: every row lands, a conflicting key is replaced rather than
// duplicated, and an empty batch is a no-op.
func TestEnvelopeRepositoryUpsertBatch(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "batch")

	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := []Envelope{
		envelopeFor(userID, "INBOX", 1000, 1, base),
		envelopeFor(userID, "INBOX", 1000, 2, base.Add(time.Minute)),
		envelopeFor(userID, "INBOX", 1000, 3, base.Add(2*time.Minute)),
	}
	if err := repo.UpsertBatch(ctx, rows); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	if n, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || n != 3 {
		t.Fatalf("count = %d, %v, want 3, nil", n, err)
	}

	// A second batch with a conflicting UID replaces that row's metadata.
	updated := envelopeFor(userID, "INBOX", 1000, 2, base.Add(time.Minute))
	updated.Envelope = []byte(`{"subject":"updated"}`)
	if err := repo.UpsertBatch(ctx, []Envelope{updated}); err != nil {
		t.Fatalf("UpsertBatch update: %v", err)
	}
	if n, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || n != 3 {
		t.Fatalf("count after update = %d, %v, want 3, nil (no duplicate)", n, err)
	}
	// List is newest-first: uid 3, then uid 2.
	got, err := repo.List(ctx, userID, "INBOX", 1000, 3, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 3 || got[1].UID != 2 || !strings.Contains(string(got[1].Envelope), "updated") {
		t.Errorf("row 1 = %+v, want uid 2 with the updated envelope", got)
	}

	if err := repo.UpsertBatch(ctx, nil); err != nil {
		t.Fatalf("UpsertBatch(nil) = %v, want nil", err)
	}
}

// TestEnvelopeRepositoryCount proves Count scopes by uidvalidity, so a partial
// sync can report how many of a mailbox's messages are cached.
func TestEnvelopeRepositoryCount(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "counter")

	if n, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || n != 0 {
		t.Fatalf("empty count = %d, %v, want 0, nil", n, err)
	}
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := repo.UpsertBatch(ctx, []Envelope{
		envelopeFor(userID, "INBOX", 1000, 1, base),
		envelopeFor(userID, "INBOX", 1000, 2, base.Add(time.Minute)),
		envelopeFor(userID, "INBOX", 2000, 3, base.Add(2*time.Minute)),
	}); err != nil {
		t.Fatalf("UpsertBatch: %v", err)
	}
	if n, err := repo.Count(ctx, userID, "INBOX", 1000); err != nil || n != 2 {
		t.Errorf("count(1000) = %d, %v, want 2, nil", n, err)
	}
	if n, err := repo.Count(ctx, userID, "INBOX", 2000); err != nil || n != 1 {
		t.Errorf("count(2000) = %d, %v, want 1, nil", n, err)
	}
}

// TestEnvelopeRepositorySetFlag proves SetFlag flips exactly one flag bit: it
// clears \Flagged (bit 8) while leaving \Seen (bit 1), then sets it again, and
// a missing row is not an error because the IMAP STORE already ran.
func TestEnvelopeRepositorySetFlag(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	ctx := t.Context()
	userID := createUser(t, pool, "flag")

	// envelopeFor seeds Flags = 9 (seen|flagged).
	if err := repo.Upsert(ctx, envelopeFor(userID, "INBOX", 1000, 10, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	const flagged int32 = 8

	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 10, flagged, false); err != nil {
		t.Fatalf("SetFlag clear: %v", err)
	}
	rows, err := repo.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		t.Fatalf("list after clear: %v", err)
	}
	if len(rows) != 1 || rows[0].Flags != 1 {
		t.Fatalf("flags after clear = %+v, want seen only (1)", rows)
	}

	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 10, flagged, true); err != nil {
		t.Fatalf("SetFlag set: %v", err)
	}
	rows, err = repo.List(ctx, userID, "INBOX", 1000, 1, 0)
	if err != nil {
		t.Fatalf("list after set: %v", err)
	}
	if len(rows) != 1 || rows[0].Flags != 9 {
		t.Fatalf("flags after set = %+v, want seen|flagged (9)", rows)
	}

	// A concurrently expunged row is not a cache error: the STORE is the
	// authority and the missing update is a no-op.
	if err := repo.SetFlag(ctx, userID, "INBOX", 1000, 999, flagged, true); err != nil {
		t.Fatalf("SetFlag missing row: %v", err)
	}
}

// The statements the four Postgres envelope reads emitted at HEAD, captured
// verbatim from the inline literals they used to carry: ListFiltered
// (internal/cache/envelopes.go:252-260), CountFiltered (:288-296), Search
// (internal/cache/search.go:58-70) and SearchAll (:112-131). Each is pinned
// byte for byte so the shared predicate helpers cannot change what the
// dialect sends. The projection is the shared envelopeColumns constant, which
// is not a predicate and so is written into the goldens by name.
const (
	goldenListFilteredSQL = `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3
  AND ($4 = '' OR strpos(lower(envelope->>'subject'), lower($4)) > 0 OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($4)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($4)) > 0))
  AND (flags & $5) = $5
  AND (flags & $6) = 0
  AND (NOT $7 OR envelope->>'has_attachment' = 'true')
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT $8 OFFSET $9`

	goldenCountFilteredSQL = `
SELECT count(*)
FROM envelope_cache
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3
  AND ($4 = '' OR strpos(lower(envelope->>'subject'), lower($4)) > 0 OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($4)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($4)) > 0))
  AND (flags & $5) = $5
  AND (flags & $6) = 0
  AND (NOT $7 OR envelope->>'has_attachment' = 'true')`

	goldenSearchSQL = `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3
  AND ($4 = '' OR strpos(lower(envelope->>'subject'), lower($4)) > 0)
  AND ($5 = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($5)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($5)) > 0))
  AND ($6 = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'to') = 'array' THEN envelope->'to' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($6)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($6)) > 0))
  AND ($7::timestamptz IS NULL OR internaldate >= $7)
  AND ($8::timestamptz IS NULL OR internaldate < $8)
  AND (flags & $9) = $9
  AND (flags & $10) = 0
ORDER BY internaldate DESC NULLS LAST, uid DESC
LIMIT $11 OFFSET $12`

	goldenSearchAllSQL = `SELECT ` + envelopeColumns + `
FROM envelope_cache
WHERE user_id = $1
  AND ($2 = '' OR strpos(lower(envelope->>'subject'), lower($2)) > 0)
  AND ($3 = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'from') = 'array' THEN envelope->'from' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($3)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($3)) > 0))
  AND ($4 = '' OR EXISTS (
        SELECT 1 FROM jsonb_array_elements(CASE WHEN jsonb_typeof(envelope->'to') = 'array' THEN envelope->'to' ELSE '[]'::jsonb END) AS a
        WHERE strpos(lower(coalesce(a->>'name', '')), lower($4)) > 0
           OR strpos(lower(coalesce(a->>'mailbox', '') || '@' || coalesce(a->>'host', '')), lower($4)) > 0))
  AND ($5::timestamptz IS NULL OR internaldate >= $5)
  AND ($6::timestamptz IS NULL OR internaldate < $6)
  AND (flags & $7) = $7
  AND (flags & $8) = 0
ORDER BY internaldate DESC NULLS LAST, uid DESC, mailbox ASC
LIMIT $9 OFFSET $10`
)

// capturedStatement is one statement a pool sent, as the tracer saw it before
// it was executed.
type capturedStatement struct {
	SQL  string
	Args []any
}

// sqlCapture is a pgx.QueryTracer that records the statements a pool sends, so
// a characterization test can pin the exact SQL and bind arguments a read emits
// without needing the tables to exist.
type sqlCapture struct {
	mu    sync.Mutex
	stmts []capturedStatement
}

func (c *sqlCapture) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stmts = append(c.stmts, capturedStatement{SQL: data.SQL, Args: data.Args})
	return ctx
}

func (c *sqlCapture) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// take returns and clears the statements captured so far.
func (c *sqlCapture) take() []capturedStatement {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.stmts
	c.stmts = nil
	return out
}

// captureRepository returns a repository whose statements are recorded but
// never executed: the pool resolves unqualified names to pg_catalog, where
// envelope_cache does not exist, and the tracer sees the SQL before the query
// fails.
func captureRepository(t *testing.T, capture *sqlCapture) *EnvelopeRepository {
	t.Helper()
	dsn := devEnv("SQUARESPHERE_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("SQUARESPHERE_POSTGRES_DSN is not set; skipping Postgres-backed cache tests")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.Tracer = capture
	cfg.ConnConfig.RuntimeParams["search_path"] = "pg_catalog"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect capture pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewEnvelopeRepository(pool)
}

// TestEnvelopesListAndCountShareOnePredicate pins the SQL and bind arguments
// every Postgres envelope read emits. Read together, the four call sites are
// one predicate written four times; this test is what makes the extraction
// that follows a pure refactor — a single predicate that drifts at one call
// site fails here, with both statements in the diff.
func TestEnvelopesListAndCountShareOnePredicate(t *testing.T) {
	capture := &sqlCapture{}
	repo := captureRepository(t, capture)
	ctx := t.Context()

	const (
		userID      int64  = 7
		mailbox            = "INBOX"
		uidValidity uint32 = 1000
		limit              = 50
		offset             = 100
	)
	base := []any{userID, mailbox, uidValidity}
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	before := since.Add(48 * time.Hour)
	cases := []struct {
		name     string
		run      func(ctx context.Context) error
		wantSQL  string
		wantArgs []any
	}{
		{
			name: "ListFiltered/zero filter",
			run: func(ctx context.Context) error {
				_, err := repo.ListFiltered(ctx, userID, mailbox, uidValidity, ListFilter{}, limit, offset)
				return err
			},
			wantSQL:  goldenListFilteredSQL,
			wantArgs: append(append([]any{}, base...), "", int32(0), int32(0), false, limit, offset),
		},
		{
			name: "ListFiltered/text and flags",
			run: func(ctx context.Context) error {
				_, err := repo.ListFiltered(ctx, userID, mailbox, uidValidity, ListFilter{Text: "invoice", HasFlags: 1, NotFlags: 4}, limit, offset)
				return err
			},
			wantSQL:  goldenListFilteredSQL,
			wantArgs: append(append([]any{}, base...), "invoice", int32(1), int32(4), false, limit, offset),
		},
		{
			name: "CountFiltered/zero filter",
			run: func(ctx context.Context) error {
				_, err := repo.CountFiltered(ctx, userID, mailbox, uidValidity, ListFilter{})
				return err
			},
			wantSQL:  goldenCountFilteredSQL,
			wantArgs: append(append([]any{}, base...), "", int32(0), int32(0), false),
		},
		{
			name: "CountFiltered/text and flags",
			run: func(ctx context.Context) error {
				_, err := repo.CountFiltered(ctx, userID, mailbox, uidValidity, ListFilter{Text: "invoice", HasFlags: 1, NotFlags: 4})
				return err
			},
			wantSQL:  goldenCountFilteredSQL,
			wantArgs: append(append([]any{}, base...), "invoice", int32(1), int32(4), false),
		},
		{
			name: "Search/zero filter",
			run: func(ctx context.Context) error {
				_, err := repo.Search(ctx, userID, mailbox, uidValidity, SearchFilter{}, limit, offset)
				return err
			},
			wantSQL: goldenSearchSQL,
			wantArgs: append(append([]any{}, base...),
				"", "", "",
				nullableTime(time.Time{}), nullableTime(time.Time{}),
				int32(0), int32(0), limit, offset),
		},
		{
			name: "Search/every criterion",
			run: func(ctx context.Context) error {
				_, err := repo.Search(ctx, userID, mailbox, uidValidity, SearchFilter{
					Subject: "invoice", From: "alice", To: "bob",
					Since: since, Before: before, HasFlags: 1, NotFlags: 4,
				}, limit, offset)
				return err
			},
			wantSQL: goldenSearchSQL,
			wantArgs: append(append([]any{}, base...),
				"invoice", "alice", "bob",
				nullableTime(since), nullableTime(before),
				int32(1), int32(4), limit, offset),
		},
		{
			name: "SearchAll/zero filter",
			run: func(ctx context.Context) error {
				_, err := repo.SearchAll(ctx, userID, SearchFilter{}, limit, offset)
				return err
			},
			wantSQL: goldenSearchAllSQL,
			wantArgs: append([]any{userID},
				"", "", "",
				nullableTime(time.Time{}), nullableTime(time.Time{}),
				int32(0), int32(0), limit, offset),
		},
		{
			name: "SearchAll/every criterion",
			run: func(ctx context.Context) error {
				_, err := repo.SearchAll(ctx, userID, SearchFilter{
					Subject: "invoice", From: "alice", To: "bob",
					Since: since, Before: before, HasFlags: 1, NotFlags: 4,
				}, limit, offset)
				return err
			},
			wantSQL: goldenSearchAllSQL,
			wantArgs: append([]any{userID},
				"invoice", "alice", "bob",
				nullableTime(since), nullableTime(before),
				int32(1), int32(4), limit, offset),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture.take()
			if err := tc.run(ctx); err == nil {
				t.Fatal("query unexpectedly succeeded against a search_path with no envelope_cache")
			}
			stmts := capture.take()
			if len(stmts) != 1 {
				t.Fatalf("captured %d statements, want 1: %+v", len(stmts), stmts)
			}
			if stmts[0].SQL != tc.wantSQL {
				t.Errorf("SQL mismatch\n--- got ---\n%s\n--- want ---\n%s", stmts[0].SQL, tc.wantSQL)
			}
			if !reflect.DeepEqual(stmts[0].Args, tc.wantArgs) {
				t.Errorf("args = %#v, want %#v", stmts[0].Args, tc.wantArgs)
			}
		})
	}
}

// predicateOf returns the WHERE body of a pinned statement: everything between
// "WHERE " and the ORDER BY that closes it, or to the end for a count, which
// carries no ordering.
func predicateOf(t *testing.T, sql string) string {
	t.Helper()
	_, body, ok := strings.Cut(sql, "WHERE ")
	if !ok {
		t.Fatalf("statement has no WHERE clause:\n%s", sql)
	}
	if pred, _, ok := strings.Cut(body, "\nORDER BY "); ok {
		return pred
	}
	return body
}

// TestEnvelopePredicateHelpersMatchTheCapturedSQL holds the extracted helpers to
// the statements captured at HEAD: the fragment a helper returns is the WHERE
// body of the statement the dialect used to send, byte for byte, with the same
// arguments. Together with the call-site test above it is what makes the
// extraction a refactor rather than a rewrite.
func TestEnvelopePredicateHelpersMatchTheCapturedSQL(t *testing.T) {
	const (
		userID      int64  = 7
		mailbox            = "INBOX"
		uidValidity uint32 = 1000
	)
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	before := since.Add(48 * time.Hour)

	listFilter := ListFilter{Text: "invoice", HasFlags: 1, NotFlags: 4}
	wantListArgs := []any{userID, mailbox, uidValidity, "invoice", int32(1), int32(4), false}
	gotListFilter, gotListArgs := listFilterConds(userID, mailbox, uidValidity, listFilter)
	if want := predicateOf(t, goldenListFilteredSQL); gotListFilter != want {
		t.Errorf("listFilterConds mismatch\n--- got ---\n%s\n--- want ---\n%s", gotListFilter, want)
	}
	if want := predicateOf(t, goldenCountFilteredSQL); gotListFilter != want {
		t.Errorf("listFilterConds differs from the count's predicate\n--- got ---\n%s\n--- want ---\n%s", gotListFilter, want)
	}
	if !reflect.DeepEqual(gotListArgs, wantListArgs) {
		t.Errorf("listFilterConds args = %#v, want %#v", gotListArgs, wantListArgs)
	}

	search := SearchFilter{
		Subject: "invoice", From: "alice", To: "bob",
		Since: since, Before: before, HasFlags: 1, NotFlags: 4,
	}
	gotSearch, gotSearchArgs := searchConds(userID, mailbox, uidValidity, search)
	wantSearchArgs := []any{
		userID, mailbox, uidValidity, "invoice", "alice", "bob",
		nullableTime(since), nullableTime(before), int32(1), int32(4),
	}
	if want := predicateOf(t, goldenSearchSQL); gotSearch != want {
		t.Errorf("searchConds mismatch\n--- got ---\n%s\n--- want ---\n%s", gotSearch, want)
	}
	if !reflect.DeepEqual(gotSearchArgs, wantSearchArgs) {
		t.Errorf("searchConds args = %#v, want %#v", gotSearchArgs, wantSearchArgs)
	}

	gotAll, gotAllArgs := searchConds(userID, "", 0, search)
	wantAllArgs := []any{
		userID, "invoice", "alice", "bob",
		nullableTime(since), nullableTime(before), int32(1), int32(4),
	}
	if want := predicateOf(t, goldenSearchAllSQL); gotAll != want {
		t.Errorf("searchConds across mailboxes mismatch\n--- got ---\n%s\n--- want ---\n%s", gotAll, want)
	}
	if !reflect.DeepEqual(gotAllArgs, wantAllArgs) {
		t.Errorf("searchConds across mailboxes args = %#v, want %#v", gotAllArgs, wantAllArgs)
	}
}
