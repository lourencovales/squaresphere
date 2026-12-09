# Benchmarks

Measured numbers for the paths the blueprint names as performance-sensitive.
Each entry records the exact command, the machine and the date, and what the
result means so a later change can be compared against it rather than against a
memory.

**These are dated measurements, not a current picture.** Nothing here is re-run
by CI, and no number is a promise about your hardware: a figure taken on the dev
VM is a comparison point for the next change, not a capacity guarantee. The date
on an entry is the day it was taken; treat an undated figure as history.

## Sanitize throughput (blueprint 5.5)

Blueprint 5.5 sets the target **sanitize a typical marketing email in < 10ms**
and adds a render cache so a repeated open does not re-sanitize. The benchmarks
live in `internal/sanitize/bench_test.go`:

- `BenchmarkRenderBody` — the uncached cost: policy sanitize plus the
  remote/inline image rewrite, with no cache in front.
- `BenchmarkRenderCacheHit` — the served-from-cache cost: the entry is already
  present, so `RenderBody` is not run.

The subject is `marketingEmail` in `bench_test.go`: a 600px table layout with
inline styles, a remote hero image, a tracking pixel, two `cid:` inline images
and links. It is deliberately the heaviest realistic message, not a best case.

```sh
go test ./internal/sanitize/ -run '^$' -bench 'BenchmarkRender' -benchmem -benchtime=2s -count=3
```

