# v1.11: Ponytail audit — the eight must-fixes, then the lean sweep

**Status:** resolved

**Goal:** pay the twenty findings a whole-repo quality audit raised against
HEAD `5598173`, in the order the audit ranked them: first the eight must-fix
correctness and availability defects where the cache, the sync ladder and the
request deadline meet, then the twelve should-fix and nice-to-have findings,
which are mostly duplication, dead weight and one migration-posture change.
This phase adds no feature and re-opens no settled design decision except the
ones named under **Decided rules** below.

**Evidence:** the audit's own report and its four lane files are deliberately
**not** carried on `main` — they exist only in local history — so every finding
is restated in its ticket. In decreasing authority they were:

1. `REPORT.md` — the audit's own 20 findings, numbered 1–20, each with what it
   is, the problem, a fix and the cost of skipping. **This numbering is the
   phase's ticket numbering** — ticket `NN` is report finding `NN`, and nothing
   is renumbered, merged or dropped on the way into a ticket. The report also
   ranks severity (must fix 1–8, should fix 9–17, nice to have 18–20).
2. `lane{1-imap-sync,2-server-auth,3-mail-security,4-storage-lean}.md` — the
   four lane reports the audit was assembled from, with the file:line detail,
   the probe results and each lane's "Not checked" list. Where the report's
   summary and a lane file disagree, the lane file is the primary evidence and
   the disagreement is recorded in the ticket.

