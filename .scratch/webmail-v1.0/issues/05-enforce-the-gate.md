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

**Review.** A bounded `reviewer` pass confirmed the floor propagates as a
non-zero exit, the comparison is numeric and the right way round, the shrinkage
check fires for both a package losing all its tests and a new test-less package,
the exemption cannot leak, and — the check that mattered most — **no test was
weakened and no production code was moved to game the number**.

Its findings were handled:

- **P2, accepted and fixed.** `docs/coverage.md`'s "Coverage added by this
ticket" table was v0.1-era and now contradicted the table above it (`sanitize`
94.8% vs the real 91.9%, `imap` 85.9% vs 85.3%, `mailparse` 94.9% vs 94.6%). It
was not merely stale but misleading, since repeating those figures is how the
document came to carry a wrong module total for nine releases. Replaced with the
measured v1.0 contribution, and the v0.1 pass kept only as history with its
numbers deliberately not restated.
- **P3, accepted and fixed.** The release workflow ran no tests and no gate — a
`v*` tag would publish a tree nobody had checked. It now runs the test-presence
check, which needs no services. (The coverage floor stays in `ci.sh`, which has
them.)
- **P2, checked and did not reproduce.** The reviewer suspected the scan loop
could exit non-zero if an exempt directory sorted last, because the loop returns
its last body command's status. Tested directly with an exempt directory sorting
last: the loop exits **0**, because the body always ends on `continue` or the
trailing `if` (both status 0), and `set -e` does not fire on the non-final
operand of an `&&` list. Left as written rather than churning working code; the
behaviour is now on the record.
- The executable bit on `scripts/check-gate.sh` is recorded (`100755`), which the
reviewer could not check.

A scripted check now compares every percentage in the document's table against a
fresh profile, which is how the remaining 0.1 rounding drift on `internal/imap`
was found and fixed.
