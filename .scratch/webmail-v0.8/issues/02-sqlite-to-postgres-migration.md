# 02: SQLite → Postgres data-migration tool

**Type:** task
**Blocked by:** —
**Status:** resolved

Let a small instance **graduate**: start on the embedded SQLite backend, then
move the data to Postgres when the instance grows (more users, write concurrency,
or a hosted Postgres). The reverse direction is deliberately not supported —
Postgres is the scale answer, so downgrading to SQLite is not a path anyone
needs.

Today the only way across is hand-rolled SQL, and the release notes say so. This
ticket makes the supported direction a command.

## Work

- A CLI (e.g. `cmd/webmail-migrate-store`) that copies every **durable**
  application table from a SQLite database to a Postgres database, through the
  existing `storage.Open` seam (read via the SQLite driver, write via Postgres):
  `users`, `sessions`, `identities`, `user_settings`, `calendar_prefs`,
  `mailbox_index`, `envelope_cache`, and `message_render`. The session vault rows
  move **as-is** — the ciphertext is backend-independent and keyed by `key_id`,
  so no re-encryption is involved.
- Classify the two cache tables (`rate_limit` is transient; `message_render` is
  a cache) and either skip them by default or copy them behind a flag, and say
  which in the help text.
- **Preserve `users.id`.** Postgres declares it `GENERATED ALWAYS AS IDENTITY`,
  so inserting explicit ids needs `OVERRIDING SYSTEM VALUE` (or an equivalent)
  and the identity sequence must be advanced afterwards — otherwise the first
  user created after the migration collides. Every other table keys off that id,
  so this is the load-bearing detail.
- Convert representations on the way across: unix-second `INTEGER` → `timestamptz`,
  `TEXT` JSON → `jsonb`, `BLOB` → `bytea`, `TEXT` inet → `inet`, 0/1 → `boolean`.
- Be **idempotent and resumable**: upsert by primary key so a re-run after a
  failure continues rather than duplicating, and report a per-table row count.
- Verify before declaring success: compare source and destination row counts per
  table and refuse (non-zero exit) on a mismatch.
- Document the procedure in `docs/deployment.md` (SQLite → Postgres section):
  stop the app, keep a `VACUUM INTO` backup of the SQLite file, run the tool,
  point the config at Postgres, start.

## Acceptance criteria

- After a migration, the app starts against Postgres with the same users,
  sessions, identities, preferences, cached envelopes and rendered messages.
- A re-run is a no-op (idempotent), and an interrupted run resumes.
- The identity sequence is left correct: creating a new user after the migration
  does not collide and does not reuse an existing id.
- A row-count mismatch exits non-zero with a clear message.
- The Postgres-migrated state passes the existing cross-driver conformance suite.

## Verification

- An integration test that builds a populated SQLite database, migrates it into a
  schema-isolated Postgres, and asserts equality through the seam (the
  conformance suite can be reused as the comparison). An independent `reviewer`
  pass.

## Resolution

`cmd/webmail-migrate-store` over `internal/storage/migratestore`, commits
`a2ee395` and `9f581a6` on `v0.8-02`, merged into `v0.8` (`470002a`).

Copies every durable table through upserts keyed on the real primary keys, in FK
order, one transaction per table, so a re-run is idempotent and an interrupted
run resumes. `users.id` and `identities.id` keep their values (`OVERRIDING
SYSTEM VALUE`) and both sequences are advanced with `setval(seq, MAX+1, false)`,
correct for an empty table too, so the next created row cannot collide. `bytea`,
`jsonb`, `inet` and boolean conversions are pinned by tests, and a per-table
row-count mismatch exits non-zero.

Advice-of-review changes: the migrated state now actually runs the cross-driver
conformance suite, not just a field comparison (which is what the acceptance
criterion asks); the config-fallback failure is actionable rather than a dead end
over an irrelevant vault key; and two doc statements were corrected.

Independently reviewed; the fix pass was re-verified; verdict **OK**.
