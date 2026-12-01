# 20: Postgres writes its filter predicates four times where SQLite factored them once

**Status:** resolved
**Type:** task
**Lane:** D — audit lane 4 (storage-lean) finding 7 and lane 1 (imap-sync)
finding 9.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 20 (nice to have)
**Blocked by:** (none)

## Brief

The same JSON text predicate, flag masks and ordering appear inline in
`ListFiltered` (`internal/cache/envelopes.go:246-263`), `CountFiltered`
(`:269-287`), `Search` (`internal/cache/search.go:57-68`) and `SearchAll`
(`:114-127`). SQLite builds each once (`internal/storage/sqlite/cache.go:236-260`
for `listFilterConds`, `:296-335` for `searchConds`). The comments on both sides
promise that a page and its match count cannot disagree, and on Postgres that
promise is kept by hand in four places; the conformance suite compares the two
dialects, so a Postgres-only drift between a list and its count would pass
unnoticed.

**Decided: the reproduction is a characterization, not a compile failure.** A
test written against helpers that do not exist yet fails to compile, and a
compile failure is not a failing assertion — it proves the new shape is absent,
not that the old SQL was wrong. The first commit therefore **captures the SQL as
it is at HEAD** and the extraction is required to reproduce it byte for byte.

**Decided: the count query gains no `ORDER BY`.** `CountFiltered` is
`SELECT count(*)` and has no ordering today (none is meaningful for a count), so
the shared ordering clause is used by the three paging queries only —
`ListFiltered`, `Search`, `SearchAll`. This ticket does not add an `ORDER BY` to
the count: that would be a real SQL change dressed up as an extraction. The
shared `listFilterConds` returns the predicate fragment together with its
argument slice; the order clause is one separate constant those three queries
append.

## Reproduce first

1. **Capture, in `## Comments`, before any edit:** the four inline Postgres
   literals verbatim with their line ranges
   (`internal/cache/envelopes.go:246-263,269-287`,
   `internal/cache/search.go:57-68,114-127`), and the exact `(fragment, args)`
   pair SQLite's existing `listFilterConds` and `searchConds` produce today for a
   fixed matrix of filters — obtained by calling them from a scratch test in the
   `sqlite` package and printing the result. That capture needs a new file in
   that package, `internal/storage/sqlite/cache_capture_test.go`: `listFilterConds`
   and `searchConds` are unexported, so a test outside the package cannot call
   them, and this ticket may not edit the package's existing files (ticket 18 and
   19 own `internal/storage/sqlite/cache.go`). The file is scratch: its printed
   output is copied into `## Comments` and into the committed test below, and it
   is deleted before the ticket closes. It is the only `sqlite`-package file this
   ticket may write. That pair is the golden output for the dialect that already
   factors this work.
2. **Commit the golden strings as the test:** `TestEnvelopesListAndCountShareOnePredicate`
   in `internal/cache/envelopes_test.go` carries the HEAD Postgres strings as
   expectations for the extracted helpers (this compiles at HEAD — it only names
   strings at first) and the SQLite golden pairs for the mirrored helpers.
3. After the extraction, the helpers must produce **byte-identical** SQL and
   arguments to the captured strings for every case in the matrix. A mangled
   predicate is a test failure with both strings in the diff, not a review
   observation.

## Acceptance

- `internal/cache` gains `listFilterConds` and `searchConds`, mirroring SQLite's
  helpers, and each of the four Postgres sites calls them — so each predicate
  exists once per dialect, not four times.
- The extracted helpers return the fragment **and** the argument slice together,
  so a caller cannot take the SQL without its arguments.
- The ordering (`ORDER BY internaldate DESC NULLS LAST, uid DESC`) comes from one
  place for the three paging queries: a change to the order must not require
  three edits. `CountFiltered` keeps no `ORDER BY`, exactly as at HEAD. That
  ordering constant is also what ticket 09's index is built against, which is why
  this ticket lands first.
- Every query's SQL and arguments are **byte-identical** to the HEAD capture in
  `## Comments`, for the whole matrix: this is an extraction, and the SQL
  semantics and the produced row order do not change.
- A site that keeps its own literal fails the test — verified by reverting one
  call site locally and watching it fail (recorded in `## Comments`, not
  committed).
- The conformance suite passes on both dialects, and the existing filtered-list,
  count and search tests pass unchanged.
- The net diff is negative lines, recorded in `## Comments`.
- `go test ./internal/cache/ ./internal/storage/...` green.

## Files likely touched

`internal/cache/envelopes.go`, `internal/cache/search.go`,
`internal/cache/envelopes_test.go`, and the capture-only scratch test
`internal/storage/sqlite/cache_capture_test.go` (new; deleted before the ticket
closes).

## Resolution

**Merged:** `242ce57` (`merge v1.11-lane-d`); capture `c8d55b5` (compiles and
passes at HEAD), extraction `122cd57`.

**Pinning tests:** `TestEnvelopesListAndCountShareOnePredicate`
(`internal/cache/envelopes_test.go`) pins the four call sites' SQL, observed
through a `pgx.QueryTracer` rather than read from source, and
`TestEnvelopePredicateHelpersMatchTheCapturedSQL` pins the two helpers against the
same golden statements. `CountFiltered` still sends no `ORDER BY`, pinned
separately.

**Review:** lane D verdict **OK with notes**; the reviewer confirmed the four
statements are byte-identical, the helpers return `(fragment, args)` together,
and the scratch capture test under `internal/storage/sqlite/` is gone.

**Accepted P2s, carried forward:**

- **The SQLite golden pairs are not asserted.** The ticket asked for golden
  `(fragment, args)` pairs for the mirrored SQLite helpers. They were captured
  from the unexported helpers by the scratch test as the ticket allowed, but that
  file was deleted before close, and `internal/cache`'s test cannot call across
  into the `sqlite` package, so the committed pin covers Postgres only. The
  SQLite helpers were not touched by this diff and the mirroring is structural,
  but they have no byte-pin.
- **The net diff is +24 source lines, not negative.** The ticket predicted a
  negative count. Postgres numbers its bound parameters, so one shared search
  predicate needs a placeholder counter SQLite's anonymous `?` does not; the four
  literals cost 61 lines and the helpers plus the order constant and
  `limitOffset` cost 85 (+85 / −61 over `internal/cache/envelopes.go` and
  `internal/cache/search.go`). The duplication is gone, which is what the finding
  asked for; the line count claim does not hold and comments were not trimmed to
  manufacture it.
