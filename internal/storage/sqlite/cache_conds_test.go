package sqlite

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
)

// The WHERE bodies listFilterConds and searchConds produced at the time ticket
// 20 extracted Postgres's own copies, captured by calling the helpers and
// printing the fragment with its arguments — never written by hand. Postgres's
// pinned statements live in internal/cache/envelopes_test.go; these are the
// SQLite half of the pair, so both dialects have a byte-pin on the predicates
// their paging reads send.
//
// Each golden is the fragment joined the way the queries assemble it
// (strings.Join(conds, "\n  AND ")), so a change to a condition, its order, or
// its placeholder count fails here with both strings in the diff.
const (
	// No filter at all: three key columns and both flag tests, no text.
	goldenSQLiteListFilterZero = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND (flags & ?) = ?
  AND (flags & ?) = 0
  AND (? = 0 OR json_extract(envelope, '$.has_attachment') = 1)`

	// A term of three or more characters is answered by the trigram index, and
	// the from criterion shares the same one field with the subject.
	goldenSQLiteListFilterText = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND (flags & ?) = ?
  AND (flags & ?) = 0
  AND (? = 0 OR json_extract(envelope, '$.has_attachment') = 1)`

	// A term shorter than three characters has no trigram and falls back to the
	// JSON scan: one argument per criterion for the subject, two for the address
	// list (display name, mailbox@host).
	goldenSQLiteListFilterShortTerm = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND (instr(lower(json_extract(envelope, '$.subject')), lower(?)) > 0 OR EXISTS (
        SELECT 1 FROM json_each(CASE WHEN json_type(envelope, '$.from') = 'array' THEN json_extract(envelope, '$.from') ELSE '[]' END) AS a
        WHERE instr(lower(coalesce(json_extract(a.value, '$.name'), '')), lower(?)) > 0
           OR instr(lower(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), '')), lower(?)) > 0))
  AND (flags & ?) = ?
  AND (flags & ?) = 0
  AND (? = 0 OR json_extract(envelope, '$.has_attachment') = 1)`

	// The attachment criterion is its own guarded predicate, not a flag bit: the
	// verdict lives in the envelope JSON.
	goldenSQLiteListFilterAttachments = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND (flags & ?) = ?
  AND (flags & ?) = 0
  AND (? = 0 OR json_extract(envelope, '$.has_attachment') = 1)`

	// No filter: the folder criterion is two columns, and the flags close it.
	goldenSQLiteSearchZero = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND (flags & ?) = ?
  AND (flags & ?) = 0`

	// Every criterion at once, one indexed MATCH per text field, then the date
	// range and the flags.
	goldenSQLiteSearchEveryCriterion = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND internaldate >= ?
  AND internaldate < ?
  AND (flags & ?) = ?
  AND (flags & ?) = 0`

	// The same criteria across mailboxes: an empty mailbox scopes to the user
	// alone, so neither the mailbox nor the uidvalidity column is bound.
	goldenSQLiteSearchAllMailboxes = `user_id = ?
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?)
  AND internaldate >= ?
  AND internaldate < ?
  AND (flags & ?) = ?
  AND (flags & ?) = 0`

	// Short terms fall back to the scan: the subject is one condition of its own,
	// and each address list is a two-argument EXISTS.
	goldenSQLiteSearchShortTerms = `user_id = ?
  AND mailbox = ?
  AND uidvalidity = ?
  AND instr(lower(json_extract(envelope, '$.subject')), lower(?)) > 0
  AND EXISTS (
        SELECT 1 FROM json_each(CASE WHEN json_type(envelope, '$.from') = 'array' THEN json_extract(envelope, '$.from') ELSE '[]' END) AS a
        WHERE instr(lower(coalesce(json_extract(a.value, '$.name'), '')), lower(?)) > 0
           OR instr(lower(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), '')), lower(?)) > 0)
  AND EXISTS (
        SELECT 1 FROM json_each(CASE WHEN json_type(envelope, '$.to') = 'array' THEN json_extract(envelope, '$.to') ELSE '[]' END) AS a
        WHERE instr(lower(coalesce(json_extract(a.value, '$.name'), '')), lower(?)) > 0
           OR instr(lower(coalesce(json_extract(a.value, '$.mailbox'), '') || '@' || coalesce(json_extract(a.value, '$.host'), '')), lower(?)) > 0)
  AND (flags & ?) = ?
  AND (flags & ?) = 0`
)

