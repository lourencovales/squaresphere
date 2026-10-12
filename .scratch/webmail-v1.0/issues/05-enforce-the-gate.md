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

- Turn the coverage report into a **threshold gate** (D16): fail the run below
  **80%** module total, and say in `docs/coverage.md` that the number is now
  enforced and how to reproduce the failure. 80% is a deliberate floor rather than
  a quality target — the measured total is 81.9%.
- Add the **shrinkage check** D16 pairs with it: fail when a package that had
  tests loses them, or when a new package ships with none. This catches the
  failure the numeric threshold alone cannot — a coverage drop inside a package
  hidden by a rising average elsewhere.
- Make the gate **usable by a human**: print the shortfall and the command to
  reproduce, rather than a bare exit code.
- Check the other silent gaps in the same pass: does CI fail if the integration
  suite *skips* (dev env absent) where it should run? Does the release workflow
  depend on the gate at all, or can a tag ship an untested tree?
- Keep `CGO_ENABLED=0` on the build steps only — the race detector needs cgo, as
  `ci.sh` already notes.

## Acceptance criteria

- `ci.sh` fails when coverage falls below **80%**, demonstrated by temporarily
  lowering the threshold or the coverage.
- `ci.sh` fails when a package loses its tests, demonstrated the same way.
- `docs/coverage.md` states that the threshold is enforced and how to reproduce
  the failure.
- The release path cannot publish a tree that fails the gate (or the gap is
  documented with a reason).

## Verification

- A red-green demonstration of the gate itself: show it failing, then passing.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
