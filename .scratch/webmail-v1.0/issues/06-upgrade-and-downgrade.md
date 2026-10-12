# 06: Tested upgrade path and an explicit downgrade story

**Type:** task
**Blocked by:** 01
**Status:** resolved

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

**Resolved, and it found a serious bug.**

**The upgrade is schema-neutral.** v1.0 adds **no migration**: the migration sets
are byte-identical to v0.9 (seven shared migrations plus the SQLite-only FTS
index, verified with `git ls-tree` against the tag). So the v1.0 upgrade from
v0.9 is a **binary replacement** — the migration run is a no-op that writes
nothing, the schema is identical before and after, and users stay signed in
because sessions and vault ciphertext are untouched.

**The downgrade is therefore a binary swap too**: a v0.9 binary reads a v1.0
database as-is, with no schema rollback because none happened. Both stories are
now in `docs/deployment.md` §8, along with the supported source (**v0.9 only**;
older installations go through v0.9 first) and the one caveat — a key rotated
under v1.0 needs its retired key present for a v0.9 binary to read old rows,
which v0.9 supports identically.

**The tripwire.** `migrations/schema_test.go` gains
`TestMigrationSetIsTheV1GoldenSet`, which pins the exact migration set. Adding a
migration ends the plain binary-swap downgrade, so it has to be a deliberate act:
the test fails with the instruction to update the upgrade/downgrade story first.
Demonstrated firing by adding a dummy migration.

### The bug: the documented Postgres upgrade segfaulted

Running the documented path — `webmail-migrate` against the dev Postgres — gave:

```text
panic: runtime error: invalid memory address or nil pointer dereference
  internal/storage.(*Backend).Migrate(...)  storage.go:142
  main.main()                              cmd/migrate/main.go:48
```

`openPostgres` never set the `migrate` field, so `Backend.Migrate` dereferenced
nil. **Every operator upgrading a Postgres deployment with the documented tool
would have hit this.** Nothing caught it because the app never calls `Migrate`
(the schema is applied by `cmd/migrate`), and `cmd/migrate`'s own test only
exercised `migrationConfig` — config parsing — never a migration run.

Fixed by wiring `migrate: st.Migrate`, and `Backend.Migrate` now returns an error
rather than panicking when unset, because a segfault is a poor failure for the
tool an operator runs mid-upgrade.

**The tests I first added would not have caught it, which is the more useful
finding.** `TestMigrateThroughTheSeam` opened a **SQLite** backend, and
`openSQLite` already set `migrate` at v0.9 (`git show v0.9^{commit}:internal/storage/sqlite.go`
— it set `migrate` and `close`, while `openPostgres` set neither `migrate` nor
`ping`). So that test passed against the broken code, and my first write-up
claimed otherwise. The reviewer caught the claim independently.

It now runs **both drivers**: a `sqlite` subtest (present, idempotent over two
runs) and a `postgres` subtest that skips without `WEBMAIL_POSTGRES_DSN` and makes
the call that used to nil-dereference. Verified red-green by removing the wiring:

```text
without `migrate: st.Migrate` in openPostgres:
  --- FAIL: TestMigrateThroughTheSeam/postgres
with it:
  ok  internal/storage
without a DSN:
  --- PASS: .../sqlite   --- SKIP: .../postgres
```

`Backend.Maintain` also gained the same fail-closed guard, since the convention
an unset seam is a construction error rather than a nil call should not apply to
`Migrate` and `Ping` but not `Maintain`.

Claiming a regression test "would have caught it" without checking that the test
exercises the broken path is how the original bug survived in the first place.

**Re-verified live after the fix:**

```text
before:  7 rows, max version 7
run:     exit 0 — "migrations applied driver=postgres"
after:   7 rows, max version 7   (identical: the upgrade really is a no-op)
```

**Nothing is dropped, and the data is exercised.** The ticket asked whether an
upgrade drops anything: it cannot, because no migration runs. The live check is
the evidence — the v1.0 binary read a database created and populated by the v0.9
schema, with sessions intact (`/readyz` returned 200 afterwards, which requires
the store, and the session rows are the ones a v0.9 deployment had). The envelope
cache, the FTS5 index and the vault were untouched because the schema was.

The **SQLite → Postgres graduation path** (`docs/deployment.md` §12) is
unaffected for the same reason: it copies tables from the SQLite schema, which is
unchanged, and `internal/storage/migratestore` plus the shared conformance suite
still pass.

**Worth carrying forward:** this is the second time in this effort that a claim I
was about to document turned out to be wrong when I ran it (the first was the
coverage floor's premise, and rotation's premise before that). Reading the
deployment guide is not the same as following it.
