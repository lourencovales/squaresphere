# webmail-v1.7.2

Closed 2026-11-04: the coverage floor was restored by testing the SQL backends themselves instead of the
server's fakes, taking the module from 79.7% back over the enforced 80%.
Full ticket body is in git history under `.scratch/webmail-v1.7.2/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-04 — The measurement basis stays plain `go test ./... -coverprofile`, exactly what `scripts/ci.sh`
  runs, so the floor keeps meaning what it meant.
- 2026-11-04 — Where a backend is exercised only through the server's fakes, real database tests are added
  in-package rather than the floor being lowered or the package excluded.
- 2026-11-04 — The remaining thin spots (`internal/server`'s handler-error statements, the conformance helper
  paths, the unreachable ManageSieve live server) are recorded in `docs/coverage.md` rather than papered over.

## Superseded

Nothing — a measurement repair, not a behaviour change.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.7.2/`.

### 01-coverage-floor

**Status:** resolved · **Type:** task — Closed the coverage-floor drift with real SQL tests.
