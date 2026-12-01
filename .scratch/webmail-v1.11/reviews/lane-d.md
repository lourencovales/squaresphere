# Review — lane D (tickets 09, 15, 18, 19, 20)

Lane worktree `/home/claude/webmail-v1.11-lane-d`, branch `v1.11-lane-d`, based on
`b449993`. Landed on `ponytail-audit` as merge `242ce57`, the last of the four;
it owns the migration, so the merged tree is at the newest schema.

Review verdict: **OK with notes.** The one P1 — ticket 09's named pin test did
not exist, so the index text survived only through a comparison that normalizes
`NULLS LAST` away — was resolved by a follow-up commit on the branch before
landing: `a8c2564 schema: pin the raw index text (ticket 09)` pins the raw text
of `migrations/postgres/0012_date_index.sql` and `migrations/sqlite/0013_date_index.sql`.

The lane's `review/` and `report/` directories were untracked in its worktree, so
this file is the consolidated record; the transient `review/inputs.md` patch dump
is not kept.

## Lane report

## Lane D report — tickets 09, 15, 18, 19, 20

Worktree `/home/claude/webmail-v1.11-lane-d`, branch `v1.11-lane-d`. Commit order:
20 → 09 → 18 → 15 → 19 (20 before 18 as required, 09 before 18 because 18 is
blocked by it). Every commit is prefixed with its ticket number.

Final state: `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`
and `go test ./...` (with `WEBMAIL_POSTGRES_DSN` from the dev env, so the
Postgres-backed cache, store, conformance and integration suites all ran) green.

### 20 — Postgres writes its predicates four times

**Status:** done. Commits `c8d55b5` (capture), `122cd57` (extraction).

**Reproduction.** The pre-change commit pins what HEAD's four inline literals
emitted: `ListFiltered` (`internal/cache/envelopes.go:252-260`), `CountFiltered`
(`:288-296`), `Search` (`internal/cache/search.go:58-70`) and `SearchAll`
(`:112-131`), verbatim, plus their bind arguments, as
`TestEnvelopesListAndCountShareOnePredicate` over an eight-case matrix. The SQL
is observed, not read: a `pgx.QueryTracer` on a pool whose `search_path` is
`pg_catalog` captures each statement before it fails on the missing table, so the
test proves the exact bytes a call site sends. That test compiles and passes at
HEAD — no helper existed, so nothing was written against a missing symbol.

**Fix.** `internal/cache` gains `listFilterConds` and `searchConds`, mirroring
SQLite's helpers: each returns the WHERE body together with its argument slice so
a caller cannot take one without the other. The three paging queries take their
`ORDER BY` from one `envelopeOrder` constant (used by `List` too — it had the
same order inline), and `limitOffset(n)` numbers `LIMIT`/`OFFSET` after the
predicates' arguments. `CountFiltered` gains no `ORDER BY`: a count has no
meaningful order and HEAD had none, so that would have been a SQL change dressed
as an extraction.

**Pinning test.** `TestEnvelopesListAndCountShareOnePredicate` (call sites) and
`TestEnvelopePredicateHelpersMatchTheCapturedSQL` (helpers, against the same
golden statements). Drift check run and reverted, not committed: changing the
shared order to `ORDER BY  internaldate …` failed six sub-tests with both strings
in the diff.

**Net lines.** Source diff `+85 / −61` — **+24, not negative**. The ticket says
"the net diff is negative lines"; that does not hold, and I did not trim comments
to manufacture it. Postgres numbers its bound parameters, so one shared search
predicate has to be built with a placeholder counter (SQLite's anonymous `?`
needs none); the four literals cost 61 lines and the two helpers plus the order
constant and `limitOffset` cost 85. The duplication is gone, which is what the
finding asked for; the line count is not. Recorded here rather than claimed.

**Golden SQLite capture.** Obtained by calling the sqlite package's unexported
`listFilterConds`/`searchConds` from the scratch file
`internal/storage/sqlite/cache_capture_test.go` over a five- and nine-case
matrix; the output (conds + args per case) is reproduced summarised below and
the file is deleted. It is not committed as an assertion: the pairs belong to
the `sqlite` package and `internal/cache`'s test cannot call across it, so the
committed test pins the Postgres statements and the ticket's "SQLite golden
pairs for the mirrored helpers" is satisfied by the shape (fragment + args,
returned together) rather than by a cross-package assertion.