// TestSQLitePredicateHelpersMatchTheCapturedSQL holds SQLite's listFilterConds
// and searchConds to the bodies they produced when Postgres's copies were
// extracted: the fragment and the arguments together, because a predicate that
// keeps its text and changes its argument order binds the wrong value.
func TestSQLitePredicateHelpersMatchTheCapturedSQL(t *testing.T) {
	const (
		userID      int64  = 7
		mailbox            = "INBOX"
		uidValidity uint32 = 1000
	)
	since := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	before := since.Add(48 * time.Hour)
	every := cache.SearchFilter{
		Subject: "invoice", From: "alice", To: "bob",
		Since: since, Before: before, HasFlags: 1, NotFlags: 4,
	}
	short := cache.SearchFilter{Subject: "in", From: "al", To: "bo"}

	for _, tc := range []struct {
		name     string
		run      func() ([]string, []any)
		wantSQL  string
		wantArgs []any
	}{
		{
			name:     "ListFiltered/zero filter",
			run:      func() ([]string, []any) { return listFilterConds(userID, mailbox, uidValidity, cache.ListFilter{}) },
			wantSQL:  goldenSQLiteListFilterZero,
			wantArgs: []any{userID, mailbox, uidValidity, int32(0), int32(0), int32(0), 0},
		},
		{
			name: "ListFiltered/text and flags",
			run: func() ([]string, []any) {
				return listFilterConds(userID, mailbox, uidValidity, cache.ListFilter{Text: "invoice", HasFlags: 1, NotFlags: 4})
			},
			wantSQL:  goldenSQLiteListFilterText,
			wantArgs: []any{userID, mailbox, uidValidity, `(subject : "invoice" OR {from_names from_addrs} : "invoice")`, int32(1), int32(1), int32(4), 0},
		},
		{
			name: "ListFiltered/short term",
			run: func() ([]string, []any) {
				return listFilterConds(userID, mailbox, uidValidity, cache.ListFilter{Text: "in"})
			},
			wantSQL:  goldenSQLiteListFilterShortTerm,
			wantArgs: []any{userID, mailbox, uidValidity, "in", "in", "in", int32(0), int32(0), int32(0), 0},
		},
		{
			name: "ListFiltered/attachments",
			run: func() ([]string, []any) {
				return listFilterConds(userID, mailbox, uidValidity, cache.ListFilter{Attachments: true})
			},
			wantSQL:  goldenSQLiteListFilterAttachments,
			wantArgs: []any{userID, mailbox, uidValidity, int32(0), int32(0), int32(0), 1},
		},
		{
			name:     "Search/zero filter",
			run:      func() ([]string, []any) { return searchConds(userID, mailbox, uidValidity, cache.SearchFilter{}) },
			wantSQL:  goldenSQLiteSearchZero,
			wantArgs: []any{userID, mailbox, uidValidity, int32(0), int32(0), int32(0)},
		},
		{
			name:     "Search/every criterion",
			run:      func() ([]string, []any) { return searchConds(userID, mailbox, uidValidity, every) },
			wantSQL:  goldenSQLiteSearchEveryCriterion,
			wantArgs: []any{userID, mailbox, uidValidity, `subject : "invoice"`, `{from_names from_addrs} : "alice"`, `{to_names to_addrs} : "bob"`, since.Unix(), before.Unix(), int32(1), int32(1), int32(4)},
		},
		{
			name:     "SearchAll/every criterion",
			run:      func() ([]string, []any) { return searchConds(userID, "", 0, every) },
			wantSQL:  goldenSQLiteSearchAllMailboxes,
			wantArgs: []any{userID, `subject : "invoice"`, `{from_names from_addrs} : "alice"`, `{to_names to_addrs} : "bob"`, since.Unix(), before.Unix(), int32(1), int32(1), int32(4)},
		},
		{
			name:     "Search/short terms",
			run:      func() ([]string, []any) { return searchConds(userID, mailbox, uidValidity, short) },
			wantSQL:  goldenSQLiteSearchShortTerms,
			wantArgs: []any{userID, mailbox, uidValidity, "in", "al", "al", "bo", "bo", int32(0), int32(0), int32(0)},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conds, args := tc.run()
			if got := strings.Join(conds, "\n  AND "); got != tc.wantSQL {
				t.Errorf("predicate mismatch\n--- got ---\n%s\n--- want ---\n%s", got, tc.wantSQL)
			}
			if !reflect.DeepEqual(args, tc.wantArgs) {
				t.Errorf("args = %#v, want %#v", args, tc.wantArgs)
			}
		})
	}
}
