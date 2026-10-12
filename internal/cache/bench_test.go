// Envelope-pagination benchmarks for the message-list read path. They measure
// the two numbers blueprint 8.3 caps on a 10k-message mailbox: a warm page
// served from the envelope cache, and the cache-population work a cold first
// visit pays before that page can render. See docs/benchmarks.md for the
// recorded numbers and how to run them.
//
// The dev DSN (WEBMAIL_POSTGRES_DSN) is required: without it the benchmarks
// skip, exactly like the cache tests. The numbers are percentile page
// latencies, not means, because the blueprint target is a p95.
package cache

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// benchMailboxSize is the mailbox the pagination benchmarks page through: the
// 10k-message target the blueprint names.
const benchMailboxSize = 10_000

// benchPageLimit is one list page plus the lookahead row, matching
// MessageQuery.Limit for a default 50-row page.
const benchPageLimit = 51

// benchSyncPageSize matches imap.DefaultSyncPageSize, the number of envelopes a
// cold sync batches into one transaction.
const benchSyncPageSize = 50

// BenchmarkEnvelopePageWarm measures a page of 50 envelopes (limit 51 with the
// lookahead) served from a fully populated 10k-row mailbox across four offsets,
// so the measurement covers the top page and the deepest page the UI can ask
// for. This is the warm target: < 50ms p95.
func BenchmarkEnvelopePageWarm(b *testing.B) {
	pool := testPool(b)
	userID := createUser(b, pool, "bench-warm")
	const uidValidity = 4000
	seedEnvelopeCache(b, pool, userID, uidValidity, benchMailboxSize)

	repo := NewEnvelopeRepository(pool)
	ctx := b.Context()
	offsets := []int{0, 2500, 5000, benchMailboxSize - benchPageLimit}
	durations := make([]time.Duration, 0, b.N)
	for i := 0; b.Loop(); i++ {
		start := time.Now()
		rows, err := repo.List(ctx, userID, "INBOX", uidValidity, benchPageLimit, offsets[i%len(offsets)])
		elapsed := time.Since(start)
		if err != nil {
			b.Fatalf("list page: %v", err)
		}
		if len(rows) == 0 {
			b.Fatalf("list page at offset %d returned no rows", offsets[i%len(offsets)])
		}
		durations = append(durations, elapsed)
	}
	reportLatency(b, durations)
}

// BenchmarkEnvelopeColdPage measures the cache-population work a cold first
// visit pays before it can render its first page: clearing the mailbox and
// writing all 10k envelope rows one Upsert at a time — the same calls the sync
// path makes — then reading page 1. The IMAP fetch that produces those rows is
// not part of this benchmark and cannot be measured in the VM without a live
// server; it is the dominant term on a real cold page, so read this as the
// database half of the cold target, not the whole cold target.
func BenchmarkEnvelopeColdPage(b *testing.B) {
	pool := testPool(b)
	userID := createUser(b, pool, "bench-cold")
	const uidValidity = 4001
	rows := benchEnvelopes(userID, "INBOX", uidValidity, benchMailboxSize)

	repo := NewEnvelopeRepository(pool)
	ctx := b.Context()
	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		if _, err := repo.DeleteMailbox(ctx, userID, "INBOX"); err != nil {
			b.Fatalf("clear mailbox: %v", err)
		}
		for i := range rows {
			if err := repo.Upsert(ctx, rows[i]); err != nil {
				b.Fatalf("upsert uid %d: %v", rows[i].UID, err)
			}
		}
		page, err := repo.List(ctx, userID, "INBOX", uidValidity, benchPageLimit, 0)
		if err != nil {
			b.Fatalf("list first page: %v", err)
		}
		if len(page) == 0 {
			b.Fatal("cold first page returned no rows")
		}
		durations = append(durations, time.Since(start))
	}
	reportLatency(b, durations)
}