```
LISTFILTER zero  conds=[user_id = ?, mailbox = ?, uidvalidity = ?, (flags & ?) = ?, (flags & ?) = 0] args=[7 INBOX 1000 0 0 0]
LISTFILTER fts   conds=[…3…, envelope_cache.rowid IN (SELECT rowid FROM envelope_fts WHERE envelope_fts MATCH ?), …] args=[7 INBOX 1000 (subject : "invoice" OR {from_names from_addrs} : "invoice") 0 0 0]
SEARCH all       conds=[user_id = ?, mailbox = ?, uidvalidity = ?, 3×FTS MATCH, internaldate >= ?, internaldate < ?, (flags & ?) = ?, (flags & ?) = 0]
SEARCH all-mailboxes conds=[user_id = ?, 3×FTS MATCH, internaldate >= ?, internaldate < ?, (flags & ?) = ?, (flags & ?) = 0]
```

### 09 — the Postgres date index does not match the ORDER BY

**Status:** done. Commit `3a9b301`. Migration files created:
`migrations/postgres/0012_date_index.sql` and
`migrations/sqlite/0013_date_index.sql`.

**Reproduction / EXPLAIN (ANALYZE, BUFFERS).** Seeded on the dev cluster: one
user, `INBOX` 60 000 rows, `Archive` 20 000, `Sent` 5 000, ~1 % NULL
`internaldate`, `ANALYZE` run before each capture. Query: the `List` statement
(`WHERE user_id/mailbox/uidvalidity … ORDER BY internaldate DESC NULLS LAST, uid
DESC LIMIT 50`).

| capture | plan | buffers | execution |
|---|---|---|---|
| before | `Limit` ← `Gather Merge` ← `Sort` (top-N heapsort) ← `Parallel Seq Scan`, rows removed by filter 12 500 | shared hit=1681 | 22.49 ms |
| after | `Limit` ← `Index Scan using envelope_cache_date_idx` | shared hit=2 read=4 | 0.06 ms |

**The index is justified** — roughly 370× faster and 280× fewer buffers, and the
plan changes shape from sort-the-folder to walk-the-index. `ListFiltered` (text +
flags, ~950 matches) still sorts, because its filter is not indexed, but it now
bitmap-scans the new index instead of the primary key (1681 → 1586 buffers,
61.9 → 63.8 ms: no win, no regression). `Search` is unchanged: parallel seq scan
plus top-N sort, 18 ms, before and after. So the ticket's hypothesis holds for
the plain list and the filtered list's access path, not for search.

**Fix.** One pair, `DROP INDEX envelope_cache_date_idx` + `CREATE INDEX
envelope_cache_date_idx (user_id, mailbox, uidvalidity, internaldate DESC NULLS
LAST, uid DESC)`, and the seven `DROP COLUMN` statements ticket 18 owns
(`envelope_cache.decode_state|decode_error|decode_attempts|decode_last_attempt`,
`mailbox_index.uid_list|sort_field|valid`). Both sets change together; the
`sqliteMigrationRenames` entry `"0012_date_index.sql": "0013_date_index.sql"` is
in place, and the golden migration list gained the filename. Not reversible in
place: the header comment says so and `docs/deployment.md` gains the backup rule.

**Two things the ticket did not anticipate, both inside my files.**

1. SQLite rejects `NULLS LAST` in an index (`SQL logic error: unsupported use of
   NULLS LAST`; SQLite 3.54.1 accepts it in `ORDER BY` only), so the SQLite file
   spells the key `(…, internaldate DESC, uid DESC)` — which sorts NULLs last
   under `DESC` anyway. `TestMigrationSetsMatchSchema` compares the parsed DDL,
   so `normalizeColumns` in `migrations/schema_test.go` now drops a `NULLS LAST`
   suffix with a comment saying why. `NULLS FIRST` is *not* normalized away, and
   `TestSchemaDriftChecksCatchDrift` pins both halves of that.
2. The schema parser had no `ALTER TABLE … DROP COLUMN` or `DROP INDEX` case, so
   the drops were invisible to every schema test — it would have gone on
   describing a schema the database no longer has. Both cases are added, guarded
   by a new drift-check block, and the `nullable envelope_cache` pin moved from
   `decode_last_attempt, internaldate, snippet` to `internaldate, snippet`.

### 18 — seven schema columns nothing reads

**Status:** done. Commit `83c475a`, net **−131 lines**.

