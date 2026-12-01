# 09: The Postgres date index does not match the ORDER BY every list and search uses

**Status:** resolved
**Type:** task
**Lane:** D — audit lane 4 (storage-lean) finding 3.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 9 (should fix)
**Blocked by:** 20

## Brief

Every envelope read pages with `ORDER BY internaldate DESC NULLS LAST, uid DESC`
(`internal/cache/envelopes.go:205,259`, `internal/cache/search.go:70,131`), but
both dialects declare the index `(user_id, mailbox, uidvalidity, internaldate DESC)`
(`migrations/postgres/0001_init.sql:63-64`, `migrations/sqlite/0001_init.sql:68-69`),
pinned in `migrations/schema_test.go:563`. SQLite sorts NULLs last under `DESC`,
so its index matches. Postgres defaults to NULLS **first** for a DESC index key
and has no `uid` tiebreak, so its index is not the query's order and the planner
must sort the whole mailbox range before applying `LIMIT`. The DDL is
byte-identical between the two sets, so `TestMigrationSetsMatchSchema` cannot
see the difference.

**This is a hypothesis until measured.** The audit started no database and ran
no query plan (lane 4, "the Postgres legs of the conformance suite were not
run, so no dialect claim here is backed by a live query plan"). The `EXPLAIN`
capture is therefore part of this ticket's evidence — but, as the acceptance
below says, it is evidence and **not** a gate on whether the migration ships.

**Decided (migration posture): additive plus drop, authored by this ticket
alone.** One pair ships:

- `migrations/postgres/0012_date_index.sql`
- `migrations/sqlite/0013_date_index.sql`

(the sets are offset by one from `0008` on, so one version carries two
filenames). The pair holds this ticket's pinned index **and every one of ticket
18's seven `DROP COLUMN` statements**, and `migrations/schema_test.go`'s golden
lines move with it. Ticket 18 authors no part of it: it is code-side only, is
blocked by this ticket, and the two resolve together on the back of this one
migration.

**The pair ships even if the index does not.** Because the file carries 18's
drops, this ticket is the one exception to the phase's "no defect → no code
change" rule: a reproduction that fails to justify the index drops the **index**
from the migration, and the migration file still ships carrying 18's `DROP
COLUMN` statements. The file is never skipped, and 18 is never left without a
vehicle. See the spec's verification section for the rule's exact wording.

## Reproduce first

An `EXPLAIN (ANALYZE, BUFFERS)` capture of the list query against the dev
cluster (`pg_ctl -D /home/claude/webmail-pg/data -o "-p 55432 -k /tmp" start`;
DSN in `WEBMAIL_POSTGRES_DSN` in `/home/claude/webmail-dev/dev.env` — read the
file, never print it), recorded in `## Comments` before the migration, with the
seeded folder size that made the planner choose, and again after it. Then
`TestEnvelopeDateIndexMatchesTheListOrder` in `migrations/schema_test.go`: the
pinned index line for both dialects contains
`internaldate DESC NULLS LAST, uid DESC`.

The capture decides whether the **index** ships, not whether the migration is
written. It is recorded because the report's claim is a hypothesis: a plan that
already uses the existing index drops the index from the pair, and the pair is
still written and committed, because 18's `DROP COLUMN` statements need it and
cannot wait on a plan. The migration file is never skipped.

## Acceptance

- The before/after `EXPLAIN (ANALYZE, BUFFERS)` captures are in `## Comments`,
  with the folder size and the query used. A before-capture that already uses
  the existing index **drops the index from the migration** and is recorded as
  the report's hypothesis not reproducing; the pair still ships with 18's drops,
  and the acceptance below loses only its index clause.
- One new migration pair (both dialects) is written **either way**. When the
  capture justifies it, the pair replaces `envelope_cache_date_idx` with
  `(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)`;
  when it does not, the pair carries 18's drops and leaves the index untouched.
  Both sets change together, `TestMigrationSetsMatchSchema` stays green, and
  when the index ships the pinned index line in `migrations/schema_test.go:563`
  is updated to the new definition.
- The new SQLite filename is recorded in the `sqliteMigrationRenames` entry:
  `migrations/schema_test.go:383` declares
  `var sqliteMigrationRenames = map[string]string{…}`, keyed by the Postgres
  name, and `TestMigrationSetsInLockstep` (`:410`, which fails at `:421` with
  `expected 0012_date_index.sql`) resolves the SQLite side through it. The pair
  is therefore `"0012_date_index.sql": "0013_date_index.sql"`, added beside the
  existing `0011_user_dark_mail.sql → 0012_user_dark_mail.sql` line; a filename
  written for one dialect only fails the lockstep test.
- The **same** pair carries all seven of ticket 18's `DROP COLUMN` statements —
  the three decode columns and the four never-written columns — so the phase has
  one additive-plus-drop migration rather than two, and 18 is not left without a
  vehicle. The pair contains no other change: no column added, no column type
  altered.
- `migrations/schema_test.go`'s nullable and primary-key pins are updated only
  for what 18 drops (today `nullable envelope_cache: … decode_last_attempt …`
  gains and loses nothing else); nothing else in the golden schema moves.
  `TestMigrationSetIsTheV1GoldenSet`'s list gains the new filename in each
  dialect, and `docs/deployment.md` records the upgrade consequence the way each
  earlier migration did.
- The schema change is a **drop-and-create of one index plus column drops**, not
  a table rewrite; the migration's comment states what a rollback would lose
  (the dropped columns' data), as the repo's migration posture requires.
- Down-migration story: the pair is additive-plus-drop and therefore not
  reversible in place; the comment says so and the operator path is "restore the
  backup", matching the schema gate's existing wording.
- `go test ./migrations/ ./internal/storage/... ./internal/cache/` green.

## Files likely touched

`migrations/postgres/0012_date_index.sql` (new), `migrations/sqlite/0013_date_index.sql`
(new), `migrations/schema_test.go` (the golden schema lines, the golden migration
list, and the `sqliteMigrationRenames` entry at `:383`), `docs/deployment.md`
(the migration story).

## Resolution

**Merged:** `242ce57` (`merge v1.11-lane-d: tickets 09, 15, 18, 19, 20`);
migration pair and first pin `e5c2c40`, the P1's fix `a8c2564`.

**Pinning test:** `TestEnvelopeDateIndexMatchesTheListOrder`
(`migrations/schema_test.go`) — it compares the **raw** `CREATE INDEX` text of
`migrations/postgres/0012_date_index.sql` and `migrations/sqlite/0013_date_index.sql`,
`NULLS LAST` included. `TestMigrationSetsInLockstep`,
`TestMigrationSetIsTheV1GoldenSet` and `TestSchemaParserReadsKnownSchema` pin the
rest of the pair.

**Review:** lane D verdict **OK with notes**, carrying one **P1**:

> ticket 09's named pin test did not exist, and the only index pin asserts the
> NORMALIZED form because `normalizeColumns` strips `nulls last`. Deleting
> `NULLS LAST` from the Postgres migration would reintroduce the defect while
> every schema, drift and lockstep test stayed green.

**Fixed, not accepted:** `a8c2564` adds `TestEnvelopeDateIndexMatchesTheListOrder`,
which asserts the migration files' own text rather than the parsed schema, and
the test's comment states why it must not be rewritten against
`normalizeColumns`. The P1 is closed.

**Measurement (evidence, not a gate on the file).** `EXPLAIN (ANALYZE, BUFFERS)`
on the dev cluster, 60 000-row INBOX with ~1 % NULL `internaldate`: before, a
parallel seq scan plus top-N heapsort, 1681 buffers, 22.49 ms; after, an index
scan on `envelope_cache_date_idx`, 6 buffers, 0.06 ms. `ListFiltered` changed
access path with no win and no regression; `Search` was unchanged.