Machine: AMD Ryzen 5 3600 (6 cores / 12 threads, `GOMAXPROCS=12`), linux/amd64,
Go 1.27.1. Recorded 2026-10-08.

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkRenderBody` | 180,066 – 190,728 | 62,746 – 62,921 | 1,044 |
| `BenchmarkRenderCacheHit` | 19.36 – 20.69 | 0 | 0 |

**Result.** A full sanitize of the marketing message runs in ~0.19ms, roughly
50× under the 10ms target. A cache hit costs ~20ns and allocates nothing, so the
cache removes essentially the entire sanitize cost on a repeated open. The
allocation count (1,044) is dominated by the two `golang.org/x/net/html` parses
(the sanitize policy parse and the remote-rewrite parse) and the bluemonday
sanitize; the cache hit path does no parsing at all.

### Tuning knobs these exercise

- **In-memory cache size (`sanitize.NewRenderCache(maxEntries)`).** Bounds the
  L1 LRU in entries; non-positive selects the default 256
  (`defaultRenderCacheEntries`). Size it to the working set of messages a user
  re-opens (a page of 50 message views at a time is well inside the default).
  Too small only costs re-sanitizes; it never changes correctness.
- **`SanitizeVersion`.** Not a size knob: bumping it makes every entry from the
  old policy a miss, in both L1 and the persisted L2, so it trades a one-time
  re-sanitize for correctness after a policy change.
- **Remote-image policy.** `RemoteAsk`, `RemoteNever` and `RemoteAllow` change
  how many images are rewritten. `RemoteAsk`/`RemoteNever` produce the same
  blocked body; `RemoteAllow` keeps the remote `src` and is the benchmark's
  subject. The persisted key collapses this to the `images_allowed` bit.
- **`benchtime` / `count`.** The numbers above are `-benchtime=2s -count=3`;
  increase `-count` for a tighter range before comparing a change.
- **Inline `cid:` map.** Populated in the benchmark so the resolver runs; an
  empty map takes the cheaper "unresolvable cid" branch.

### Persisted render cache (L2)

The second level, `internal/cache/rendercache.go` over the `message_render`
table, is not wall-clock benchmarked here: its cost is one indexed Postgres
point read (or one upsert) per deep cache miss, and it only runs when the
in-memory cache is cold (typically the first open after a restart). It removes
the ~0.19ms sanitize from that first open; measure it against the deployed
Postgres before treating its latency as free. Its correctness (round-trip,
version invalidation, per-user/UID keying, unsynced-mailbox miss) is covered by
`internal/cache/rendercache_test.go`.

## Envelope pagination on a 10k-message mailbox (blueprint 3.3 / 8.3)

Blueprint 8.3 caps the message-list page at **warm p95 < 50ms** and
**cold p95 < 500ms on 10k messages over loopback**. Progressive sync replaces
the cold gate: a cold folder paints its first page from a partial cache before
the full mailbox is populated, so the gate is now **(a) time-to-first-page p95
< 500ms on 10k** and **(b) a measured (not gated) full-population throughput**.
The benchmarks live in `internal/cache/bench_test.go`:

- `BenchmarkEnvelopePageWarm` — a page of 50 envelopes plus the lookahead row
  (`List(limit=51, offset)`), against a fully populated 10k-row mailbox, across
  four offsets (top page and deepest page). This is the read every later list
  does.
- `BenchmarkEnvelopeBatchFirstPage` — the database half of time-to-first-page:
  clearing the mailbox, writing only the newest page in one transaction (what
  `StartColdSync` does before page 1 can paint), then reading page 1.
- `BenchmarkEnvelopeBatchColdPage` — full population through the batched write
  path: clearing the mailbox and writing all 10k rows one page (50 rows) per
  transaction, then reading page 1.
- `BenchmarkEnvelopeColdPage` — the superseded per-row baseline: 10k single-row
  `Upsert`s, the cost the batched path replaced.

The IMAP fetch that produces the rows is *not* included in any of these; see the
caveat below. They need the dev Postgres (`SQUARESPHERE_POSTGRES_DSN`); without it
they skip, like the cache tests.

```sh
go test ./internal/cache/ -run '^$' -bench 'BenchmarkEnvelopePageWarm' -benchmem -benchtime=2s -count=3
go test ./internal/cache/ -run '^$' -bench 'BenchmarkEnvelopeBatchFirstPage' -benchmem -benchtime=2s -count=3
go test ./internal/cache/ -run '^$' -bench 'BenchmarkEnvelopeBatchColdPage' -benchmem -benchtime=1x -count=3
go test ./internal/cache/ -run '^$' -bench 'BenchmarkEnvelopeColdPage' -benchmem -benchtime=1x -count=3
```

Machine: AMD Ryzen 5 3600 (6 cores / 12 threads, `GOMAXPROCS=12`), linux/amd64,
Go 1.27.1, Postgres 17 in the same VM on a loopback port with stock
dev settings (autocommit, `synchronous_commit=on`). Warm and first-page numbers
first recorded 2026-10-08; the batched-path numbers recorded 2026-10-10 for
ticket 06.

| Benchmark | ns/op | p50-ms | p95-ms | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkEnvelopePageWarm` | 2,010,000 – 2,053,000 | 2.10 – 2.14 | 2.37 – 2.45 | 33,415 | 329 |
| `BenchmarkEnvelopeBatchFirstPage` | 7,249,986 – 7,657,550 | 7.13 – 7.50 | 8.74 – 9.47 | 66,175 – 66,217 | 1,242 |
| `BenchmarkEnvelopeBatchColdPage` | 1,021,089,484 – 1,047,124,618 | 1,034 – 1,064 | 1,034 – 1,064 | 6,560,512 – 6,563,372 | 181,753 |
| `BenchmarkEnvelopeColdPage` (per-row, superseded) | 18,429,000,000 – 19,522,000,000 | 18,430 – 19,522 | 18,430 – 19,522 | 6,620,016 | 179,476 |

The percentile metrics are printed by the benchmarks themselves (`p50-ms`,
`p95-ms`) and are computed over the iterations in one run, so the full-population
numbers are one sample each (`-benchtime=1x`): a p95 needs many samples and one
sample costs ~1s batched (~19s per-row).

**Result.** A warm page is **~2.1ms p50 / ~2.4ms p95**, roughly 20× under the
50ms target, and flat across the offsets measured.

**Time-to-first-page is met.** The database half of the first page — clearing
the mailbox, one batched transaction for the newest 50 rows, and the page read —
is **~7.1–7.5ms p50 / ~8.7–9.5ms p95**, roughly 50× under the 500ms target. On a
cold folder the request now waits only for this plus the IMAP fetch of 50
headers, not for the whole mailbox.

