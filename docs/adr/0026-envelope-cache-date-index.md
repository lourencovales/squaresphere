# The envelope cache's list order lives in one index, and columns nothing reads are gone

**Status:** accepted (v1.11). Recorded here from the migration comments and the
code, because the ruling existed only as prose in `docs/deployment.md` and in
`migrations/{postgres/0012,sqlite/0013}_date_index.sql`.

## Context

Every envelope read pages with one order: `envelopeOrder` in
`internal/cache/envelopes.go` is
`ORDER BY internaldate DESC NULLS LAST, uid DESC`, and the SQLite store's reads
repeat it verbatim (`internal/storage/sqlite/cache.go`).

`0001_init.sql` declared `envelope_cache_date_idx` as
`(user_id, mailbox, uidvalidity, internaldate DESC)` in both dialects, which was
neither that query's order nor a total one:

- Postgres defaults a `DESC` index key to **NULLS FIRST**, so the index did not
  sort the way the query asks.
- Neither dialect's key carried the `uid` tiebreak, so two envelopes with the
  same `internaldate` — the common case after a bulk import — had no defined
  order between them.
- The planner therefore could not walk the index to satisfy `LIMIT`; it sorted
  the whole mailbox range. Measured on a 60 000-row INBOX with
  `EXPLAIN (ANALYZE, BUFFERS)`: a parallel seq scan and a top-N heapsort over
  1681 shared buffers in 22.5ms, against an index scan over 6 buffers in 0.06ms
  once the index matched the order.

The same migration also drops seven columns nothing read: `envelope_cache`'s
`decode_state`, `decode_error`, `decode_attempts`, `decode_last_attempt`, and
`mailbox_index`'s `uid_list`, `sort_field`, `valid`. The first four were written
by two adapters and read by nothing, and three of them recorded a wrong value
twice over — an empty header section read as a clean decode, and a failure mark
that the upsert kept forever while the attempt count could only ever read 1. The
last three were never written at all.

## Decision

- **One index carries the list order**, `envelope_cache_date_idx`:
  - Postgres (`0012_date_index.sql`):
    `(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)`.
  - SQLite (`0013_date_index.sql`):
    `(user_id, mailbox, uidvalidity, internaldate DESC, uid DESC)` — SQLite
    already sorts NULLs last under `DESC` and rejects `NULLS LAST` inside an
    index definition, so the null placement is dialect-specific and the order it
    produces is the same. `TestEnvelopeDateIndexMatchesTheListOrder` pins each
    statement's text for exactly that reason.
- **The old index is dropped, not kept beside the new one.** Its key is a prefix
  of the new one, so it served no query the new index does not.
- **No stored sort-date column and no expression index.** The order is
  expressible in the index key in both dialects, so a derived column would add a
  writer, a backfill and a drift risk to buy nothing. A functional index would
  buy nothing either: `NULLS LAST` is index-key syntax, and the missing `uid`
  tiebreak was the other half of the defect.
- **The seven unread columns are dropped in the same migration.** Dropping them
  is not reversible — their data is gone and no down-migration can reconstruct
  the decode marks of rows that were never fully parsed. Migrations stay
  forward-only; the route back is the pre-upgrade backup.

## Considered Options

- **A materialised `sort_date` column on `envelope_cache`.** Rejected: it needs a
  writer on every insert and update, a backfill for existing rows, and a drift
  check for the case where it disagrees with `internaldate` — three new failure
  modes to make an ordering the index already provides.
- **A functional index over `COALESCE(internaldate, …)`.** Rejected: it would
  express the NULL placement as an expression when the dialect already lets the
  key declare it, and it would still leave the key non-total without `uid`. The
  two dialects would also stop declaring the same index, which
  `migrations/schema_test.go`'s lockstep tests exist to prevent.
- **Order by the FTS index instead.** Rejected: `envelope_fts` is SQLite-only
  (`0008` in that set has no Postgres counterpart) and FTS5 is a match index, not
  an ordered one. Ordering is a separate concern from searching, and the Postgres
  deployment must page identically.
- **Keep both indexes and let the planner pick.** Rejected: the old key is a
  strict prefix of the new one, so the second index costs writes and space for no
  plan it can win.

## Consequences

- Paging is an index walk to the `LIMIT` in both dialects, and both dialects
  return rows in the same order for the same data.
- **On SQLite the migration rewrites the table.** `ALTER TABLE … DROP COLUMN`
  rewrites the rows, so the upgrade's cost there is a table rewrite under a lock,
  not the index change; on Postgres it rewrites no table and the downtime is the
  migration transaction. `webmail-migrate` writes no dump, so the backup before
  this step is the operator's (VACUUM INTO on SQLite, `pg_dump` on Postgres).
- **A column that comes back needs a new migration, a writer and a reader.** The
  decode bookkeeping is not to be reintroduced "for diagnostics": a column with a
  reader is a schema change with a test, and a column without one is what this
  migration removed. If a reader appears, add the column forward with its writer
  in the same change; do not resurrect the old one on the argument that the
  migration is already there.
