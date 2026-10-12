# 04: Dual migrations

**Type:** task
**Blocked by:** 02
**Status:** resolved

The migrator embeds raw `.sql` per dialect and takes
`pg_advisory_xact_lock` to serialise runners. SQLite needs its own set and a
different lock story.

## Work

- Two sets (`migrations/postgres/`, `migrations/sqlite/`) versioned in lockstep,
  sharing the existing runner and `schema_migrations` table.
- Port the seven migrations: identity columns → `INTEGER PRIMARY KEY`, `jsonb` →
  `TEXT`, `bytea` → `BLOB`, `inet` → `TEXT`, `timestamptz` → `INTEGER`,
  `now()` defaults → application-supplied or `CURRENT_TIMESTAMP` as the
  conformance suite requires.
- Runner: the advisory lock becomes a no-op for SQLite (it serialises writers
  anyway) behind a per-dialect hook.
- A test asserting both sets reach the **same schema version** and expose the
  **same table/column set**, so the two cannot drift silently.

## Acceptance criteria

- A fresh SQLite file migrates to the current version on first start.
- The schema-equality test fails if either set drifts.
- Postgres migrations are unchanged in effect.

## Verification

- Migration tests for both dialects; an independent `reviewer` pass.

## Resolution

Implemented in `768dbfb`; reviewer verdict **OK** (no P0/P1). The seven Postgres
migrations moved to `migrations/postgres/` **byte-identical** (sha256 compared
across the move, and independently re-checked); `migrations/sqlite/` mirrors them
in lockstep; the runner is now dialect-aware (`migrationTx` + a lock hook, with
`pg_advisory_xact_lock` kept for Postgres and a no-op for SQLite) and
the `schema_migrations` table is unchanged in effect. `modernc.org/sqlite
v1.60.1` is added and `CGO_ENABLED=0 go build ./...` still passes.
Review P2s: the **`sessions.last_seen` insert requirement** is now recorded in
ticket 03 with a pinning test (a verbatim port would write 0 and break idle
reporting); the migration-level equality test's blind spot (nullability and
`ON DELETE` actions beyond `sessions`) is assigned to ticket 05.
