# 01: Enforce the CGO-free build

**Type:** task
**Blocked by:** —
**Status:** resolved

Make "no CGO" an enforced property rather than an accident. Today nothing sets
`CGO_ENABLED`, so a future cgo dependency (a SQLite driver, or anything else)
would only fail on a machine without a C compiler, and the shipped binary would
silently stop being self-contained.

## Work

- `.gitea/workflows/ci.yaml`: run the `build` step in both jobs with
  `CGO_ENABLED: "0"` (step-level env), named to say so.
- `.gitea/workflows/release.yaml`: `CGO_ENABLED: "0"` at job level, so the
  sanity build and the cross-build are both cgo-free.
- `scripts/ci.sh`: build and vet with `CGO_ENABLED=0`.

## Why not the whole job

The race detector **requires cgo** (`go test -race` fails with
`-race requires cgo` when `CGO_ENABLED=0`). A blanket job-level env would break
the existing `-race` test step. The **build** is what proves the binary is
cgo-free, so the constraint lives on the build steps.

## Acceptance criteria

- A cgo-requiring dependency makes the CI build step fail (`go build ./...`
  under `CGO_ENABLED=0` errors).
- The race step still runs with cgo, so coverage/race results are unchanged.
- `./scripts/ci.sh` passes end to end on the dev stack.

## Verification

- `CGO_ENABLED=0 go build ./...` and `./scripts/ci.sh` run locally;
  an independent `reviewer` pass.

## Resolution

Implemented in `5f57b91`. The reviewer's P1 (the `v0.7` branch was missing from
`ci.yaml`'s filters, so the new build step never ran here) and both P2s are fixed
in the follow-up commit: `v0.7` was added to both branch lists at the time (the
list was later replaced by the self-maintaining `v*` glob in `ab05eeb`), ticket
03 now names
`StrictPragmas(true)` and bounded-pool work, and the spec records FTS5/benchmarks
as out of scope.