**Full population is ~18× cheaper.** Writing all 10k rows one page (50 rows) per
transaction is **~1.02–1.05s**, against **~18.4–19.5s** for the superseded
one-`Upsert`-per-message path: batching removes the per-row autocommit
transaction and WAL flush. It is still a per-page commit (200 transactions, 20k
statements), not a single-command `COPY`, so the remaining term is statement
round trips; a multi-row `INSERT` or COPY-to-staging remains the documented
follow-up if that is still too slow (design ticket 05, caveat 1). The IMAP fetch
half remains unmeasurable in the VM (no live server); on the real remote server
it would add to, never subtract from, these numbers.

### Tuning knobs these exercise

- **Cache population batching.** One transaction per fetched page
  (`UpsertBatch`) is in place and moved full population from ~19s to ~1.0s. The
  remaining cost is the per-row statement inside the page transaction; a
  multi-row `INSERT` or `COPY`-to-staging would cut it further if measured
  throughput is still poor.
- **Progressive first paint.** The cold first page waits only on the newest page
  (one SELECT, one UID list, one batch, one page read), not on the whole
  mailbox; the background worker fills older pages newest-to-oldest on a
  detached context. `limits.page_size` also sizes that first page.
- **`Postgres.MaxConns` / `MinConns`.** The read path issues one
  `index.Get` + one `envelopes.List` per page; the pool only matters once
  concurrent sessions contend. `imap.pool_size` bounds IMAP connections
  separately.
- **`limits.page_size`.** The default 50 sizes one `List`; a larger page reads
  more rows in the same round trip, a smaller page trades round trips for rows.
- **Envelope index.** `envelope_cache_date_idx`
  `(user_id, mailbox, uidvalidity, internaldate DESC)` serves the `ORDER BY
  internaldate DESC, uid DESC`; the 10k table is small enough that the plan
  stays clean.
- **`-benchtime` / `-count`.** Warm and first-page use `-benchtime=2s -count=3`
  for a stable p95; full population uses `-benchtime=1x` because one sample
  already costs ~1s batched (~19s per-row).

## Envelope search on a 10k-message mailbox (blueprint 03 / 8.3)

Search over the cached envelopes is measured on both backends so the FTS5
index's gain is a number, not an assumption. The benchmarks:

- `BenchmarkEnvelopeSearchWarm` / `BenchmarkEnvelopeSearchScan` in
  `internal/storage/sqlite/cache_bench_test.go` — a warm-cache search over a
  10k-envelope mailbox with ~50 matches (a selective subject term). The indexed
  run is answered by the `envelope_fts` trigram index; the scan run searches the
  same term's two-character prefix, too short for the trigram tokenizer, so
  `Search` falls back to the JSON scan and reads every envelope. The two select
  the same rows, so they compare the index and the scan on equal results.
- `BenchmarkEnvelopeSearchWarm` in `internal/cache/bench_test.go` — the same
  selective search on Postgres, which has no full-text index over the envelope
  fields and scans. It needs the dev Postgres (`SQUARESPHERE_POSTGRES_DSN`); without
  it the benchmark skips like the cache tests.

```sh
go test ./internal/storage/sqlite/ -run '^$' -bench 'BenchmarkEnvelopeSearch' -benchmem -benchtime=2s -count=3
go test ./internal/cache/ -run '^$' -bench 'BenchmarkEnvelopeSearchWarm' -benchmem -benchtime=2s -count=3
```

Machine: AMD Ryzen 5 3600 (6 cores / 12 threads, `GOMAXPROCS=12`), linux/amd64,
Go 1.27.1; Postgres 17 in the same VM on a loopback port. Recorded for v0.8
ticket 03 (the SQLite scan is the same work the pre-v0.8 search did).

| Backend | Path | mean | p95 |
| --- | --- | ---: | ---: |
| SQLite | `envelope_fts` trigram index | 2.54 ms | 2.71 ms |
| SQLite | JSON scan (the pre-v0.8 path) | 24.07 ms | 28.28 ms |
| Postgres | scan (unchanged) | 6.98 ms | 7.51 ms |

**Result.** On a 10k-mailbox, ~50-match search the FTS5 index is **~9.5× faster
than the SQLite scan** (2.54 ms vs 24.07 ms) and **~2.7× faster than the
Postgres scan**, which is left unchanged. The index does not move the Postgres
backend; it closes the SQLite/Postgres gap for an embedded install.

### Tuning knobs these exercise