// BenchmarkEnvelopeBatchFirstPage measures the database half of
// time-to-first-page after progressive sync: clear the mailbox, write only the
// newest page in one transaction (what StartColdSync does before page 1 can
// paint), and read page 1. The IMAP fetch that produces the rows is not part of
// this benchmark and cannot be measured in the VM without a live server.
func BenchmarkEnvelopeBatchFirstPage(b *testing.B) {
	pool := testPool(b)
	userID := createUser(b, pool, "bench-first-page")
	const uidValidity = 4002
	rows := benchEnvelopes(userID, "INBOX", uidValidity, benchMailboxSize)
	// Newest page: benchEnvelopes ascends by UID, and ListUIDs is newest-first,
	// so the head of the sync's page order is the tail of this slice.
	newest := rows[len(rows)-benchSyncPageSize:]

	repo := NewEnvelopeRepository(pool)
	ctx := b.Context()
	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		if _, err := repo.DeleteMailbox(ctx, userID, "INBOX"); err != nil {
			b.Fatalf("clear mailbox: %v", err)
		}
		if err := repo.UpsertBatch(ctx, newest); err != nil {
			b.Fatalf("write newest page: %v", err)
		}
		page, err := repo.List(ctx, userID, "INBOX", uidValidity, benchPageLimit, 0)
		if err != nil {
			b.Fatalf("list first page: %v", err)
		}
		if len(page) != benchSyncPageSize {
			b.Fatalf("first page has %d rows, want %d", len(page), benchSyncPageSize)
		}
		durations = append(durations, time.Since(start))
	}
	reportLatency(b, durations)
}

// BenchmarkEnvelopeBatchColdPage measures full mailbox population through the
// batched write path: clear the mailbox and write all 10k rows one page (50
// rows) per transaction, then read page 1. It is the replacement for
// BenchmarkEnvelopeColdPage's per-row Upsert baseline, and isolates the write
// cost from the IMAP fetch that produces the rows.
func BenchmarkEnvelopeBatchColdPage(b *testing.B) {
	pool := testPool(b)
	userID := createUser(b, pool, "bench-batch-cold")
	const uidValidity = 4003
	rows := benchEnvelopes(userID, "INBOX", uidValidity, benchMailboxSize)

	repo := NewEnvelopeRepository(pool)
	ctx := b.Context()
	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		if _, err := repo.DeleteMailbox(ctx, userID, "INBOX"); err != nil {
			b.Fatalf("clear mailbox: %v", err)
		}
		for i := 0; i < len(rows); i += benchSyncPageSize {
			if err := repo.UpsertBatch(ctx, rows[i:min(i+benchSyncPageSize, len(rows))]); err != nil {
				b.Fatalf("upsert page at %d: %v", i, err)
			}
		}
		page, err := repo.List(ctx, userID, "INBOX", uidValidity, benchPageLimit, 0)
		if err != nil {
			b.Fatalf("list first page: %v", err)
		}
		if len(page) == 0 {
			b.Fatal("cold first page returned no rows")
		}
		durations = append(durations, time.Since(start))
	}
	reportLatency(b, durations)
}

// benchEnvelopes builds n distinct envelope rows for one mailbox, newest UID
// last so the list's descending order is meaningful.
func benchEnvelopes(userID int64, mailbox string, uidValidity uint32, n int) []Envelope {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	out := make([]Envelope, n)
	for i := range out {
		uid := uint32(i + 1)
		out[i] = Envelope{
			UserID:       userID,
			Mailbox:      mailbox,
			UIDValidity:  uidValidity,
			UID:          uid,
			Flags:        int32(uid % 2), // every other message seen
			Envelope:     []byte(fmt.Sprintf(`{"subject":"Message %d"}`, uid)),
			ModSeq:       uint64(uid),
			Size:         int64(4096 + uid),
			InternalDate: base.Add(time.Duration(uid) * time.Minute),
		}
	}
	return out
}

// seedEnvelopeCache fills one mailbox with n envelope rows in a single round
// trip. It is benchmark setup, so it deliberately does not go through the
// per-row Upsert path the cold benchmark measures.
func seedEnvelopeCache(b *testing.B, pool *pgxpool.Pool, userID int64, uidValidity uint32, n int) {
	b.Helper()
	const query = `
INSERT INTO envelope_cache
    (user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate)
SELECT $1, 'INBOX', $2, g, (g % 2),
       jsonb_build_object('subject', 'Message ' || g),
       g, 4096 + g,
       $3::timestamptz - (g * interval '1 minute')
FROM generate_series(1::bigint, $4::bigint) AS g`
	ctx, cancel := context.WithTimeout(b.Context(), 30*time.Second)
	defer cancel()
	if _, err := pool.Exec(ctx, query, userID, uidValidity, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), n); err != nil {
		b.Fatalf("seed %d envelope rows: %v", n, err)
	}
}

