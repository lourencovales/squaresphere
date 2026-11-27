# 09: Schema-newer-than-binary gate

**Status:** resolved
**Type:** task
**Blocked by:** (none)

Our migration runner has a lower bound and no upper bound. `Store.Migrate`
(`internal/store/migrate.go:178`) and `MigrateSQLite` (`:196`) apply every embedded
migration whose version is not yet recorded in `schema_migrations`; nothing asks what
happens when the table already holds a version the binary has never heard of. That is
the rollback case: an operator deploys a newer build, the schema moves forward, then they
roll back to an older binary — which now runs happily against columns and constraints it
does not know, silently writing partial rows and mis-reading others. We support both
Postgres (`schema_migrations` with `version bigint PRIMARY KEY`, DDL at `:27-32`) and
SQLite (same table, `:36-41`) and keep the two migration sets in lockstep by test
(`migrations/schema_test.go`), so both dialects need the gate.

Aerion has it, and it is cheap: `ErrSchemaTooNew{DBVersion, BuildVersion}` with the
refusal raised *before* any migration is applied
(`internal/database/database.go:170-183` for the type and docstring, `:196-215` for the
gate, `:212` the return), caught by the app so the user gets an actionable message
(`app/app.go:388`), and explained by `docs/SQL_ROLLBACK.md`. This converts a silent
data-mangling failure into a startup refusal — the same rule as our "invalid config fails
fast with an actionable error".

## Acceptance

- New exported error in `internal/store`, e.g.
  `ErrSchemaTooNew{DBVersion, BuildVersion int64}`, whose `Error()` names both versions
  and states the remedy ("this database was migrated by a newer build; upgrade the binary
  or restore a pre-migration backup"). It must be reachable with `errors.As` from the
  caller.
- `applyMigrations` (the shared runner) reads the highest applied version and the highest
  embedded version and **returns the error before applying anything** when
  `applied > embedded`. Both dialects: `Store.Migrate` and `MigrateSQLite` are covered by
  the one change because they share the runner; a test proves each path.
- The startup path surfaces it as a refusal, not a stack trace: `cmd/migrate/main.go`
  prints the error and exits non-zero with the remedy line, and the server's boot path
  (wherever `Migrate` is first called in `cmd/webmail` / `internal/store`) logs it once at
  `error` with the versions as fields and exits non-zero. `go-verification`'s note applies:
  keep the message actionable, matching the config-validation style.
- Tests in `internal/store`:
  - a database migrated to version N, a runner built with only versions ≤ N-1 embedded ⇒
    `ErrSchemaTooNew` with `DBVersion = N`, and **no** schema change (assert a table added
    by migration N is still present and untouched);
  - the same through `MigrateSQLite` with a SQLite DSN;
  - a normal run (applied == embedded, and applied < embedded) is unaffected — this is the
    idempotence test that already exists, kept green;
  - `doc.go`/the type's docstring carries the rollback procedure, or `docs/dev-environment.md`
    gains a short "rolling back a build" section citing `docs/SQL_ROLLBACK.md` as aerion's
    precedent — decide in `## Comments` which file owns it in this repo (there is no
    `docs/SQL_ROLLBACK.md` equivalent today).
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/store/migrate.go`, `internal/store/migrate_test.go` (or a new
`schema_gate_internal_test.go`), `cmd/migrate/main.go`, the server boot path,
`docs/dev-environment.md` (rollback note).

## Comments

- **Where the rollback procedure lives:** on `store.ErrSchemaTooNew`'s docstring
  in `internal/store/migrate.go`. It is the one place every caller already reads
  (the error is what the operator sees), it cannot drift from the versions and
  the message the type carries, and `docs/dev-environment.md` is scoped to the
  dev environment rather than operator upgrade procedure. No
  `docs/SQL_ROLLBACK.md` equivalent is added today; aerion's file stays the
  precedent the docstring cites in spirit (upgrade, or restore the backup).
- **Two commands, one 12-line helper each.** `cmd/migrate` and `cmd/webmail` are
  separate `main` packages, so the schema-too-new log line is written once in
  each rather than inventing a shared package for it. Both take a logger and
  return "handled", which is what makes them testable.

## Implementation

Files touched:

- `internal/store/migrate.go` — new exported `ErrSchemaTooNew{DBVersion,
  BuildVersion}` (value error, wrapped-error reachable); `applyMigrations` reads
  the highest applied and highest embedded version and returns it **before**
  applying anything when `applied > embedded`, so `Store.Migrate` and
  `MigrateSQLite` are both covered by the one gate. `Migrate`/`MigrateSQLite`
  docstrings name the refusal.
- `cmd/migrate/main.go` — `logSchemaTooNew` logs the refusal at `error` with
  `db_version`/`build_version` fields (the message carries the remedy) and the
  process exits 1; other failures keep the `apply migrations` line.
- `cmd/webmail/main.go` — same handling on the `storage.Open` failure, which is
  where a SQLite backend migrates, so a rolled-back server refuses at boot
  instead of serving against a schema it does not know.
- `cmd/migrate/main_test.go`, `cmd/webmail/main_test.go` — the refusal's log
  record and the ordinary-error pass-through.
- `internal/store/schema_gate_test.go` — new.

Tests added:

- `TestApplyMigrationsRefusesANewerSchemaBeforeApplyingAnything` (no database:
  proves the gate returns before any migration SQL runs).
- `TestErrSchemaTooNewNamesBothVersionsAndTheRemedy` (message + `errors.As`
  through a wrap, the way `storage.openSQLite` wraps it).
- `TestMigrateRefusesSchemaFromANewerBuild` (Postgres; skips without
  `WEBMAIL_POSTGRES_DSN`).
- `TestMigrateSQLiteRefusesSchemaFromANewerBuild` (SQLite file DSN).
- `TestLogSchemaTooNewNamesBothVersions` and
  `TestLogSchemaTooNewLeavesOtherErrorsAlone` in both `cmd` packages.

Both refusal tests migrate a private database with the embedded set **plus** a
synthetic migration at version 9001 that creates `schema_gate_future`, then run
the build's own runner: it refuses with `DBVersion = 9001`, `BuildVersion = the
newest embedded version`, the newer build's table is still there, and
`schema_migrations` gained no row. Existing idempotence tests
(`TestMigrateIsIdempotent`, `TestMigrateSQLiteRecordsVersions`) stay green, and
the fresh-database tests cover `applied < embedded`.

Gate: `go build ./... && go vet ./... && go test ./...` pass. Postgres was up,
so the Postgres legs ran rather than skipped; `go test ./internal/store/
./internal/storage/... ./cmd/... -race` also passes with `WEBMAIL_POSTGRES_DSN`
sourced.