- **Tokenizer and term length.** The trigram tokenizer only answers terms of
  three or more runes; a shorter term falls back to the JSON scan (`ftsPhrase`
  in `internal/storage/sqlite/cache.go`), so a two-character query sees the
  24 ms path, not the 2.5 ms one.
- **`envelope_fts` maintenance.** AFTER INSERT/DELETE/UPDATE triggers keep the
  index in step on every write, including the batched sync; a flags-only write
  (`SetFlag`) does not churn it. A rebuild is O(rows) writes and is a
  maintenance-time repair, not a request-path call.
- **Result selectivity.** The corpus is deliberately selective (~50 of 10k). A
  broader term reads more rows on the scan; the index scales with the match set,
  not the mailbox.
- **`-benchtime` / `-count`.** `-benchtime=2s -count=3` gives a stable p95; the
  scan is ~10× slower per iteration, so increase `-count` for a tighter range.

## Full open path — fetch + parse + sanitize (blueprint 8.3)

Blueprint 8.3 names the "full open path (fetch+parse+sanitize)". The benchmark
lives in `internal/server/bench_internal_test.go`:

- `BenchmarkMessageOpen` drives `handleMailMessage` with a fake `MessageSource`
  that parses the same raw header/part bytes a UID FETCH returns, so the
  handler really parses (`mailparse`), sanitizes and remote-rewrites the HTML,
  wraps it in the sandboxed frame document, and renders the message template.
  The UID advances each iteration so the render cache misses and the sanitize
  is genuinely re-run. Only the IMAP socket is faked.

```sh
go test ./internal/server/ -run '^$' -bench 'BenchmarkMessageOpen' -benchmem -benchtime=2s -count=3
```

| Benchmark | ns/op | p50-ms | p95-ms | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkMessageOpen` | 281,541 – 289,345 | 0.248 – 0.251 | 0.505 – 0.539 | 144,425 | 1,411 |

**Result.** A full HTML-only open costs **~0.28ms** (p95 ~0.53ms), against no
explicit target but well inside one frame budget. It is dominated by the two
`golang.org/x/net/html` parses (sanitize policy and remote rewrite) plus the
bluemonday pass, the same allocations the sanitize benchmark reports; the MIME
parse is a small share of the 1,411 allocations. A repeated open of the same
message is served by the render cache instead (see the sanitize section).

### At the per-part cap (ticket 12)

`BenchmarkMessageOpenAtThePartCap` opens a message whose HTML part is at
`mailparse.DefaultMaxPartBytes` (1 MiB), in two shapes: *cache hit* repeats the
same message so the render cache serves the sanitized body, and *cache miss*
advances the UID so the sanitizer runs. The hit shape is the reader paging back
through one long message, and it is where the work the render cache did not
cover showed up: the self-dark scan over the raw part, and building the frame
document (a parse, four tree walks and a serialize) again on every open.

```sh
go test ./internal/server/ -run '^$' -bench 'BenchmarkMessageOpen' -count=5 -benchmem
```

Machine: AMD Ryzen 5 3600 (6 cores / 12 threads, `GOMAXPROCS=12`), linux/amd64,
Go 1.27.1. Recorded 2026-12-01, before and after caching the dark answer on the
render entry and the frame document under a key extended with its own inputs.
Each figure is the median of `-count=5` on the same machine in one session.

| Benchmark | before ns/op | after ns/op | change |
| --- | ---: | ---: | ---: |
| `BenchmarkMessageOpenAtThePartCap/cache_hit` | 96,167,000 | 20,446,000 | −79% |
| `BenchmarkMessageOpenAtThePartCap/cache_miss` | 177,700,000 | 175,700,000 | −1% |
| `BenchmarkMessageOpen` (1.6 KB) | 264,280 | 264,040 | — |

**Result.** A repeat open of a cap-sized message fell from **~96ms to ~20ms**,
and its allocation count from 95,687 to 48,296 per open. The miss path is
unchanged within noise, as it should be: at the cap the sanitize pass itself
dominates a miss, so the two calls this removes were never a large share of it —
they were a large share of the *hit*, where nothing else ran.

**Corrected sentence.** The sanitize section's "the cache removes essentially
the entire sanitize cost on a repeated open" holds for the sanitize benchmark
(`BenchmarkRenderCacheHit`, ~20ns) and not for a repeated *open* at the cap: the
other per-open work — the MIME parse of a 1 MiB part above all — is what the
~20ms that remains is made of. The frame document is now cached under a key
extended with its dark answer and its return path, so the cap-sized entry also
holds the frame; the LRU bound (256 entries) is unchanged, so a message now
occupies two of them.

## IDLE wake-to-UI latency (blueprint 8.3) — proxy only

True IDLE wake-to-UI latency needs a live IMAP server (the IDLE notification)
and a browser (the network and paint). Neither exists in the VM, so this is the
**closest measurable equivalent**: the server-side portion from the update bus
publishing a mailbox-change event to the long-poll handler writing its
out-of-band swap response.

`BenchmarkIdleWakeToSwap` in `internal/server/bench_internal_test.go` subscribes
a real `WatcherManager` + `internal/updates` bus, publishes one `KindNew` event,
and measures until `handleMailUpdates` has re-synced the folder, rebuilt the
folder tree and message list, and rendered the OOB swap fragment to a recorder.

```sh
go test ./internal/server/ -run '^$' -bench 'BenchmarkIdleWakeToSwap' -benchmem -benchtime=2s -count=3
```

| Benchmark | ns/op | p50-ms | p95-ms | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkIdleWakeToSwap` | 799,822 – 811,068 | 0.739 – 0.743 | 1.099 – 1.137 | 244,815 | 3,936 |