// benchSearchTerm is the selective subject term the search benchmark looks for,
// mirroring internal/storage/sqlite's search benchmark so the SQLite trigram
// index and the Postgres scan are measured on the same results. Every 200th
// envelope in the corpus carries it, so a 10k mailbox holds ~50 matches.
const benchSearchTerm = "Falcon"

// seedSearchEnvelopeCache fills one mailbox with a 10k-envelope corpus in which
// every 200th subject is benchSearchTerm's phrase. It is benchmark setup, and,
// unlike seedEnvelopeCache, carries the rare term the search benchmark needs.
func seedSearchEnvelopeCache(b *testing.B, pool *pgxpool.Pool, userID int64, uidValidity uint32, n int) {
	b.Helper()
	const query = `
INSERT INTO envelope_cache
    (user_id, mailbox, uidvalidity, uid, flags, envelope, modseq, size, internaldate)
SELECT $1, 'INBOX', $2, g, (g % 2),
       jsonb_build_object(
           'subject', CASE WHEN g % 200 = 0 THEN 'Project Falcon status' ELSE 'Message ' || g END,
           'from', '[{"name":"Alice Example","mailbox":"alice","host":"example.test"}]'::jsonb,
           'to',   '[{"name":"Bob Example","mailbox":"bob","host":"example.test"}]'::jsonb),
       g, 4096 + g,
       $3::timestamptz - (g * interval '1 minute')
FROM generate_series(1::bigint, $4::bigint) AS g`
	ctx, cancel := context.WithTimeout(b.Context(), 30*time.Second)
	defer cancel()
	if _, err := pool.Exec(ctx, query, userID, uidValidity, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), n); err != nil {
		b.Fatalf("seed %d search envelope rows: %v", n, err)
	}
}

// BenchmarkEnvelopeSearchWarm measures a warm-cache search over a 10k-envelope
// mailbox on Postgres. Postgres has no full-text index over the envelope
// fields, so its Search scans the cached envelopes; this is the number the
// SQLite envelope_fts trigram index is compared against (the two share the
// corpus shape and the searched term).
func BenchmarkEnvelopeSearchWarm(b *testing.B) {
	pool := testPool(b)
	userID := createUser(b, pool, "bench-search")
	const uidValidity = 4100
	seedSearchEnvelopeCache(b, pool, userID, uidValidity, benchMailboxSize)

	repo := NewEnvelopeRepository(pool)
	ctx := b.Context()
	durations := make([]time.Duration, 0, b.N)
	for b.Loop() {
		start := time.Now()
		rows, err := repo.Search(ctx, userID, "INBOX", uidValidity, SearchFilter{Subject: benchSearchTerm}, 51, 0)
		elapsed := time.Since(start)
		if err != nil {
			b.Fatalf("search: %v", err)
		}
		if len(rows) == 0 {
			b.Fatal("search returned no rows")
		}
		durations = append(durations, elapsed)
	}
	reportLatency(b, durations)
}

// reportLatency records the p50 and p95 of the measured per-iteration durations
// as benchmark metrics, because a page-latency target is a percentile rather
// than a mean. The values are already per iteration, so ReportMetric must not
// scale them.
func reportLatency(b *testing.B, durations []time.Duration) {
	if len(durations) == 0 {
		return
	}
	sorted := append([]time.Duration(nil), durations...)
	slices.Sort(sorted)
	percentile := func(p float64) float64 {
		i := int(p/100*float64(len(sorted)-1) + 0.5)
		return float64(sorted[i]) / float64(time.Millisecond)
	}
	b.ReportMetric(percentile(50), "p50-ms")
	b.ReportMetric(percentile(95), "p95-ms")
}
