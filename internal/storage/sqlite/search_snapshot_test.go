package sqlite

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
)

// searchSnapshotRow is one envelope a snapshot query returned.
type searchSnapshotRow struct {
	UID     uint32 `json:"uid"`
	Subject string `json:"subject"`
}

// searchSnapshotQuery names one query and the filter it runs.
type searchSnapshotQuery struct {
	Name   string
	Filter cache.SearchFilter
}

// searchSnapshotQueries exercises the ways the FTS5 trigram index can diverge
// from the JSON scan across a modernc.org/sqlite upgrade: a whole word, several
// fields ANDed, a multi-word phrase, mid-word substrings (the trigram win), case
// and diacritic folding, a term no message holds, FTS5 operator characters that
// ftsPhrase must keep literal, an empty filter, and 1-2 character terms that
// fall back to the scan because they have no trigram.
func searchSnapshotQueries() []searchSnapshotQuery {
	return []searchSnapshotQuery{
		{"single_word", cache.SearchFilter{Subject: "report"}},
		{"multi_word_and", cache.SearchFilter{Subject: "sync", From: "carol"}},
		{"phrase", cache.SearchFilter{Subject: "Weekly sync"}},
		{"midword", cache.SearchFilter{Subject: "port"}},
		{"case_upper", cache.SearchFilter{Subject: "QUARTERLY"}},
		{"case_mixed", cache.SearchFilter{Subject: "mIxEd cAsE"}},
		{"diacritic_exact", cache.SearchFilter{Subject: "Café"}},
		{"diacritic_lower", cache.SearchFilter{Subject: "café"}},
		{"diacritic_folded", cache.SearchFilter{Subject: "cafe"}},
		{"no_match", cache.SearchFilter{Subject: "zzzznotfound"}},
		{"fts_dash", cache.SearchFilter{Subject: "budget - draft"}},
		{"fts_minus_only", cache.SearchFilter{Subject: "-"}},
		{"fts_quote", cache.SearchFilter{Subject: `"quoted"`}},
		{"fts_star", cache.SearchFilter{Subject: "final*"}},
		{"fts_colon", cache.SearchFilter{Subject: "Meeting:"}},
		{"empty", cache.SearchFilter{}},
		{"short_1", cache.SearchFilter{Subject: "r"}},
		{"short_2", cache.SearchFilter{Subject: "po"}},
		{"from_short", cache.SearchFilter{From: "ali"}},
	}
}

// seedSearchSnapshotRows stores the package's own search corpus (seedSearchRows,
// shared with cache_test.go) plus four rows that add the variations the package
// corpus has no reason to carry: diacritics, FTS5 operator punctuation, and a
// quoted phrase.
func seedSearchSnapshotRows(t *testing.T, repo *EnvelopeRepository, userID int64, uidValidity uint32, base time.Time) {
	t.Helper()
	seedSearchRows(t, repo, userID, uidValidity, base)
	extra := []cache.Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 20,
			Flags:        cacheFlagSeen,
			Envelope:     searchEnvelope("Café résumé", "Zoë Müller", "zoe", "Bob Example", "bob"),
			InternalDate: base.Add(4 * time.Hour), Size: 400,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 21,
			Flags:        cacheFlagSeen,
			Envelope:     searchEnvelope("Meeting: budget - draft *final*", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(5 * time.Hour), Size: 500,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 22,
			Flags:        0,
			Envelope:     searchEnvelope(`RE: Fwd: Mixed CASE "quoted"`, "Dave Example", "dave", "Erin Example", "erin"),
			InternalDate: base.Add(6 * time.Hour), Size: 600,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 23,
			Flags:        cacheFlagSeen,
			Envelope:     searchEnvelope("Hello World report", "Carol Example", "carol", "Bob Example", "bob"),
			InternalDate: base.Add(7 * time.Hour), Size: 700,
		},
	}
	for _, e := range extra {
		if err := repo.Upsert(t.Context(), e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
}

// runSearchSnapshot runs every query and returns one line per result row:
// "<query>\t<uid>\t<subject>", followed by a "<query>\tcount=<n>" line.
func runSearchSnapshot(t *testing.T, repo *EnvelopeRepository, userID int64) []string {
	t.Helper()
	var out []string
	for _, q := range searchSnapshotQueries() {
		rows, err := repo.Search(t.Context(), userID, "INBOX", 1000, q.Filter, 50, 0)
		if err != nil {
			t.Fatalf("Search(%s): %v", q.Name, err)
		}
		for _, r := range rows {
			var doc struct {
				Subject string `json:"subject"`
			}
			if err := json.Unmarshal(r.Envelope, &doc); err != nil {
				t.Fatalf("decode subject for uid %d: %v", r.UID, err)
			}
			out = append(out, fmt.Sprintf("%s\tuid=%d\tsubject=%q", q.Name, r.UID, doc.Subject))
		}
		out = append(out, fmt.Sprintf("%s\tcount=%d", q.Name, len(rows)))
	}
	return out
}

// searchSnapshotUIDs is the match set of one query, for the golden assertion.
func searchSnapshotUIDs(t *testing.T, repo *EnvelopeRepository, userID int64, name string) []uint32 {
	t.Helper()
	for _, q := range searchSnapshotQueries() {
		if q.Name != name {
			continue
		}
		rows, err := repo.Search(t.Context(), userID, "INBOX", 1000, q.Filter, 50, 0)
		if err != nil {
			t.Fatalf("Search(%s): %v", name, err)
		}
		uids := make([]uint32, 0, len(rows))
		for _, r := range rows {
			uids = append(uids, r.UID)
		}
		return uids
	}
	t.Fatalf("no snapshot query named %q", name)
	return nil
}

// TestSearchSnapshot pins the exact match set of every snapshot query, so a
// modernc.org/sqlite bump that changes what SQLite search returns (rather than
// merely still compiling) fails here instead of shipping. Set
// SEARCH_SNAPSHOT_OUT to also dump the ordered (uid, subject) list, which is how
// the same queries were captured before and after the v1.60.1 -> v1.64.0 bump.
func TestSearchSnapshot(t *testing.T) {
	db := newTestDB(t)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	userID := newUser(t, st, "snapshot@example.org")
	seedSearchSnapshotRows(t, repo, userID, 1000, time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC))

	lines := runSearchSnapshot(t, repo, userID)
	if path := os.Getenv("SEARCH_SNAPSHOT_OUT"); path != "" {
		if err := os.WriteFile(path, []byte(joinLines(lines)), 0o644); err != nil {
			t.Fatalf("write snapshot %s: %v", path, err)
		}
	}

	want := map[string][]uint32{
		"single_word":      {23, 10},
		"multi_word_and":   {11},
		"phrase":           {11},
		"midword":          {23, 10},
		"case_upper":       {10},
		"case_mixed":       {22},
		"diacritic_exact":  {20},
		"diacritic_lower":  {20},
		"diacritic_folded": {},
		"no_match":         {},
		"fts_dash":         {21},
		"fts_minus_only":   {21},
		"fts_quote":        {22},
		"fts_star":         {21},
		"fts_colon":        {21},
		"empty":            {23, 22, 21, 20, 12, 11, 10},
		"short_1":          {23, 22, 21, 20, 12, 10},
		"short_2":          {23, 10},
		"from_short":       {21, 10},
	}
	for name, wantUIDs := range want {
		if got := searchSnapshotUIDs(t, repo, userID, name); !slices.Equal(got, wantUIDs) {
			t.Errorf("query %q uids = %v, want %v", name, got, wantUIDs)
		}
	}
}

// joinLines joins snapshot lines with a trailing newline.
func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
