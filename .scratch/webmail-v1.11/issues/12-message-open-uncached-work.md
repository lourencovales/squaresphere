# 12: Every message open re-does work the render cache does not cover

**Status:** resolved
**Type:** task
**Lane:** C — audit lane 3 (mail-security) findings 2, 3 and 10.
The whole-repo audit's report is not carried on `main`; the findings are
restated under **Brief**.
**Report finding:** 12 (should fix)
**Blocked by:** (none)

## Brief

Two calls sit outside the render cache on every message open:
`sanitize.SelfDarkStyling(args.HTML)` (`internal/server/message.go:660` — three
compiled regular expressions over the raw part, bounded only by the 1 MiB part
cap) and `sanitize.MessageDocument(body, …)` (`internal/server/message.go:663` —
one parse, four tree walks, one serialize). Both are paid again on every open,
including opens that hit the cached sanitized body. The lane's single-run
measurement is 45 ms + 23 ms for a 715 KB body and 138 ms + 68 ms for 2.1 MB,
against a documented "~0.28 ms" measured on a 1.6 KB message
(`docs/benchmarks.md:35,237`).

**The numbers are not evidence.** The report's own closing note says no
benchmarks were run, and lane C's figures are one VM, one core, single
`time.Now()` deltas — "good to an order of magnitude, not to 5%". This ticket
therefore opens with a benchmark, and the report's milliseconds are quoted
nowhere as a target.

**Decided:** answer "does this mail style itself dark" once, inside the render
path, and store the boolean on the cache entry; cache the finished frame
document under a key extended with its two per-message inputs.

## Reproduce first

`BenchmarkMessageOpenAtThePartCap` in `internal/server/bench_internal_test.go`
(where `BenchmarkMessageOpen` lives at `:106`): open a message whose HTML part is
at `DefaultMaxPartBytes`, in the shape the existing `marketingEmail` fixture
uses, and record `-benchmem`. The existing `BenchmarkMessageOpen` (1.6 KB) stays
and is the ticket's second measurement. Run both at HEAD:

```sh
go test ./internal/server -run '^$' -bench 'BenchmarkMessageOpen' -count=5 -benchmem
```

and paste the output into `## Comments`. A CPU profile of one open accompanies
it (`-cpuprofile`), because the point is which share each call takes.

## Acceptance

- **Performance is a threshold, not a delta.** `BenchmarkMessageOpen`'s ns/op at
  the part cap improves by **at least 20%** against the HEAD capture, comparing
  the median of `-count=5` on the same machine in the same session. The two runs'
  output goes in `## Comments`. If the improvement is under 20%, the ticket
  records the measured result, keeps whatever correctness fix it made, and
  closes as **no-change** on the performance claim — it does not report a
  sub-threshold delta as a win.
- `sanitize.RenderEntry` (or the render cache's entry type) carries the dark
  answer, set on the miss path; `internal/server/message.go` reads it instead of
  calling `SelfDarkStyling` per open.
- **A cache hit that still scans fails the test.** The assertion is an explicit
  call counter on the sanitize/dark-scan seam, not a proxy: the scan is reached
  through one package-level hook in `sanitize` that an in-package test can
  replace with a counting function, and the test asserts **zero** scans across
  repeated opens of the same message once it is cached, and exactly one on the
  first miss of a distinct message. A cache entry whose dark answer is true
  while the body carries no dark marker is not evidence and is not used.
- The frame document is cached under a key extended with its two per-message
  inputs (`DarkFilter` and the leave/back path), and a hit does no parse. The
  LRU bound and `SanitizeVersion` stamping are unchanged, and the cache's error
  path still treats a store failure as a miss.
- **The detector's semantics do not change.** `SelfDarkStyling` may become one
  lowercased substring scan instead of three regexes, but it must still match
  exactly what it matches today — the false-positive finding is dropped from
  this phase, so a cheaper scan that also stops matching `color-scheme: dark`
  in prose is a scope change and fails review. A test pins the match set
  (positive and negative cases) across the rewrite.
- `docs/benchmarks.md` gains the cap-sized row next to the existing one, with
  the machine and the date, so the "cache hit removes essentially the entire
  sanitize cost" sentence is either true at the cap or corrected.
- A message that is not in the cache behaves identically: same rendered bytes,
  same dark/styling outcome, asserted by comparing cached and uncached renders
  of the same message in a test.
- `go test ./internal/server/ ./internal/sanitize/` green, and the full suite
  green.

## Files likely touched

`internal/server/message.go`, `internal/server/bench_internal_test.go`,
`internal/sanitize/cache.go`, `internal/sanitize/render.go`,
`internal/sanitize/selfdark.go`, `docs/benchmarks.md`.

## Comments

The magnitude is measured, not self-reported. Machine and session: AMD Ryzen 5
3600, `-count=5 -benchmem`, median of the five. "Before" is `89c90a1` (the commit
before `dca4a6b`) with this ticket's benchmark harness carried onto it, since the
benchmark was written in the fix's own commit.

    before  cache_hit   96.0-104.2 ms   median  98.02 ms   95686 allocs/op  41.86 MB/op
    after   cache_hit   21.08-21.81 ms   median  21.08 ms   48296 allocs/op  32.06 MB/op
    before  cache_miss 177.6-208.1 ms    median 179.20 ms  502099 allocs/op 64.32 MB/op
    after   cache_miss 172.6-176.0 ms    median 175.29 ms  502101 allocs/op 64.32 MB/op

The hit improves 78.5% at the part cap, so the ticket's ≥20% threshold holds; the
miss is unchanged within noise, as recorded.

## Resolution

**Merged:** `fdfb1ed` (`merge v1.11-lane-c`); fix `dca4a6b`, re-measurement
recorded in `79e4886`.

**Pinning tests:** `TestRenderCacheScansForDarkStylingOnce`
(`internal/sanitize/cache_selfdark_test.go`) — exactly one scan for a miss, zero
across five hits, two for a second message — plus
`TestFrameDocumentComesFromTheRenderCache` and
`TestCachedAndUncachedOpensRenderTheSameDocument` (same bytes and same dark
outcome cached vs uncached). The benchmark is
`BenchmarkMessageOpenAtThePartCap` (`internal/server/bench_internal_test.go`).

**Measurement, independently re-measured.** AMD Ryzen 5 3600, `-count=5
-benchmem`, median of five: the cap-sized cache hit went **98.02 ms → 21.08 ms
(−78.5 %)**, allocations 95 686 → 48 296 per op; the miss was unchanged within
noise (179.20 → 175.29 ms). The lane C verdict called the magnitude
self-reported, so the benchmark was re-run independently and is recorded in
`79e4886`; the ticket's ≥20 % threshold holds with room.

**Review:** lane C verdict **OK with notes**; no P0/P1. The P2 it raised — that
the counter proves the mechanism but not the magnitude — is answered by the
re-run above.

**Scope held:** the dark detector's matching semantics did not change; the
regexes and `selfdark_test.go`'s pinned match set are untouched.
