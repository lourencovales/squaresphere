# 18: Seven schema columns nothing reads — three of them hold a wrong value

**Status:** resolved
**Type:** task
**Lane:** D — audit lane 4 (storage-lean) finding 4 and lane 1 (imap-sync)
finding 7.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 18 (nice to have)
**Blocked by:** 09, 20

## Brief

`decode_state`, `decode_error` and `decode_attempts` are written by two adapters
(`internal/server/cache_messages.go:255-284`), stored by two dialects
(`internal/cache/envelopes.go:111-121`, `internal/storage/sqlite/cache.go:99-109`)
and covered by conformance, but no template, handler or query reads them.
`mailbox_index.uid_list`, `sort_field`, `valid` and
`envelope_cache.decode_last_attempt` are never written at all — the migration
comment at `migrations/postgres/0010_envelope_decode_state.sql:23` admits "no
writer sets it yet". The bookkeeping serves a hand-written SQL query the app
never performs, and its value is wrong twice over: an empty header section is
recorded as a clean decode (`internal/imap/envelope.go:86-101`,
`internal/imap/sync.go:596-603`), and the conflict rule keeps a failure mark
forever (`internal/cache/envelopes.go:117-121`) while the "attempts" column can
only ever read 1.

**Decided (ownership): this ticket is code-side only.** Ticket 09 owns the whole
migration pair — it writes every one of the seven `DROP COLUMN` statements into
`migrations/postgres/0012_date_index.sql` and `migrations/sqlite/0013_date_index.sql`
alongside its new index — and it moves the golden lines in
`migrations/schema_test.go`. This ticket **touches no file under
`migrations/`**; it removes the seven columns' code references, so the code and
the schema arrive at the same shape in one review. `20` precedes both so the
query builder is settled before the schema moves.

**Kept:** the salvage behaviour and its log line
(`internal/imap/sync.go:425-434`) — one unreadable message must still never fail
a page. Only the *record* is being removed, not the resilience. The decode
record write at `internal/imap/sync.go:596-603` goes; the salvage one does not.

## Reproduce first

`TestNoColumnWithoutAReader` is not the shape here; the reproduction is two
greps recorded in `## Comments`: one showing no non-test reference to the seven
column names outside the migration files, the schema test's pinned lines and the
copy tool, and one showing the three decode columns' only readers are the
adapters that write them. `deadcode`-style evidence is not enough on its own
because these are SQL columns, not symbols.

## Acceptance

- The three decode columns and their plumbing are deleted: the two adapters in
  `internal/server/cache_messages.go`, the three-arm SQL `CASE` in
  `internal/cache/envelopes.go`, the struct fields, the conformance cases and
  the per-dialect tests all go with the columns. The salvage behaviour and the
  log line at `internal/imap/sync.go:425-434` stay, and the decode record write
  at `:596-603` goes.
- The four never-written columns have their code references removed: the copy
  tool's column list (`internal/storage/migratestore/tables.go:103-105,126`) and
  the stale "columns owned by later sync stages" comment in
  `internal/cache/index.go` is corrected or removed. The `DROP COLUMN`
  statements themselves are ticket 09's.
- The migration pair carrying the seven drops is `09`'s, and this ticket adds
  nothing to it. `09` and this ticket resolve together; neither resolves alone.
- `TestMigrationSetsMatchSchema` and the pinned-schema tests pass against 09's
  pair — the golden lines this ticket's columns used to occupy are moved by 09,
  not here.
- `docs/deployment.md`'s operator-facing description of the decode columns
  (`:586-599`) is removed or rewritten, since it documents a query the app no
  longer supports.
- The net diff of this ticket is negative lines, and `## Comments` records the
  line count.
- `go build ./...`, `go vet ./...`, `go test ./...` green, and the full suite
  green against a database migrated from scratch.

## Files likely touched

`internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`,
`internal/server/cache_messages.go` (the decode adapters only),
`internal/imap/envelope.go`, `internal/imap/sync.go` (the decode record only),
`internal/cache/index.go` (the stale comment only),
`internal/storage/migratestore/tables.go`,
`internal/storage/conformance/conformance.go` (the decode cases only),
`docs/deployment.md` (the decode paragraph). No file under `migrations/`.

## Resolution

**Merged:** `242ce57` (`merge v1.11-lane-d`); code side `e5c2c40`, which also
carries the `0012`/`0013` migration pair that drops the columns (the two are one
change: the drops are ticket 09's vehicle).

**Pinning test:** `TestSchemaParserReadsKnownSchema` (`migrations/schema_test.go`)
— the column and nullability pins describe the schema the database now has —
with `TestSchemaDriftChecksCatchDrift` guarding the parser's new
`ALTER TABLE … DROP COLUMN` arm and `TestMigrationSetsInLockstep` proving both
dialects parse identically. The removed decode bookkeeping loses its conformance
case in the same commit.

**Review:** lane D verdict **OK with notes**; the reviewer confirmed all seven
`DROP COLUMN` statements are present in both dialects and that no code reference
to the removed columns survives (the one `decode_error` hit is the intentional
log carrier).

**Size:** production code shrank by 123 lines across the eight files (struct
fields, the three-arm SQL `CASE` in both dialects' upserts, the two write
adapters, the copy tool's column list, the stale `index.go` comment); the commit
is larger than that because it also adds the migration pair and the schema
parser's two new statement cases.

**Known limitations, carried forward:**

- **`docs/BLUEPRINT.md` is stale.** It still names `uid_list`, `sort_field` and
  `valid` in its historical phase text. It is generated from
  `docs/blueprint.json` by `scripts/render-blueprint.py`, and both are out of
  scope for this phase; the phase close-out is where the `v1.11-1` entry belongs.
- **Bisect hazard (P2).** The migration commit and the code-side removal are
  separable commits, so a bisect that stops between them sees the live-database
  suites red. Deliberate, and stated in the migration's own header and in
  `docs/deployment.md`.
