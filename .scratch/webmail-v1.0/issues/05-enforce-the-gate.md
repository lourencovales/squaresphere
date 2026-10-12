# 05: Enforce the quality gate in CI

**Type:** task
**Blocked by:** —
**Status:** open

## Context

`scripts/ci.sh` runs the right things — `gofmt -l .`, `CGO_ENABLED=0 go build`,
`go vet`, the full suite under `-race` with a coverage profile, then the
integration suite — and `docs/coverage.md` records the picture (module total
**81.9%**, per-package figures such as `internal/mailparse` 94.9%,
`internal/sanitize` 94.8%). But the coverage step **prints and does not gate**:
`go tool cover -func=… | tail -n 1` is reporting only. Nothing fails when
coverage drops, and nothing fails when a package that had tests loses them.

For a 1.0, "the tests pass" should also mean "the test surface did not silently
shrink".

## Work

- Turn the coverage report into a **threshold gate**: fail the run below the
  recorded module total (with a small tolerance, or raise the recorded number and
  ratchet), and say in `docs/coverage.md` that the number is now enforced.
- Consider a **per-package floor** for the packages the pyramid leans on hardest
  (`internal/sanitize`, `internal/compose`, `internal/mailparse`,
  `internal/calendar`, `internal/storage/...`), so a well-covered package cannot
  quietly regress behind a rising average.
- Make the gate **usable by a human**: print the shortfall and the command to
  reproduce, rather than a bare exit code.
- Check the other silent gaps in the same pass: does CI fail if the integration
  suite *skips* (dev env absent) where it should run? Does the release workflow
  depend on the gate at all, or can a tag ship an untested tree?
- Keep `CGO_ENABLED=0` on the build steps only — the race detector needs cgo, as
  `ci.sh` already notes.

## Acceptance criteria

- `ci.sh` fails when coverage falls below the recorded threshold, demonstrated by
  temporarily lowering the threshold or the coverage.
- `docs/coverage.md` states that the number is enforced and how to reproduce the
  failure.
- The release path cannot publish a tree that fails the gate (or the gap is
  documented with a reason).

## Verification

- A red-green demonstration of the gate itself: show it failing, then passing.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
