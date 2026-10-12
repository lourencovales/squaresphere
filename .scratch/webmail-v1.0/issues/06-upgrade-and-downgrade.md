# 06: Tested upgrade path and an explicit downgrade story

**Type:** task
**Blocked by:** —
**Status:** open

## Context

`docs/deployment.md` §8 "Upgrade path" is honest: migrations are **forward-only**,
so a downgrade "needs a schema that the older binary can still read", and §7
"Backup" tells the operator to keep a pre-upgrade `pg_dump`. Migration *tests*
exist (`internal/store/migrate_test.go`, `internal/store/sqlite_migrate_test.go`,
`migrations/schema_test.go`), and §12 documents the SQLite → Postgres move.

What is missing for a 1.0 is a **tested upgrade from each supported prior
release**, not just a migration suite that runs from scratch. An operator
upgrading v0.7 → v1.0 is running a path no test covers today, and the failure
mode is their production database.

## Work

- **Supported upgrade sources (D14, settled during scoping): v0.9 only.** Anyone
  further behind upgrades through v0.9 first, and the guide must say so plainly
  rather than implying every historical release is a supported source. Record it
  in `docs/compatibility.md` (ticket `01`), not only here.
- Add tests that apply the **old schema, then the new migrations**, and assert the
  result matches a from-scratch database — for both backends. A fixture of the
  previous release's schema is the honest input; "run 0001 then 0002" is not the
  same thing as "upgrade a database an operator actually has".
- Cover the **data** as well as the shape: cached envelopes, sessions, calendar
  cache, the keyring, FTS5 index. State explicitly whether anything is dropped on
  upgrade and whether that is acceptable.
- Write the **downgrade story** as a decision, not a shrug: either a documented,
  tested "the previous release still reads this schema" guarantee, or an explicit
  "downgrades require restoring the pre-upgrade dump" with the exact steps. Put it
  in `docs/deployment.md` §8 and reference it from the compatibility policy.
- Confirm the SQLite → Postgres migration tool (§12) still works from the prior
  release's SQLite schema, since that is now a documented graduation path.

## Acceptance criteria

- An upgrade from **v0.9** is tested on both backends and produces the same
  schema and data as a fresh migration; that is the promise, and the guide states
  that earlier releases are upgraded through v0.9 first.
- The downgrade story is written, decided and reproducible by an operator.
- Anything dropped on upgrade is stated, with a reason.
- `docs/deployment.md` §8 links to the tested path and the compatibility policy
  names the supported upgrade sources.

## Verification

- Red-green: an upgrade test that fails against the pre-change schema before the
  test harness is corrected, and a demonstrated downgrade procedure.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
