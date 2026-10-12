# 03: SQLite repositories

**Type:** task
**Blocked by:** 04 (the repositories need the SQLite schema to exist)
**Status:** resolved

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
- **Route both CLIs through the seam.** `cmd/webmail-rotate-key` and
  `cmd/migrate` import `internal/store` directly today, so a SQLite deployment
  could not rotate its vault key or run migrations. Extend the session seam with
  the rotation operations (`RotationRows`/`RewritePassword`) and have both CLIs
  open the backend via `storage.Open`, so either driver works. Add tests: a
  rotation round-trip against SQLite (a session sealed under key A is readable
  under key B afterwards), and `cmd/migrate` selecting the configured driver.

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
  carries its own page cache. Open with `_txlock=immediate` and
  `_pragma=foreign_keys(1)` as `MigrateSQLite` documents, plus
  `_time_integer_format=unix` + `_inttotime` (ticket 04's schema stores
timestamps as unix seconds).

## `last_seen` is application-supplied on SQLite

Ticket 04's SQLite schema cannot give `sessions.last_seen` a real timestamp
default (`ALTER TABLE … ADD COLUMN` refuses `unixepoch()`/`CURRENT_TIMESTAMP`), so
the column is `DEFAULT 0`. The Postgres repository relies on the opposite —
`internal/session/session.go` omits `last_seen` on insert and lets
`DEFAULT now()` fill it. A verbatim port would therefore write **0**, breaking
idle-vs-active reporting and `ORDER BY last_seen DESC`.

So the SQLite session repository **must** insert `last_seen` explicitly and use
`unixepoch()` in `Touch` where Postgres uses `now()`.

- Acceptance: a test asserts a freshly created session has a **non-zero**
  `last_seen`, and that a touched session's `last_seen` advances.

## Acceptance criteria

- Each repository passes its unit tests against SQLite.
- Behaves the same as Postgres for the paths ticket 05's conformance suite
  covers (upsert idempotence, ordering by `internaldate`, session expiry,
  rate-limit windows, unique-violation mapping).
- No pgx type leaks into the SQLite implementation.

## Verification

- Per-repository tests; the conformance suite (05); an independent `reviewer`
  pass.

## Resolution

Implemented in `26cfe8b` and `1c316a6`; reviewer verdict **OK** (no P0/P1, and
confirmed no Postgres behaviour change). `internal/storage/sqlite` implements every
seam, `storage.Open` opens SQLite with WAL, `busy_timeout`, `foreign_keys(1)`,
`_txlock=immediate`, unix-seconds time, `StrictPragmas(true)`, and a bounded
pool, and both CLIs route through the seam (SQLite vault rotation round-trips in
a test).
End-to-end evidence: the app ran with `storage.driver = "sqlite"` on a fresh
file and the **browser smoke harness scored 18 PASS / 1 SKIP** against it.
Two reviewer P2s are documentation-level and move to ticket 06: SQLite's
`lower()` folds ASCII only (a non-ASCII case-insensitive search match can hit on
Postgres but miss on SQLite), and unix-second truncation can flip an expiry in
the final second.
