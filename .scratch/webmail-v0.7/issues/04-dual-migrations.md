# 04: Dual migrations

**Type:** task
**Blocked by:** 02
**Status:** open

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
