# Benchmarks

Measured numbers for the paths the blueprint names as performance-sensitive.
Each entry records the exact command, the machine, and what the result means so
a later change can be compared against it rather than against a memory.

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

```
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