**Result.** The server-side wake costs **~0.80ms** (p95 ~1.1ms) for a 50-row
page. **This is a floor, not the end-to-end number:** it excludes the IMAP IDLE
detection inside the watcher, the watcher goroutine scheduling, the network
round trip to the browser, and the browser paint. The end-to-end figure must be
measured against a live mail server and a browser before it is quoted; the
value here only rules the *server* work in or out as a bottleneck (it is not
one).

### Tuning knobs these exercise

- **`WatcherManager` idle timeout / watcher lifetime.** `IdleTimeout` (default
  `30s`) keeps the watched connection alive across page navigations; a negative
  value stops it immediately. It does not change the measured wake, only how
often the IDLE connection is rebuilt.
- **Page size and folder tree size.** The swap rebuilds the whole tree and one
  `page_size`-row list; a larger `limits.page_size` or a deep folder tree grows
  the render.
- **`internal/updates` subscriber buffer.** `DefaultSubscribeBuffer` (16)
  keeps the bus non-blocking for a slow consumer; it bounds dropped events, not
  latency.

## Tuning knobs (all paths)

The knobs the numbers above exercise, and the server-side knobs from the
deployment docs that are not benchmarked here because they are Dovecot's:

| Knob | Where | Effect |
| --- | --- | --- |
| `imap.pool_size` | Squaresphere config | IMAP connections per pooled user; keep ≤ Dovecot's `mail_max_userip_connections`. |
| `limits.page_size` | Squaresphere config | Rows one list page / one OOB swap renders; default 50. |
| `postgres.max_conns` / `min_conns` | Squaresphere config | Cache-read concurrency; one `Get` + one `List` per page. |
| `session.ttl` / `session.idle_ttl` | Squaresphere config | Session and vault lifetime, not the cache. |
| `sanitize.NewRenderCache(maxEntries)` | code (`defaultRenderCacheEntries` = 256) | Bounds the L1 render cache; a miss re-sanitizes (~0.19ms). |
| `sanitize.SanitizeVersion` | code | Bumps invalidate every cached render; not a size knob. |
| `mail_max_userip_connections` | Dovecot | Cap on concurrent IMAP connections per user/IP; must cover `imap.pool_size` + the IDLE watcher. |
| `imap_idle_notify_interval` | Dovecot | How often Dovecot sends IDLE keep-alives/notifications; longer means fewer wake-ups, more latency in the proxy above. |
| `mail_always_cache_fields` | Dovecot | `imap.envelope imap.bodystructure` makes the batched list/open FETCHes cheaper. |
| mailbox format | Dovecot | sdbox vs maildir: sdbox batches better for the multi-message FETCH pattern. |

The envelope cache has **no TTL or GC in v0.1**: rows are durable per
UIDVALIDITY and removed by wipe/expunge, so there is no cache-expiry knob to
tune. Adding a TTL is future work.