**The evidence is weaker than its prose.** The audit ran no tests, no
benchmarks, no database and no Postgres conformance leg, and had no live SMTP
relay or Pigeonhole server (report, "Not checked"; lane 2, "Load/perf
measurement: no benchmarks were run"; lane 4, "No database was started and no
test was executed"). Every timing, query-plan, wire-protocol and
"permanently blank" claim in the report is therefore a **hypothesis read from
code**, and the tickets that rest on one open with a reproduction step whose
result decides the fix. Seven tickets carry that obligation explicitly:
**02, 03, 04, 09, 10, 11, 12**. Where a ticket's acceptance says "reproduce
before fixing", the reproduction — a failing test, a benchmark or a trace — is
the first commit, and a fix written against the report's stated mechanism
without it is out of order.

## The four lanes

The audit was partitioned by surface. Lane letters are used on every ticket and
in the table below; the letter is a review-partitioning device, not a
dependency.

| Lane | Lane report | Surface |
|------|-------------|---------|
| **A** | `lane1-imap-sync.md` | IMAP sync, cache, realtime long poll — the ladder, the cold sync, the watcher, the pool |
| **B** | `lane2-server-auth.md` | Server, session, auth, config, entry points, plugin seam |
| **C** | `lane3-mail-security.md` | MIME parse, sanitize, compose, SMTP, ManageSieve, addressbook, calendar |
| **D** | `lane4-storage-lean.md` | Storage correctness, migrations, schema, whole-repo lean sweep |

Findings reported by two lanes are one ticket, and the ticket names both:
**04** (A + D), **15** (B + D), **18** (D + A), **20** (D + A).

**A finding's origin lanes are not the lane that owns the ticket's files.** A
cross-lane finding is implemented by exactly one lane, named in the file
ownership table below: **04** is owned by **A** (every file it touches is the
IMAP ladder; lane D's contribution is the review it shares), **20** and **18**
are owned by **D** (18 is code-side only; ticket 09 writes the migration), and
**15** is owned by **D** because the fix is a store-side single-row upsert.

## Decided rules

These are decisions, not open questions. A ticket that contradicts one of them
is wrong, and re-litigating one is out of order.

- **Findings 1 and 13 are one change, delivered as two tickets.** `13` lands
  the single shared classifier `mailparse.Classify` as the first commit; `01`
  applies the "a text/plain part with a filename is both an attachment and a
  candidate body" rule through it at both call sites (`internal/mailparse/walk.go:146`,
  `internal/imap/open.go:253`). `01` is blocked by `13`.
- **`03` makes the rebuild asynchronous.** A rebuild or wipe taken by the ladder
  goes through the same `flight.do` path the cold case uses: the page is served
  immediately from the stale or partial cache, the rebuild runs in the
  background singleflight, and the next poll shows the result. A rebuild never
  runs inside the request budget.
- **`05` takes a `keepID`, and nothing else.** `CapSessionsPerUser` gains the id
  of the session that was just created, that session is never evicted, and
  other sessions drop oldest-first. The existing tie-break behaviour stays
  covered by a test rather than being replaced. The **sub-second `last_seen`
  proposal in the report is rejected**: it was the report's alternative, it
  changes the copy tool's `kindUnixTime` conversion and the `schema_test.go`
  pin, and it would drag a lane B ticket across lane D's schema boundary. No
  column changes type, no migration is added, and `05` publishes nothing that
  needs a database.
- **`06` models multiple addresses properly, end to end.** A contact carries a
  list of addresses; the UI can add, edit and remove each one; the
  addressbook templates, the contact form, the model and the tests are all in
  scope. The report's alternative — "preserve the extra ADRs verbatim and edit
  only the first" — is **rejected**: it keeps a data shape the UI cannot show.
- **`09` owns the whole migration; `18` is code-side only.** One additive-plus-
  drop pair ships: `migrations/postgres/0012_date_index.sql` and
  `migrations/sqlite/0013_date_index.sql` (the sets are offset by one from
  `0008` on, so the same version has two filenames). It carries both `09`'s
  pinned index and **every one of `18`'s seven `DROP COLUMN` statements**, and
  `migrations/schema_test.go`'s golden lines move with it. `18` touches no file
  under `migrations/` at all: it removes the seven columns' code references and
  nothing else. Non-destructive additions stay in migrations of their own.
  **The pair ships whether or not the index is justified:** a reproduction that
  does not show the index mattering drops the index from the migration, and the
  file still ships with `18`'s drops — see the `wontfix` rule under
  **Verification**.
- **`15` is a single-row upsert, and the constraint already exists.**
  `migrations/{postgres,sqlite}/0007_calendar_prefs.sql` declares
  `PRIMARY KEY (user_id, calendar_path)`, so
  `INSERT … ON CONFLICT (user_id, calendar_path) DO UPDATE` needs no schema
  change and `15` adds no migration and no constraint. Its `calendar.go` edit is
  confined to `mergeCalendarPref`; the handlers belong to `17`.
- **`19` deletes `store.Open` along with the four dead exports.** The report's
  premise — that `Open` builds a pool with the sizing skipped — is **false**:
  `internal/store/store.go:109-113` is `return OpenWithConfig(ctx, Config{DSN:
  dsn})`, and `OpenWithConfig` derives the limits through `poolLimitsFrom` and
  closes and reopens the pool once to apply them. There is no second,
  unsized build path to fix, and `store.Open` has no caller
  (`internal/storage/postgres.go:24` already calls `OpenWithConfig`). So
  `Duration.MarshalText`, `Duration.String`, `loadMigrations`,
  `RebuildSearchIndex` **and `store.Open`** are all deleted; nothing is
  repointed except the two `loadMigrations` call sites, which move to
  `loadMigrationsFrom(migrations.Postgres())`.
- **`16` is a route-table test plus a count assertion, and nothing else.** One
  table-driven test in `internal/server` drives the real router with a valid
  session and a wrong CSRF token over the seven routes that have no refusal
  test, and a companion row per route asserts the valid-token path still
  succeeds. Completeness is asserted **mechanically**: the number of `POST `
  patterns the router registers in `internal/server/routes.go` equals the number
  of table rows, so a mutating route added without a row fails the test. Both
  fallbacks the report offers — a source gate scanning handler bodies, and a
  hand-maintained "covered elsewhere" list — are **rejected**: a maintained list
  is what rots silently. The implementer first re-derives the claim that all
  seven routes lack a refusal test and corrects the ticket's route list if any
  already has one.
- **`02`'s mechanism is not the report's.** The ladder fails through
  `appendOnly` and HIGHESTMODSEQ (`internal/imap/incremental.go:52-59`), not
  through count arithmetic alone, and `incremental.go:1-4` defers server-side
  expunge handling to "ticket 17" — so **external-expunge handling stays out of
  scope** for this ticket and the ticket says so. Reproduce before fixing.
  `chooseBranch` has five rungs, not two: `sel.UIDValidity != prev.UIDValidity`
  wipes, **`prev.Syncing` rebuilds**, an unchanged non-zero HIGHESTMODSEQ is
  valid, `appendOnly` patches, and everything else rebuilds. The `prev.Syncing`
  rung is the one an implementer reasoning from the report's two-rung model
  misses — `03` and `04` leave that mark set on purpose, so the folders they
  touch land on rebuild until a sync clears it.
- **`04`'s "permanently blank folder" is an unreproduced crash window.**
  Acceptance is the call order asserted in a fake index plus the syncing mark
  left set when the UID listing fails. The report's flash-empty claim is a
  hypothesis and must not be written down as fact or "fixed".
- **`10` and `12` open with a measurement, not a fix.** The report quotes
  timings and query counts while its own closing note says no benchmark was
  run. A benchmark (12) or a query trace (10) is the first step and goes into
  the ticket; the report's numbers are not evidence for anything. Each carries
  a threshold rather than a hope: `10` memoises the settings read only if the
  trace shows **two or more settings reads per authenticated request**, and
  otherwise records the count and closes; `12` requires `BenchmarkMessageOpen`'s
  ns/op at the part cap to **improve by at least 20%** (median of `-count=5`),
  and a run that misses the threshold is recorded and the ticket closed as
  no-change rather than declared a win.
- **`14` is narrower than the report says.** `internal/server/filters.go:163`
  already applies `strings.TrimSpace` to the submitted name, so a leading or
  trailing line break is already stripped. Only an **embedded** CR/LF (or NUL)
  breaks framing. The ticket states the embedded case.

## Ordering constraints

- **`20` before `18`.** The Postgres predicate extraction lands first, so the
  schema change is not reviewed on top of a query builder being rewritten in
  the same files.
- **`13` before `01`.** One classifier first, then the rule applied through it.
- **`02` before `03`.** What a delete does to the ladder is settled before the
  rebuild becomes asynchronous; otherwise `03`'s background path is tuned
  around a symptom.
- **The schema work is lane D's alone.** No ticket from lanes A, B or C may
  touch `migrations/`, `migrations/schema_test.go` or
  `internal/storage/migratestore/tables.go`, and no ticket other than `09`
  writes a file under `migrations/`. `20` precedes `09`, `18` is blocked by
  `09`, and the two are one change: `09` ships the pair (index plus `18`'s
  seven drops) and `18` removes the code-side references.

## Out of scope

- **External expunge handling.** `internal/imap/incremental.go:1-4` defers
  server-side expunge tracking to "ticket 17"; that ticket is not this phase.
  `02` fixes what the app does to its own index after a delete or move the app
  performed, and stops there.
- **The fifteen findings the report itself dropped**, which stay dropped:
  `limits.page_size` (documented, validated, never used), `server.base_url`,
  `sessions.ip`/`sessions.user_agent`, the cold-sync lookahead fetch, the third
  sanitize policy copy, the dark-mode false positive, the duplicated helpers
  (schema-too-new logging, the maintenance sweep, the config env parsers, the
  three "user's timezone" helpers), the service-worker precache drift, the
  missing lint config, the god-file split judgement, and the `make dev` doc
  line. Several are one-commit deletions; none is ticketed here.
- **The dark detector's matching semantics.** `12` may make
  `sanitize.SelfDarkStyling` cheap, but what it matches must not change: the
  false-positive finding is dropped, so a cheap detector that also stops
  matching `color-scheme: dark` in prose is a scope change and fails review.
- **`docs/blueprint.json` and `docs/BLUEPRINT.md`.** The plan of record is not
  edited by this phase's tickets; the `v1.11-1` phase entry is a close-out
  action for whoever closes the phase, and `docs/BLUEPRINT.md` is only ever
  regenerated by `scripts/render-blueprint.py`.
- **New features, new routes, new config keys, new dependencies.** The phase's
  whole lean claim is a negative line count.

## Tickets

| # | Ticket | Lane | Intent (one line) | Blocked by |
|---|--------|------|-------------------|------------|
| 01 | [Text attachment with a filename](issues/01-text-attachment-with-filename.md) | C | A named `text/plain` part is both an attachment and a body candidate, applied at both call sites | 13 |
| 02 | [Local delete re-fetches the folder](issues/02-local-expunge-forces-full-refetch.md) | A | A delete or move the app performed must not send the next sync down the rebuild rung | — |
| 03 | [Rebuild runs inside the request budget](issues/03-async-rebuild-outside-request-budget.md) | A | Rebuild and wipe take the detached cold-sync path; the request serves the partial page | 02 |
| 04 | [Wipe precedes the syncing mark](issues/04-wipe-before-syncing-mark.md) | A | Mark the folder syncing before the wipe and leave the mark set when UID listing fails | — |
| 05 | [The session cap can evict the fresh session](issues/05-session-cap-keeps-new-session.md) | B | `CapSessionsPerUser` takes a `keepID`; the session just created is never the victim | — |
| 06 | [Editing a contact drops every address but the first](issues/06-multi-address-contact-edit.md) | C | Model a list of addresses end to end — model, form, template, CardDAV write | — |
| 07 | [Stopping an IDLE watcher can block forever](issues/07-watcher-stop-unbounded.md) | A | Bound the stop wait and call `Stop` outside the manager's mutex | — |
| 08 | [Raw internal error text reaches a page](issues/08-internal-error-text-on-page.md) | B | Wrap the known cause, generic sentence from the default branch, widen the gate | — |
| 09 | [Postgres date index does not match the ORDER BY](issues/09-postgres-date-index-order.md) | D | One migration pair: the ordered index plus ticket 18's seven column drops | 20 |
| 10 | [Four round trips per authenticated request](issues/10-auth-round-trips.md) | B | Touch the session only when it matters, delete the dead expiry branch, memoise settings if the trace says so | — |
| 11 | [Mail tabs evict each other's IDLE watcher](issues/11-idle-watcher-eviction-churn.md) | A | Delete the eviction path; at the cap leave the requested folder unwatched | — |
| 12 | [Per-open work the render cache does not cover](issues/12-message-open-uncached-work.md) | C | Cache the dark answer and the frame document; measure at the part cap first | — |
| 13 | [Two part classifiers already disagree](issues/13-shared-part-classifier.md) | C | One exported `mailparse.Classify`, one test table, three call sites | — |
| 14 | [Sieve script name is quoted without a CR/LF check](issues/14-sieve-name-crlf.md) | C | Reject an embedded CR/LF/NUL before the command line is built | — |
| 15 | [One calendar toggle can lose another tab's](issues/15-calendar-pref-upsert.md) | D | Replace the read-modify-write of the whole preference set with a single-row upsert | — |
| 16 | [Nothing fails if a CSRF guard is deleted](issues/16-csrf-route-table-test.md) | B | One route-table test over the seven unguarded-by-test routes | — |
| 17 | [A calendar write renders the agenda twice](issues/17-calendar-page-built-twice.md) | B | Build the echo page lazily; only the render paths build a page | — |
| 18 | [Seven schema columns nothing reads](issues/18-dead-schema-columns.md) | D | Remove the code that reads and writes them; the drops ride ticket 09 | 09, 20 |
| 19 | [Dead exports with no caller](issues/19-dead-exports.md) | D | Delete four dead exports and `store.Open`; capture the pre-change `deadcode` output | — |
| 20 | [Postgres writes its predicates four times](issues/20-postgres-query-builder.md) | D | Extract `listFilterConds` and `searchConds`, mirroring SQLite | — |

**20 tickets, one per finding**, numbered to match the report so a reader can
check the mapping in one direction only.

## File ownership

Four worktrees run these tickets in parallel, so the file lists are a
constraint, not a hint. Each file has **one owning lane**; a ticket may only
touch a file its row names. Where a file genuinely must be written by two
lanes, the row names the **disjoint region** each lane writes — an interface
method, one comment, one function — and no two lanes write the same region.

The two seam files are the exception that cannot be narrowed to a region: every
seam change adds one line to `internal/storage/storage.go`'s interface list and
one case to `internal/storage/conformance/conformance.go`. They are **serial**:
their edits land in lane order A → B → D, so `02`'s index case, then `05`'s
session-cap case, then `15`'s calendar-pref case and `18`'s decode-case
removals, and no two tickets edit them concurrently. That serialisation is
recorded here rather than left to a merge conflict.

| Ticket | Lane | Files it may touch (region, where shared) |
|--------|------|------------------------------------------|
| 01 | C | `internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`, `internal/imap/open.go`, `internal/imap/part_test.go` |
| 02 | A | `internal/imap/incremental.go`, `internal/imap/sync.go`, `internal/imap/delete.go`, `internal/imap/move.go`, `internal/imap/incremental_test.go`, `internal/cache/index.go`, `internal/storage/sqlite/index.go` (new), `internal/storage/conformance/conformance.go` (index case only — serial seam) |
| 03 | A | `internal/server/cache_messages.go`, `internal/server/messages.go`, `internal/imap/sync.go`, `internal/server/cache_messages_internal_test.go` |
| 04 | A | `internal/imap/sync.go`, `internal/imap/sync_test.go` |
| 05 | B | `internal/session/session.go`, `internal/session/session_test.go`, `internal/storage/sqlite/session.go`, `internal/storage/sqlite/session_test.go`, `internal/server/auth.go`, `internal/server/login.go`, `internal/server/login_internal_test.go`, `internal/storage/storage.go` (`SessionStore.CapSessionsPerUser` only — serial seam), `internal/storage/conformance/conformance.go` (session-cap case only — serial seam) |
| 06 | C | `internal/addressbook/addressbook.go`, `internal/addressbook/addressbook_test.go`, `internal/server/contacts.go`, `internal/server/contacts_internal_test.go`, `templates/partials/contacts.html`, `static/app.css` only if a row group needs one rule |
| 07 | A | `internal/imap/watcher.go`, `internal/imap/watcher_test.go`, `internal/server/realtime_lifecycle.go`, `internal/server/realtime_lifecycle_internal_test.go` |
| 08 | B | `internal/server/invitation.go`, `internal/server/calendar_invite.go`, `internal/server/invitation_internal_test.go`, `internal/server/error_text_internal_test.go` |
| 09 | D | `migrations/postgres/0012_date_index.sql` (new), `migrations/sqlite/0013_date_index.sql` (new), `migrations/schema_test.go` (the golden schema lines, the golden migration list, and the `sqliteMigrationRenames` entry at `:383`), `docs/deployment.md` (the migration story) |
| 10 | B | `internal/server/auth.go`, `internal/server/auth_internal_test.go`, `internal/server/login.go` only if the touch helper is shared |
| 11 | A | `internal/server/realtime_lifecycle.go`, `internal/server/realtime_lifecycle_internal_test.go`, `internal/server/realtime.go` only if the unwatched path needs a log line |
| 12 | C | `internal/server/message.go`, `internal/server/bench_internal_test.go`, `internal/sanitize/cache.go`, `internal/sanitize/render.go`, `internal/sanitize/selfdark.go`, `docs/benchmarks.md` |
| 13 | C | `internal/mailparse/walk.go`, `internal/mailparse/mime_test.go`, `internal/imap/open.go`, `internal/imap/part_test.go` |
| 14 | C | `internal/managesieve/client.go`, `internal/managesieve/client_test.go`, `internal/server/filters.go`, `internal/server/filters_internal_test.go` |
| 15 | D | `internal/store/settings.go`, `internal/storage/sqlite/store.go`, `internal/server/calendar_prefs_internal_test.go` (new), `internal/server/calendar.go` (`mergeCalendarPref` only), `internal/storage/storage.go` (`CalendarPrefStore` only — serial seam), `internal/storage/conformance/conformance.go` (calendar-pref case only — serial seam) |
| 16 | B | `internal/server/csrf_routes_internal_test.go` (new), `internal/server/routes.go` (the `routeRegistrar` seam that makes the router's registered patterns countable at runtime, and reachability if a route needs it), and whichever handler turns out to be missing its guard |
| 17 | B | `internal/server/calendar.go` (the two handlers and the `buildPage` calls they make; **not** `renderCalendar`), `internal/server/calendar_internal_test.go` |
| 18 | D | `internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`, `internal/server/cache_messages.go` (the decode adapters only), `internal/imap/envelope.go`, `internal/imap/sync.go` (the decode record only), `internal/cache/index.go` (the stale comment only), `internal/storage/migratestore/tables.go`, `internal/storage/conformance/conformance.go` (decode cases only — serial seam), `docs/deployment.md` (the decode paragraph). **No file under `migrations/`.** |
| 19 | D | `internal/config/config.go`, `internal/config/config_test.go`, `internal/storage/sqlite/cache.go` (`RebuildSearchIndex` only), `internal/storage/sqlite/cache_test.go`, `internal/store/migrate.go`, `internal/store/migrate_test.go`, `internal/store/store.go`, `internal/store/store_test.go`, `internal/storage/storage.go` (the dangling comment only). **No file under `migrations/`.** |
| 20 | D | `internal/cache/envelopes.go`, `internal/cache/search.go`, `internal/cache/envelopes_test.go`, `internal/storage/sqlite/cache_capture_test.go` (new; the capture-only scratch test that prints SQLite's `(fragment, args)` pairs, deleted before the ticket closes) |

**Shared files and their boundaries**, summarised from the table:

| File | Lanes | Boundary |
|------|-------|----------|
| `internal/storage/storage.go` | B, D | serial seam, order B → D; each ticket writes its own interface method or comment |
| `internal/storage/conformance/conformance.go` | A, B, D | serial seam, order A → B → D; each ticket writes its own case entry |
| `internal/imap/sync.go` | A, D | A owns the ladder and the cold path; `18` removes only the decode-record write |
| `internal/server/cache_messages.go` | A, D | `03` owns the flight path; `18` deletes only the decode adapters and their call sites |
| `internal/cache/index.go` | A, D | `02` owns the interface and the Postgres implementation; `18` edits one stale comment |
| `internal/storage/sqlite/cache.go` | D | `18` and `19` only — `02`'s SQLite index method goes in a new `internal/storage/sqlite/index.go` so lane A never opens this file, and `20`'s capture test goes in a new `internal/storage/sqlite/cache_capture_test.go` (scratch, removed before `20` closes) so no ticket edits this file alongside another |
| `internal/server/calendar.go` | B, D | `15` touches `mergeCalendarPref` and nothing else; `17` owns the handlers and the `buildPage` calls; `renderCalendar` (`:1704-1712`) is in neither ticket's bounds — it sits in the hunk context shared by the two diffs. `15`'s handler test is a new file |

## Verification

Postgres **is** available and three tickets need it. The dev environment brings
a local cluster up on `127.0.0.1:55432` with data in `~/webmail-pg/data`, and
`docs/dev-environment.md` records the command:

```sh
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start
```

Its DSN is in `WEBMAIL_POSTGRES_DSN` in `/home/claude/webmail-dev/dev.env`.
Credentials live only in that file: read it by path, never print a value, never
copy one into a ticket, a comment or a commit. The mail stack (IMAP, SMTP,
Pigeonhole) stays unused — none of these tickets sends or fetches mail.

Per ticket, as `AGENTS.md` requires: the `tdd` skill, `use-modern-go`,
`gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./...` green, and an independent `reviewer` pass — a different model,
fresh context, a bounded brief with the diff inlined and the ticket's acceptance
criteria named — before the ticket counts as done.

How each class of ticket is verified, since not all of them are one test:

- **Reproduce-first tickets (02, 03, 04, 09, 10, 11, 12)** land their
  reproduction in the first commit, and the reproduction's result is quoted in
  the ticket's `## Comments` before the fix is written.
- **If a reproduction shows no defect**, the rule is that the ticket records the
  captured evidence in `## Comments`, opens that comment with `wontfix`, makes no
  code change, and the phase's close-out note records the finding number as
  `wontfix` against the report. The audit report is a dated record, not carried
  on `main`, and is not rewritten; the marking lives in `## Comments` and in the
  close-out note. No speculative patch is written to justify the ticket.
  **`09` is the named exception, and it is not optional:** its migration file
  carries `18`'s seven `DROP COLUMN` statements, so the file is written and
  committed whatever the `EXPLAIN` capture shows. A capture that fails to
  justify the index means the **index** is dropped from the migration — the pair
  ships carrying `18`'s drops alone — and the `wontfix` note names only the
  index. The migration file is never skipped entirely, and `18` is never left
  without a vehicle. Every other reproduce-first ticket (02, 03, 04, 10, 11,
  12) takes the rule above unchanged.
- **Behavioural tickets (01, 05, 06, 07, 08, 13, 14, 15, 16, 17)** are
  verified by the named test in their acceptance, which must fail before the
  change and pass after it. Where a seam's behaviour changes
  (`CapSessionsPerUser`, `PutAddress`, the calendar-pref upsert), the
  conformance or seam test is co-edited in the same change.
- **Schema tickets (09, 18)** are verified by both migration sets parsing
  identically (`TestMigrationSetsMatchSchema`), by the pinned schema lines in
  `migrations/schema_test.go` (`TestSchemaParserReadsKnownSchema` and the golden
  migration list in `TestMigrationSetIsTheV1GoldenSet`), and by the copy tool's
  column list. `09` captures `EXPLAIN (ANALYZE, BUFFERS)` for the list query
  against the dev cluster before and after the migration, with the seeded
  folder size that made the planner choose, and records both in `## Comments`.
  The capture is evidence, not a gate on the **file**: `18`'s drops need that
  migration either way. It is a gate on the **index**, which is dropped from the
  pair if the capture shows it does not matter (the `wontfix` rule above).
- **Measured tickets (10, 12)** run on the dev cluster: `10` enables statement
  logging on it (`log_statement = 'all'`, reloaded with
  `SELECT pg_reload_conf()`), reads `~/webmail-pg/postgres.log`, and records the
  statement count per request shape, naming the toggle it used and resetting it
  afterwards; `12` runs `BenchmarkMessageOpen` at the part cap with `-count=5`
  and `-benchmem`. Neither is accepted on the report's numbers.
- **Lean tickets (19, 20)** are verified by a **pre-change**
  `deadcode -test ./...` capture (`19`; `go run
  golang.org/x/tools/cmd/deadcode@latest -test ./...` when the binary is not on
  `PATH`) and by a **pre-change** golden-SQL capture (`20`), not by a check run
  after the symbols are already gone.

Nothing in this phase is verified by a screenshot, and nothing in it needs the
dev mail stack.

## Rework pass (2026-12-01)

The first draft of these tickets failed an independent quality audit: seven were
sent back and three more carried unfalsifiable acceptance lines. This pass
applied the audit's findings as decisions. **Tickets changed: 02, 05, 08, 09,
10, 12, 15, 16, 17, 18, 19, 20, plus this spec** (the file ownership table, the
verification section, the `wontfix` rule, and the decided rules for 15, 19 and
the 09/18 split). Tickets 01, 03, 04, 06, 07, 11, 13, 14 are unchanged.

The corrections, so a reviewer can check them without re-deriving the audit:

- **19**: the report's premise is false (`store.Open` delegates to
  `OpenWithConfig`, which applies the derived limits), so the fix is deletion
  and the evidence is a pre-change `deadcode` capture. The contradictory
  "tests deleted with them / repointed at `loadMigrationsFrom`" pair is
  resolved as one co-edit, stated once.
- **09 / 18**: one owner for the migration pair (09), 18 made code-side only,
  the "if `EXPLAIN` is fine, don't write the migration" stop condition replaced
  by the rule below (the pair always ships; the index may not), and the
  filename named concretely (`0012`/`0013`).
- **05**: the sub-second `last_seen` alternative is dropped with the migration
  and copy-tool edits it implied; only the `keepID` seam remains.
- **15**: moved to lane D, with the `calendar_prefs` primary key verified rather
  than assumed, and its `calendar.go` boundary written into both 15 and 17.
- **12**: a ≥20% ns/op threshold instead of "the delta between the two runs",
  and a counter on the dark-scan seam instead of a cache-hit proxy.
- **16**: the escape hatch removed — the completeness check is the count
  assertion against the router's registered `POST` patterns — and the
  seven-route claim must be re-verified before the ticket is claimed.
- **20**: golden SQL strings captured at HEAD for both dialects, then byte
  identity; and the count/order contradiction resolved (`CountFiltered` gains no
  `ORDER BY`).
- **08 / 17 / 15**: `08`'s "comment only" claim on `internal/server/filters.go`
  is dropped (that file is `14`'s), so it does not collide with `14`; `17`
  records the `calendar.go` boundary it shares with `15`.
- **02**: `chooseBranch` returns the deciding rung so the test asserts it, and
  the two omitted rungs (`prev.Syncing`, `UIDValidity`) are named.
- **10**: "meaningful share" replaced with a count threshold.

### Corrections after the two independent audits

Five defects the two later independent audits found were corrected in place, in
this spec and in four tickets. Nothing else moved; tickets 01–08, 10–15, 18 and
19 are unchanged by this pass.

- **Spec `wontfix` rule, and ticket 09:** the rule said it applied to every
  reproduce-first ticket, which would have let a non-reproducing `09` skip a
  migration carrying 18's seven `DROP COLUMN` statements. The rule now names
  `09` as its one exception — the index is dropped and the file still ships —
  and ticket 09 and the `09` decided rule say the same thing.
- **Ticket 09:** naming `migrations/sqlite/0013_date_index.sql` forces an entry
  in `sqliteMigrationRenames` (`migrations/schema_test.go:383`, resolved by
  `TestMigrationSetsInLockstep` at `:410`), so that edit is now in 09's file list
  and acceptance instead of being discovered by a red test.
- **Ticket 20:** the golden-SQL capture calls the `sqlite` package's unexported
  helpers, which needs a scratch test there; `internal/storage/sqlite/cache_capture_test.go`
  is now in 20's allowed edits in both the ticket and the ownership table, and
  in the shared-file note for `internal/storage/sqlite/cache.go`.
- **Ticket 17:** "its render path" was unbounded and `renderCalendar`
  (`internal/server/calendar.go:1704-1712`) sits two lines below 15's last hunk
  in the same file, inside git's three lines of context. 17 now declares
  `renderCalendar` out of its bounds, states that 15 owns `mergeCalendarPref`
  only, and both the ticket and the ownership table say it.
- **Ticket 16:** the completeness count was described against `routes.go` the
  file, which is the source scan the ticket rejects. It is now pinned to runtime
  introspection — the router's registered `POST` patterns, counted through a
  `routeRegistrar` seam in `routes.go` and never by reading or grepping the
  file.

## Close-out

**Phase status: resolved.** Twenty tickets, all implemented and merged onto
`ponytail-audit`; every lane passed an independent review, and the review
artifacts are consolidated under `reviews/lane-{a,b,c,d}.md`.

| Merge | Lane | Tickets |
|-------|------|---------|
| `fdfb1ed` | C | 01, 06, 12, 13, 14 (and the address-row a11y fix) |
| `85fc007` | A | 02, 03, 04, 07, 11 |
| `1b96eab` | B | 05, 08, 10, 16, 17 |
| `242ce57` | D | 09, 15, 18, 19, 20 |

**Counts:** 20 tickets, 4 lanes, 0 `wontfix`. Every reproduce-first ticket
landed its reproduction, and the two measurement-first tickets closed on their
measurements — `12` cleared its ≥20 % threshold (98.02 ms → 21.08 ms at the part
cap, −78.5 %, independently re-measured) and `10` closed on a count below its
threshold (exactly one settings read per authenticated request, so no
memoisation was added). `08`'s stated defect did not reproduce at HEAD; that is
recorded on its ticket, not passed over.

**The P1 review caught.** Lane D's review found that ticket 09's named pin test
`TestEnvelopeDateIndexMatchesTheListOrder` did not exist, and that the only index
pin asserted the *normalized* form because `normalizeColumns` strips
`NULLS LAST` — so deleting `NULLS LAST` from
`migrations/postgres/0012_date_index.sql` would have reintroduced exactly the
defect ticket 09 fixes while every schema, drift and lockstep test stayed green.
Fixed before landing by `a8c2564`, which pins the raw `CREATE INDEX` text of both
migration files; the P1 is closed.

**Carried forward.** Every accepted P2 and known limitation is recorded under its
ticket's `## Resolution` rather than dropped: ticket 03's `Plan`+execute re-begin
window (a wasted refetch, not corruption), ticket 17's prose-vs-reproduction
contradiction and its fragment-based rendered-output assertion, ticket 20's
unasserted SQLite golden pairs and its +24 source lines, ticket 18's stale
`docs/BLUEPRINT.md` column text and its 09→18 bisect hazard, ticket 10's
unimplemented optional third case, and ticket 08's corrected premise (an unusable
`ORGANIZER` does not fail the reply build at HEAD, so that fix is
defence-in-depth plus a widened gate).

**Not edited by this close-out:** `docs/blueprint.json` and the generated
`docs/BLUEPRINT.md` — the `v1.11-1` phase entry and the regeneration of
`BLUEPRINT.md` remain the plan-of-record action, as recorded under **Out of
scope**.

