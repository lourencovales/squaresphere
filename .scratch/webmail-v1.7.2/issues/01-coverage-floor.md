# 01: Close the coverage-floor drift with real SQL tests

**Status:** resolved
**Type:** task

The pre-release gate fails at 79.7% against its 80% floor, on this branch and on
`origin/main` alike. The cause is not the floor and not the measurement: both SQL
backends gained the filtered list, the cross-folder search and the batch flag
write since v1.0 and were only tested through the server's fakes.

## Acceptance

- `internal/cache` tests the Postgres implementation of `ListFiltered`,
  `CountFiltered`, `SetFlags`, `IndexRepository.Invalidate` and `SearchAll`.
- `internal/storage/sqlite` tests the SQLite implementations of the same methods,
  plus `SessionRepository.Delete` and `DB.Ping`.
- Each test pins a documented behaviour (the filter's subject-or-sender OR, the
  flag bitmask in both directions, page/count agreement, bad-paging guards, the
  uncached UID and empty slice in a batch, invalidate idempotence, cross-folder
  order and paging), not a statement count.
- The measurement basis is unchanged: `scripts/ci.sh` with the dev stack, plain
  `go test ./... -coverprofile`, floor 80%.
- `docs/coverage.md` carries the measured table and names what is still thin.

## Answer

`internal/cache/filtered_search_test.go` and
`internal/storage/sqlite/filtered_search_test.go` add the tests above.
`internal/cache` 53.6% → 84.5%, `internal/storage/sqlite` 68.8% → 81.9%, module
79.7% → 80.7%; `./scripts/ci.sh` passes. Remaining thin areas are recorded in
`docs/coverage.md` (`internal/server` error branches, the conformance suite's
helpers, `internal/managesieve`).