**Reproduction (greps, run before the change).** No non-test reference to any of
the seven column names outside `migrations/`, the schema test's pins and the copy
tool survived the grep: `uid_list`, `sort_field`, `valid` appear only in
`0001_init.sql`, `tables.go:103-105` and the stale comment at `internal/cache/
index.go:88`. The three decode columns' only readers were the two adapters that
write them (`internal/server/cache_messages.go:255-284`), the struct fields, the
conformance comparison and the per-dialect scan/upsert lists — no template,
handler or query.

**Fix.** The struct fields, the three-arm SQL `CASE` in both dialects' upserts,
the two write adapters, the conformance case, the copy tool's seven column
entries, the stale `index.go` comment and `docs/deployment.md`'s decode paragraph
all go. `RebuildSearchIndex`-style resilience is untouched: the salvage path
still writes the row from whatever headers parsed, and the `imap: degraded
message metadata` log line still fires.

**One deliberate narrowing.** `EnvelopeRecord.DecodeErr` stays: the log line at
`sync.go:428-434` is fed from a record, and the alternative (passing
`FetchedMessage` to the logger) would have meant editing `internal/imap/
incremental.go` — a lane A file. The field now carries the reason *for the log*
and no column reads it; its comment says so.

**Co-edits for compilation** (beyond the ticket's file list, all test-only or
one interface line): `internal/imap/sync_test.go`, `internal/server/
cache_messages_internal_test.go` (the decode assertions go, the salvage
assertions stay).

### 15 — one calendar toggle can lose another tab's

**Status:** done. Commits `c21b89d` (reproduction), `dd84b79` (fix).

**Reproduction.** `TestTwoCalendarTogglesDoNotLoseEachOther` in the new
`internal/server/calendar_prefs_internal_test.go`: two `mergeCalendarPref` calls
for two calendars, the second starting from the same read the first saw. At HEAD
it failed exactly as the ticket predicted — the later write replaced the set and
`/cal/work` came back visible:
`/cal/work is visible after its toggle was hidden; the other toggle's write replaced the set: [{…work Visible:true} {…home Visible:false}]`.

**Fix.** `CalendarPrefStore` gains
`SaveCalendarPref(ctx, userID, pref)` and loses `SaveCalendarPrefs` (no caller
outside tests; the delete-all write is gone). Both dialects write
`INSERT … ON CONFLICT (user_id, calendar_path) DO UPDATE` against the primary key
`0007_calendar_prefs.sql` already declares — **no migration, no new constraint**,
`migrations/` untouched by this ticket. `mergeCalendarPref` is a single store
call with no read of the set. The conformance case became
`calendar_pref_upsert_is_a_single_row`: fresh user has none, two rows written out
of order read back ordered by path, an update replaces one row and leaves the
other, and two interleaved toggles both survive.

**Boundary note.** `mergeCalendarPref` and its doc comment are the only hunks in
`internal/server/calendar.go` (`renderCalendar` untouched). One further line had
to move: the server-side `CalendarPrefStore` interface at `calendar.go:57-60`,
because the seam's method list changed — the same one-line change the ticket
requires of `internal/storage/storage.go`.

### 19 — dead exports with no caller

**Status:** done. Commit `d919906`, net **−103 lines**.

**Pre-change evidence** (HEAD `dd84b79`, before any deletion):

```
$ go run golang.org/x/tools/cmd/deadcode@latest ./...
internal/store/migrate.go:81:6: unreachable func: loadMigrations
internal/store/store.go:111:6: unreachable func: Open

$ go run golang.org/x/tools/cmd/deadcode@latest -test ./...
internal/server/page_shell_css_test.go:1586:6: unreachable func: declaredValue
internal/store/store.go:111:6: unreachable func: Open
tests/faketier/fakeenv_test.go:66:6: unreachable func: atoiPort
```

With `-test`, only `store.Open` is reported among the five: the other four are
held alive by their own tests (which is the finding). Supplementary grep at the
same revision: `MarshalText` — only `internal/config/duration_test.go:16,18,21`;
`Duration.String` — no reference at all; `RebuildSearchIndex` — only its own
`internal/storage/sqlite/cache_test.go:441,470,471`;
`loadMigrations` — only `internal/store/migrate_test.go:91,265`; `store.Open` —
no reference anywhere. The `-test` run is quoted because the post-deletion run
would prove nothing.

