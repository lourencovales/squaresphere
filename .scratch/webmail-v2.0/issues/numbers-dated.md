# Measured numbers are dated, not "current"

**Status:** resolved
**Type:** task
**Blocked by:** none

**Decision (grill, 2026-12-05).** A number nobody regenerates is drift. State
what was measured, on what, and stop claiming currency.

## Symptom

`docs/coverage.md` heads a 29-row percentage table "Current picture … measured …
at v1.7.3". The repo is past v1.11. `docs/benchmarks.md` carries figures whose
provenance is stated per entry but whose header implies a current picture.

## Done means

- The coverage percentage table is gone; `docs/coverage.md` keeps the command,
  what to look for, and the packages where coverage is deliberately thin.
- `docs/benchmarks.md` carries no "current" claim; every measured table names the
  commit, date and machine it was taken on.
- No document claims a measurement it did not take this release.
