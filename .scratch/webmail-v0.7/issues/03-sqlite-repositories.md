# 03: SQLite repositories

**Type:** task
**Blocked by:** 02
**Status:** open

Implement the SQLite counterpart of every repository the app consumes, using
`database/sql` and `modernc.org/sqlite`.

## Scope

- `internal/store`: users, rate limit, identities, settings/calendar prefs,
  migration bookkeeping.
- `internal/session`: sessions and the vault (rotation stays a CLI concern).
- `internal/cache`: mailbox index, envelope cache, render cache, search
  (implemented by `internal/cache/search.go`).

- The two other `internal/store` consumers outside the server: `cmd/migrate`
  (ticket 04's dual migrations) and `cmd/webmail-rotate-key` (vault rotation over
  the sessions table). Rotation must keep working against SQLite, so the session
  repository it drives has to be reachable through the seam.

## Dialect work

- `$n` placeholders → SQLite's `?`/named parameters, per implementation (not a
  shared rewriter).
- `ON CONFLICT … DO UPDATE … RETURNING` ports almost verbatim (SQLite's UPSERT
  followed Postgres, `excluded.` included).
- `pgx.ErrNoRows` → `sql.ErrNoRows`; `pgconn` SQLSTATE `23505` → SQLite's
  `SQLITE_CONSTRAINT_UNIQUE`/rowid codes.
- Types: `bigint`→`INTEGER`, `text`→`TEXT`, `jsonb`→`TEXT` (JSON marshalled in
  Go), `bytea`→`BLOB`, `inet`→`TEXT`, `timestamptz`→`INTEGER` unix seconds.
- Timestamps: pin `_time_integer_format=unix` + `_inttotime`, and keep the
  existing nullable-time handling for `internaldate`.
- DSN handling: set the PRAGMAs through the DSN, not `Exec` (connection-scoped
  state is not reset between borrowers), call `StrictPragmas(true)` because the
  DSN comes from config, and **bound the pool** (`SetMaxOpenConns`/
  `SetMaxIdleConns`) — `database/sql` is otherwise unbounded and each connection
  carries its own page cache.

## Acceptance criteria

- Each repository passes its unit tests against SQLite.
- Behaves the same as Postgres for the paths ticket 05's conformance suite
  covers (upsert idempotence, ordering by `internaldate`, session expiry,
  rate-limit windows, unique-violation mapping).
- No pgx type leaks into the SQLite implementation.

## Verification

- Per-repository tests; the conformance suite (05); an independent `reviewer`
  pass.
