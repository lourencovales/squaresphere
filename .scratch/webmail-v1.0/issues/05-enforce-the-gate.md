# 05: Enforce the quality gate in CI

**Type:** task
**Blocked by:** —
**Status:** resolved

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

**Resolved.** `scripts/check-gate.sh` enforces two things, and `scripts/ci.sh`
calls it:

- the **coverage floor** — the module total must be ≥ **80%**; and
- the **test-presence check** — every package that ships Go code must have at
  least one test, with exemptions listed explicitly and carrying a reason.

**Both are demonstrated to fail**, which is the only way a gate is worth
anything:

```text
COVERAGE_MIN=85 ./scripts/check-gate.sh <profile>
  ==> coverage floor: 80.5% (minimum 85%)
  coverage 80.5% is below the enforced minimum 85%.          exit 1

# every *_test.go removed from internal/auth:
  these packages ship Go code but no tests:
    ./internal/auth                                          exit 1

# a new package internal/tmpdemo with no tests:
    ./internal/tmpdemo                                       exit 1
```

**The premise had to be fixed first.** D16 chose 80% from the 81.9% in
`docs/coverage.md`, which was v0.1-era and omitted `calendar`, `dav`,
`addressbook`, `storage`, `managesieve` and the SQLite backend; the real total
was **78.34%**, so the floor would have failed on arrival. Rather than lower the
floor, the user chose to raise coverage for real:

- `internal/dav` **5.5% → 95.9%** — it carries the T11 SSRF boundary (cross-origin
  redirect refusal during discovery) and had two test functions for 472 lines;
- `internal/storage` **49.1% → 86.4%** — `IsUniqueViolation` on both backends
  (SQLite against a real database, since `*sqlite.Error` cannot be constructed);
- `internal/server`'s progressive-sync **read path and adapters 0% → 100%**
  (`ListMessages`, `envelopeWriter`, `indexWriter`) — the single-flight and
detached-fill behaviour was previously untested;
- plus `internal/config`, `internal/auth` and the module-root embed helpers.

Module total: **78.34% → 80.5%** (7531/9352 statements, 49 of margin).

**Two defects the work surfaced**, neither of them about the number:

1. **Coverage was flaky.** Five statements in `internal/sanitize` varied between
   identical runs: `RenderCache.Put`'s replace-existing-entry path was reached
   only when a concurrency test happened to interleave that way. It now has a
   deterministic test, which also pins real behaviour — a replacing `Put` must
   update in place, not duplicate the key.
2. **The gate had a bug of its own.** `exit 0` for an exempt directory inside
   the scan terminated the whole subshell, so every package sorting after
   `./internal/deps` went unchecked and a new test-less package passed. Caught by
   demonstrating the failure rather than trusting the `GATE OK`.

**Where it runs.** `./scripts/ci.sh` enforces both checks (it sources `dev.env`,
so the DB-backed tests contribute and the number is comparable). The Gitea
workflow runs the test-presence check only: the floor needs services its hermetic
runner does not have, and a floor measured without them would be a different,
lower number. `docs/coverage.md` now carries the real per-package table, says the
floor is enforced, and records that the old table was wrong.