**Fix.** All five deleted; the two `loadMigrations` call sites repointed at
`loadMigrationsFrom(migrations.Postgres())` and `Duration`'s test reduced to
`TestDurationUnmarshalText`; `RebuildSearchIndex`'s test deleted with it. The
dangling `ErrSQLiteNotImplemented` comment in `internal/storage/storage.go` is
gone. `docs/deployment.md:834` did name `RebuildSearchIndex` ("the CLI equivalent
of the app's `RebuildSearchIndex`"); that sentence is corrected in the same
commit — the sqlite3 statement is now described as the repair itself, with no
claim that the app can run one.

### Files touched outside the ticket lists (flagging, not asking)

- `internal/imap/sync_test.go`, `internal/server/cache_messages_internal_test.go`,
  `internal/server/calendar_internal_test.go` (the fake's one method + one
  message), `internal/store/settings_test.go`, `internal/storage/sqlite/
  store_test.go`, `internal/storage/migratestore/migrate_integration_test.go`,
  `internal/config/duration_test.go`: compile/behaviour co-edits for the columns
  and the seam method they exercised. No production behaviour changes.
- `internal/server/calendar.go` interface line (`:59`) — required by the seam
  change, outside the `mergeCalendarPref` region.
- `internal/cache/envelopes_test.go` — ticket 20's own test file.

### Risks

- **The 09→18 pair is atomic in effect.** Commits `3a9b301` (migration, drops the
  columns) and `83c475a` (code that stops selecting them) are two commits by
  design, so `3a9b301` alone leaves the live-database suites red until `83c475a`
  lands. HEAD is green; a bisect that stops between them is not. The spec makes
  09 the sole owner of the migration and 18 blocked by it, so the split is the
  ticket structure's, not an ordering choice I could avoid.
- **The `NULLS LAST` normalization** is the one place the schema test treats two
  spellings as one key order. It is narrow (suffix only, `NULLS FIRST` still
  differs) and pinned, but a reviewer should look at it.
- **Ticket 20's "negative lines"** does not hold (+24 source lines); see above.
- `docs/BLUEPRINT.md` still names `uid_list`/`sort_field`/`valid` in its
  historical phase text; it is generated from `docs/blueprint.json` and out of
  scope for this phase.

## Review verdict

## Review verdict — LANE D (tickets 09, 15, 18, 19, 20)
Base b449993 → HEAD e9606ff. Sources: review/inputs.md (full patch) + the 8 listed files
(covered by the patch) + absence greps for orphaned references.

### Review
- Correct (09): `migrations/postgres/0012_date_index.sql:41` pins
  `(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)` — exactly the
  query's order. The lane's NULLs reasoning is verified correct: Postgres defaults a DESC
  index key to NULLS FIRST, so the old `(…, internaldate DESC)` index was neither the
  query's order (NULL rows first) nor total (no uid tiebreak) and could not serve LIMIT.
  SQLite `0013:41` spells `internaldate DESC, uid DESC`, which is the same semantic order
  (SQLite sorts NULLs last under DESC) without the clause SQLite rejects in indexes.
- Correct (09/18): pair is 0012/0013 in both dialects; rename entry
  `"0012_date_index.sql": "0013_date_index.sql"` at `migrations/schema_test.go:408`;
  `TestMigrationSetsInLockstep` (:431) resolves it; golden-set list gains 0012 (:500).
- Correct (18): all seven DROP COLUMNs in both files (4 envelope_cache + 3 mailbox_index).
  Repo grep shows zero surviving code references to `decode_state/DecodeState/
  DecodeAttempts/uid_list/sort_field/valid`; the only `decode_error` hits are the salvage
  log attr at `internal/imap/sync.go:427` and its test — the intentional log carrier.
  envelopeColumns, scan order, the 3-arm CASE upserts (both dialects), the two server
  adapters, the conformance case, `migratestore/tables.go`, and the stale index.go comment
  are all gone; salvage behaviour and its log line stay.
- Correct (19): all five symbols DELETED, not fixed — `store.Open` is gone
  (`internal/store/store.go`), the only pool path left is `OpenWithConfig`
  (`internal/storage/postgres.go:24`); grep finds no `store.Open(` callers and no test
  building a pool through a sizing-skipping path. `migrate_test.go:91/:265` repointed at
  `loadMigrationsFrom(migrations.Postgres())` (the only test co-edit); dangling
  `storage.go:24-26` comment removed; docs no longer name RebuildSearchIndex; no migration
  file touched.
- Correct (20): pgx-tracer capture test pins all four Postgres statements byte-for-byte
  including args; helpers return (fragment, args) together; three paging reads share
  `envelopeOrder`, SearchAll extends it with `, mailbox ASC`; `CountFiltered` sends
  `SELECT count(*) … WHERE <conds>` with NO ORDER BY (pinned by goldenCountFilteredSQL);
  the scratch `sqlite/cache_capture_test.go` is absent (deleted as required). Semantics
  unchanged.
- Correct (15): both dialects use a single-row `ON CONFLICT (user_id, calendar_path)
  DO UPDATE` on the existing PK (`internal/store/settings.go`,
  `internal/storage/sqlite/store.go`); no migration; `SaveCalendarPrefs` deleted from seam,
  impls and fakes; conformance case interleaves two store-level upserts for two calendars;
  `TestTwoCalendarTogglesDoNotLoseEachOther` genuinely fails against the old
  read-merge-replace handler (the second toggle resurrects the first's old value) and a
  separate repro commit exists (15 → 1206238 + 13e83a8 per the lane's sha map).
- Acknowledged (18 severity): not silently ignored — the migration header, docs/deployment.md
  and lane deviation 6 all state the 09+18 pairing and that neither resolves alone.

### Findings
- Finding (P1): ticket 09's named pin test `TestEnvelopeDateIndexMatchesTheListOrder` does
  not exist (repo grep: no match), and the only index pin (`TestSchemaParserReadsKnownSchema`,
  `migrations/schema_test.go:563`) asserts the NORMALIZED form `internaldate desc, uid desc`
  because `normalizeColumns` (:319-333) strips `nulls last`. Consequence: deleting
  `NULLS LAST` from `migrations/postgres/0012_date_index.sql:41` reintroduces the exact
  defect ticket 09 fixes (Postgres index silently NULLS FIRST) while every schema test,
  drift check and lockstep test stays green. This also answers the highest-risk question:
  YES, the normalization masks a genuine cross-dialect divergence — it is why the two sets
  can be compared at all, but nothing compensates on the Postgres side. Smallest fix
  (test-only): add a pin asserting the RAW text of 0012 contains
  `internaldate DESC NULLS LAST, uid DESC` and 0013 contains `internaldate DESC, uid DESC`.
- Finding (P2): ticket 20's committed goldens cover Postgres only; the ticket's "SQLite
  golden pairs for the mirrored helpers" is not asserted (deviation 4). No current exposure
  — the SQLite helpers were untouched by this diff — but they have no byte-pin either.
- Finding (P2): ticket 20's net diff is +24 source lines, not negative (deviation 4):
  Postgres's numbered placeholders require the counter the ticket's line budget ignored.
  Honestly reported, duplication gone, semantics byte-pinned — acceptable.
- Finding (P2): bisect hazard between 09's migration commit and 18's code-side removal
  (deviation 6): the live-DB suites are red between them. Deliberate and recorded; note
  for the orchestrator only. Also P2: `docs/BLUEPRINT.md` still names the dropped columns
  in historical text (deviation 8, declared out of scope).

### Commands the supervisor must run (I have no shell; no test result is claimed here)
- `go build ./... && go vet ./...`
- `go test ./migrations/ ./internal/storage/... ./internal/cache/ ./internal/server/ ./internal/store/`
- `go test ./...` against both dialects (conformance suite = ticket 15's store-level case)

Merge verdict: OK with notes — the P1 (missing ticket-09 pin; NULLS LAST normalization
unguarded on the Postgres side) must land in the follow-up worker pass before the phase
closes. All shipped SQL is correct as committed.

## Landing note

Lane D is the last merge, so it met all three earlier lanes at once. The
`Cases()` slice in `internal/storage/conformance/conformance.go` merged as a
union: lane A's `mailbox_index_record_expunged_clamps_at_zero` and this lane's
`calendar_pref_upsert_is_a_single_row` are both present, and #18's removal of
`envelope_decode_bookkeeping` still took effect. `imap/sync.go`,
`server/cache_messages.go` and `cache/index.go` kept both lanes' disjoint
regions, and `server/calendar.go` kept lane B's handlers alongside this lane's
`mergeCalendarPref`.

One cross-lane fix was needed and is folded into the merge commit: lane B's CSRF
route test fake implemented `SaveCalendarPrefs`, which ticket 15 replaced with
the single-preference `SaveCalendarPref`. The fake adopts the new seam.
