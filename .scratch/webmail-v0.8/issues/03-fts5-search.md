# 03: FTS5-backed search and benchmarks

**Type:** task
**Blocked by:** —
**Status:** open

Search currently scans the cached envelopes with `LIKE`/`lower()` over the
`envelope_cache` table (and falls back to IMAP). The SQLite backend ships FTS5
(the driver's build includes it), so an embedded install can get a real index
instead of a scan — and the same work gives a place to measure.

## Work

- Add an FTS5 index over the searchable envelope fields (subject, from, to; the
  same set `internal/cache/search.go` filters on) as a new **SQLite** migration,
  kept in lockstep with the Postgres set version by version.
- Keep it in sync with `envelope_cache`: triggers, or explicit maintenance in
  the SQLite `Upsert`/`UpsertBatch`/`Delete`/`DeleteMailbox` paths. Trigger-based
  is fewer places to forget; say which in the migration comment.
- Wire the SQLite `Search` to prefer FTS5, falling back to the existing scan for
  patterns FTS5 cannot express (`MATCH` is not a substring match, so `LIKE`
  semantics need care — document the behavioural difference).
- **Do not change Postgres search**; if the two backends end up differing, assert
  the difference in the conformance suite rather than hiding it.
- Benchmarks: a `b.Loop()` benchmark for warm-cache search on a realistic seeded
  corpus, on both backends, so the gain (or its absence) is measured rather than
  assumed. Record the numbers in the ticket resolution.

## Acceptance criteria

- A SQLite search over the seeded corpus returns the same rows as before for the
  patterns the conformance suite exercises.
- Rebuilding the FTS index from scratch (a migration or a maintenance command)
  reproduces the index.
- Benchmarks run under `go test -bench` for both backends.
- Cache correctness holds: a deleted or flag-changed envelope is not returned by
  a later search.

## Verification

- Conformance cases for search on both drivers; benchmarks; independent
  `reviewer` pass.
