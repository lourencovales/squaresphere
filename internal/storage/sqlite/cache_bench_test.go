package sqlite

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
)

// benchSearchMailboxSize is the mailbox the search benchmarks run over: the
// same 10k-message target the pagination benchmarks use.
const benchSearchMailboxSize = 10_000

// benchSearchBatchSize is the batch the corpus is seeded in, matching the sync
// path's page write.
const benchSearchBatchSize = 500

// benchSearchSubjects and benchSearchNames give the corpus a realistic mix of
// subjects and senders, and benchSearchRareEvery seeds a rare, targeted term
// ("Project Falcon", ~0.5% of a 10k mailbox) — the shape of a search a person
// actually runs, where the matches are spread across the mailbox rather than
// clustered at the newest end.
var (
	benchSearchSubjects = []string{
		"Quarterly report", "Weekly sync notes", "Unrelated invoice",
		"Deployment notice", "Meeting minutes", "Vacation request",
	}
	benchSearchNames = []string{"Alice", "Bob", "Carol", "Dave", "Erin", "Frank", "Grace", "Heidi"}
)

// benchSearchRareEvery is how often the rare, targeted subject appears: every
// 200th message, so a 10k mailbox holds ~50 matches for it.
const benchSearchRareEvery = 200

// benchSearchTerm is the selective term the FTS benchmark searches for, and
// benchSearchScanTerm is its two-character prefix, which selects the same rows
// but is too short for the trigram index, so Search answers it with the scan.
// The two benchmarks therefore compare the index and the scan on equal results.
const (
	benchSearchTerm     = "Falcon"
	benchSearchScanTerm = "Fa"
)

// benchSearchEnvelopes builds n distinct envelopes for one mailbox with the
// realistic mix above. It is the same shape the Postgres search benchmark uses.
func benchSearchEnvelopes(userID int64, uidValidity uint32, n int) []cache.Envelope {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	out := make([]cache.Envelope, n)
	for i := range out {
		uid := uint32(i + 1)
		from := benchSearchNames[i%len(benchSearchNames)]
		to := benchSearchNames[(i+3)%len(benchSearchNames)]
		subject := benchSearchSubjects[i%len(benchSearchSubjects)]
		if i%benchSearchRareEvery == 0 {
			subject = "Project Falcon status"
		}
		envelope := fmt.Appendf(nil,
			`{"subject":%q,"from":[{"name":%q,"mailbox":%q,"host":"example.test"}],`+
				`"to":[{"name":%q,"mailbox":%q,"host":"example.test"}]}`,
			fmt.Sprintf("%s %d", subject, uid),
			from+" Example", strings.ToLower(from), to+" Example", strings.ToLower(to))
		out[i] = cache.Envelope{
			UserID:       userID,
			Mailbox:      "INBOX",
			UIDValidity:  uidValidity,
			UID:          uid,
			Flags:        int32(uid % 2),
			Envelope:     envelope,
			ModSeq:       uint64(uid),
			Size:         int64(4096 + uid),
			InternalDate: base.Add(time.Duration(uid) * time.Minute),
		}
	}
	return out
}

// openBenchDB opens a fresh, migrated temp-file database for a benchmark. The
// repositories need file semantics (WAL and a pool sharing one database), so
// :memory: would not exercise the same path.
func openBenchDB(b *testing.B) *DB {
	b.Helper()
	db, err := Open(b.Context(), filepath.Join(b.TempDir(), "squaresphere.sqlite3"))
	if err != nil {
		b.Fatalf("open sqlite database: %v", err)
	}
	b.Cleanup(db.Close)
	if err := db.Migrate(b.Context()); err != nil {
		b.Fatalf("migrate sqlite database: %v", err)
	}
	return db
}

// seedBenchSearch fills one mailbox with the realistic corpus through the same
// batched write the sync path uses, so the trigger-maintained index is built by
// the production path.
func seedBenchSearch(b *testing.B, repo *EnvelopeRepository, userID int64, uidValidity uint32) {
	b.Helper()
	rows := benchSearchEnvelopes(userID, uidValidity, benchSearchMailboxSize)
	for i := 0; i < len(rows); i += benchSearchBatchSize {
		if err := repo.UpsertBatch(b.Context(), rows[i:min(i+benchSearchBatchSize, len(rows))]); err != nil {
			b.Fatalf("seed batch at %d: %v", i, err)
		}
	}
}

// BenchmarkEnvelopeSearchWarm measures a warm-cache search answered by the
// envelope_fts trigram index over a 10k-envelope mailbox: a selective subject
// term (benchSearchTerm, ~50 matches). It is the number the index exists to
// improve; BenchmarkEnvelopeSearchScan measures the same search without it.
func BenchmarkEnvelopeSearchWarm(b *testing.B) {
	db := openBenchDB(b)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := b.Context()
	userID := benchSearchUser(b, st, "bench-search-warm")
	const uidValidity = 4100
	seedBenchSearch(b, repo, userID, uidValidity)

	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		rows, err := repo.Search(ctx, userID, "INBOX", uidValidity, cache.SearchFilter{Subject: benchSearchTerm}, 51, 0)
		elapsed := time.Since(start)
		if err != nil {
			b.Fatalf("search: %v", err)
		}
		if len(rows) == 0 {
			b.Fatal("search returned no rows")
		}
		durations = append(durations, elapsed)
	}
	reportSearchLatency(b, durations)
}

// BenchmarkEnvelopeSearchScan measures the same selective search with a
// two-character term, which the trigram tokenizer cannot index, so Search
// answers it with the JSON scan over the same 10k-envelope mailbox. The scan
// walks the date index until it has collected its 51 rows, so with only ~50
// matches in the mailbox it reads every envelope — the cost the index removes.
func BenchmarkEnvelopeSearchScan(b *testing.B) {
	db := openBenchDB(b)
	st := NewStore(db)
	repo := NewEnvelopeRepository(db)
	ctx := b.Context()
	userID := benchSearchUser(b, st, "bench-search-scan")
	const uidValidity = 4101
	seedBenchSearch(b, repo, userID, uidValidity)

	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		rows, err := repo.Search(ctx, userID, "INBOX", uidValidity, cache.SearchFilter{Subject: benchSearchScanTerm}, 51, 0)
		elapsed := time.Since(start)
		if err != nil {
			b.Fatalf("search: %v", err)
		}
		if len(rows) == 0 {
			b.Fatal("search returned no rows")
		}
		durations = append(durations, elapsed)
	}
	reportSearchLatency(b, durations)
}

// benchSearchUser creates the user the benchmark mailbox belongs to.
func benchSearchUser(b *testing.B, st *Store, username string) int64 {
	b.Helper()
	id, err := st.EnsureUser(b.Context(), username)
	if err != nil {
		b.Fatalf("create user: %v", err)
	}
	return id
}

// reportSearchLatency reports the mean as ns/op (what testing prints) plus the
// p95 as a metric, so the shape of the tail is visible next to the mean.
func reportSearchLatency(b *testing.B, durations []time.Duration) {
	b.Helper()
	if len(durations) == 0 {
		b.Fatal("no samples recorded")
	}
	slices.Sort(durations)
	b.ReportMetric(float64(durations[len(durations)*95/100])/float64(time.Microsecond), "p95_µs")
}
