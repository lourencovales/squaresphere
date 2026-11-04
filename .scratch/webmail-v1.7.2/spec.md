# webmail v1.7.2 — coverage floor

**Status:** resolved
**Source:** after v1.7.1 landed on main, the pre-release gate failed at 79.7%
against its enforced 80% floor. The same number was measured on `ca11fa3` in a
clean worktree, so the shortfall predates the navigation patch.
**Direction:** maintenance only. No behaviour, route, schema or template change;
tests, the coverage documentation and the tracker. The measurement basis is
unchanged — plain `go test ./... -coverprofile`, exactly what `scripts/ci.sh`
runs — so the floor keeps meaning what it meant.

## What was wrong

`docs/coverage.md` recorded 80.5% at the v1.0 work. Between then and v1.7 both
SQL backends grew the filtered list, the cross-folder search and the batch flag
write (`internal/cache` for Postgres, `internal/storage/sqlite` for SQLite), and
they were exercised only through the *server's fakes*
(`internal/server/cache_messages*_internal_test.go`). The server was verified;
the SQL implementations underneath it were not. `internal/cache` had fallen from
84.1% to 53.6% and `internal/storage/sqlite` from 80.2% to 68.8%.

## What closed it

Real tests against both databases, in-package where the harnesses already
existed: the quick filter's text OR and flag bitmask, page/count agreement,
bad-paging guards, `SetFlags` (batch, uncached UID, empty selection),
`Invalidate` and its idempotence, `SearchAll`'s cross-folder order and paging,
session deletion, and the SQLite ping. `docs/coverage.md` now carries the
measured table and the named remaining thin spots.

Result: `internal/cache` 53.6% → 84.5%, `internal/storage/sqlite` 68.8% → 81.9%,
module 79.7% → 80.7%. `./scripts/ci.sh` passes.

## Not in this release

No attempt at `internal/server`'s 915 uncovered handler-error statements, the
conformance suite's helper paths, or `internal/managesieve`'s unreachable live
server. They are recorded in `docs/coverage.md` as the next thin areas rather
than papered over.
