# Lane 4 — storage correctness, entry/config, whole-repo lean sweep

Read-only audit. No code changed. Repo: `/home/claude/webmail` @ working tree.

Ranking key per finding: **correct** (does it fix a real wrongness), **safe** (risk of the
change), **load** (how much the fix removes/keeps), **tested** (what already guards it),
**fast** (perf effect), **lean** (dead weight removed). Blanks mean "not a factor".

---

## 1. Cold-sync wipe and its "syncing" marker are two separate writes, in the wrong order

**What.** `startColdSync` first deletes every cached row for the mailbox, then (only after
the server's `LISTUIDs` round-trip) writes the index row that marks the mailbox as
`syncing`.

- `internal/imap/sync.go:312` — `s.envelopes.DeleteMailbox(ctx, userID, mailbox)`
- `internal/imap/sync.go:331-334` — `s.index.Update(ctx, cs.state(true))` ("mark syncing")
- The ladder that decides what survives a reopen: `internal/imap/incremental.go:29-46`
- The list path that trusts the index: `internal/server/cache_messages.go:106-122`

**Problem.** Between those two statements the database says "this mailbox is complete and
valid" (`syncing=false`, `exists_count=50`, `uidvalidity` unchanged) while the cache holds
**zero** rows. Any failure in that window — a crash, a cancelled request context, a
dropped IMAP connection during `ListUIDs` — leaves that state persisted. On the next open
`chooseBranch` sees the same UIDVALIDITY, `Syncing == false` and the same HIGHESTMODSEQ and
takes **`BranchValid`**: "cache is fine, do nothing". `ListMessages` then reports
`Cached = state.Exists` (50) and returns an empty list. The folder reads as empty with a
non-zero count until the server's HIGHESTMODSEQ changes (a new delivery, a flag change by
another client) or the mailbox is invalidated by a move. Nothing in the conformance suite
or the sync tests covers this interleaving.

Marks: correct ✓ · safe ✓ (a reorder) · fast ✓ · tested ✗ (add one).

**Fix (smallest).** Write the syncing marker *before* the wipe: move the
`index.Update(cs.state(true))` call above `DeleteMailbox`, and keep the existing comment's
intent ("a concurrent reader sees a partial cache"). Then the crash window leaves
`syncing=true`, `chooseBranch` takes `BranchRebuild`, and the next request repairs itself.
The cost is that a reader in the gap sees "syncing 0 of M", which is honest.

**If we skip.** A single unlucky disconnect at the wrong moment leaves one user's folder
permanently blank-looking with a plausible message count, with no log line and no
self-repair. It looks exactly like a data-loss bug to the user and cannot be reproduced on
demand.

---

## 2. `mergeCalendarPref` is a read-modify-write over a delete-all-and-reinsert save

**What.** One calendar's colour/visibility is saved by reading the user's whole preference
set, changing one entry, and replacing every row.

- `internal/server/calendar.go:1683-1703` (`mergeCalendarPref`)
- `internal/store/settings.go:106-...` (Postgres `SaveCalendarPrefs`: `DELETE ... WHERE user_id = $1` then per-row inserts)
- `internal/storage/sqlite/store.go:198-...` (same shape)

Callers of `SaveCalendarPrefs` in production: exactly one — `mergeCalendarPref`. It only
ever changes a single `(user_id, calendar_path)` row.

**Problem.** Lost update. Two requests that overlap (two tabs toggling different calendars,
a double-submitted form, a retry) both read the same set, then both replace it: the second
write silently drops the first one's row. The transaction makes each replace atomic, so a
reader never sees a half-written set — that is not the bug. The bug is that the operation
being modelled ("upsert this one row") is implemented as ("replace the set"), which
requires a read the write cannot serialise against.

Marks: correct ✓ · safe ✓ · load ✓ (drops a read + a delete) · tested ✗.

**Fix (smallest).** Give the store a single-row `UpsertCalendarPref` (`INSERT ... ON
CONFLICT (user_id, calendar_path) DO UPDATE SET color = EXCLUDED.color, visible =
EXCLUDED.visible, updated_at = now()` / `unixepoch()`), have `mergeCalendarPref` call it and
delete its read; then `SaveCalendarPrefs` has no production caller and can go, or stay only
if the "replace the set" shape is wanted for a future bulk editor. This removes a method
from `storage.CalendarPrefStore` (`internal/storage/storage.go:93-94`) rather than adding
one.

**If we skip.** A user with two calendar tabs loses a preference change and has no way to
tell why. It is rare, silent, and the report will read as "the colour keeps resetting".

---

## 3. The Postgres date index does not match the ORDER BY every list and search uses

**What.** Envelope reads page newest-first with a NULL-last floor and a UID tiebreak:

- `internal/cache/envelopes.go:205`, `:259`; `internal/cache/search.go:70`, `:131`
  (`ORDER BY internaldate DESC NULLS LAST, uid DESC`)
- `internal/storage/sqlite/cache.go:162`, `:205`, `:281`, `:314` (identical text)
- The index both dialects declare: `migrations/postgres/0001_init.sql:63-64` and
  `migrations/sqlite/0001_init.sql:68-69`
  (`(user_id, mailbox, uidvalidity, internaldate DESC)`) — identical DDL, identical text,
  so `TestMigrationSetsMatchSchema` (and `TestSchemaParserReadsKnownSchema`, which pins the
  index line) see nothing wrong.

**Problem.** The same `internaldate DESC` means different orderings in the two engines.
SQLite sorts NULLs last under `DESC`, so its index matches `DESC NULLS LAST` exactly.
Postgres defaults to NULLS **FIRST** for a DESC index key, so the index order is not the
query's order and the planner must sort the whole `(user_id, mailbox, uidvalidity)` range
before it can apply `LIMIT`. The `uid DESC` tiebreak is in neither index. This is exactly
the class the schema test cannot see: the DDL is byte-identical, the semantics are not.

Marks: correct ✓ · safe ✓ (migration only) · fast ✓ · load — 1 index gains a column.

**Fix (smallest).** One new migration pair replacing the index with
`(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)` — both sets, to
keep the lockstep test green (SQLite's is redundant-but-harmless and also gains the UID
tiebreak), and update the pinned index line in
`migrations/schema_test.go:557`. Do **not** add it to Postgres only: the schema test
compares index definitions and would fail, which is the test doing its job.

**If we skip.** A 50k-message folder pays a full sort on every page render and every
search page, in the layer whose whole purpose ("a message list renders without contacting
IMAP") is latency. It will not show up in dev, where folders are small.

---

## 4. Four columns in the schema have no reader and no writer

**What.**

- `mailbox_index.uid_list` (jsonb / TEXT), `mailbox_index.sort_field` (text),
  `mailbox_index.valid` (boolean) — declared in `migrations/postgres/0001_init.sql:44-56`
  and `migrations/sqlite/0001_init.sql:47-60`.
- `envelope_cache.decode_last_attempt` — `migrations/postgres/0010_envelope_decode_state.sql:23`,
  `migrations/sqlite/0011_envelope_decode_state.sql:27`. The migration comment already admits it: "no
  writer sets it yet".

**Problem.** No Go code selects or writes any of the four (grep over `internal/`, `cmd/`,
`tests/` for `uid_list`, `sort_field`, `valid`, `decode_last_attempt`: only the migration
files, the schema test's pinned line, and `internal/cache/index.go:100`'s comment "columns
owned by later sync stages (uid_list, sort_field, valid) are left at their defaults"). The
cost is not the bytes: each column is carried in two migration sets, in the golden schema
line (`migrations/schema_test.go:559`), and in the SQLite→Postgres copy tool
(`internal/storage/migratestore/tables.go:103-105` and `:126`), where every future schema
change has to keep them in step.

Marks: correct ✓ · safe — a drop migration is not reversible, so stage it · load ✓ ·
tested ✓ (schema test pins the change).

**Fix (smallest).** Either (a) stop paying for them everywhere but the schema — drop the
three `tables.go` entries and the `decode_last_attempt` entry, and fix the comment — or
(b) a new migration pair `DROP COLUMN` ×4 with the golden list extended. (a) is one commit
and no schema risk; (b) is the honest fix. Do not leave as is: the comment in
`index.go` says a later stage will use them, and there is no such stage.

**If we skip.** Every schema change pays a small tax forever; the copy tool advertises
columns the app never fills, which makes a migrated database look populated where it is
empty.

---

## 5. The rollback refusal (`ErrSchemaTooNew`) is mapped in two commands and not the third

**What.**

- `cmd/webmail/main.go:247-260` — `logSchemaTooNew`
- `cmd/migrate/main.go:59-72` — same function, copied
- `cmd/webmail-rotate-key/main.go:64-70` — opens storage the same way, **no** mapping; a
  newer-schema database arrives as `slog.Error("failed to open database", ...)`.

**Problem.** The refusal is the one thing an operator sees right after a rollback. Two of
the three commands explain it ("upgrade the binary or restore the backup"); the key
rotation command prints a generic open failure, which sends the operator looking at
credentials and hostnames. Same root cause as #6: two copies drifted from a third caller.

Marks: correct ✓ · safe ✓ · tested ✓ (`internal/store/schema_gate_test.go` covers the error,
the commands' logging is only partly tested).

**Fix (smallest).** See #6: one exported helper, called from three places.

**If we skip.** A rollback's diagnosability depends on which command the operator happens to
run.

---

## 6. `logSchemaTooNew` is copied verbatim in two `main` packages

**What.** `cmd/webmail/main.go:247-260` and `cmd/migrate/main.go:59-72` — identical body,
identical doc comment (both say "It takes a logger rather than using the default so the
refusal is testable").

**Problem.** Two copies of a 12-line function that must change together, and they already
have a third caller that does not have it (#5). Cross-package duplication of logic about a
type that lives in `internal/store`.

Marks: lean ✓ · load ✓ (−12 lines) · correct ✓.

**Fix (smallest).** Export it from `internal/store` next to `ErrSchemaTooNew`
(`internal/store/migrate.go:40-70`), e.g. `store.LogSchemaTooNew(logger, err) bool`; delete
both copies; add the rotate-key call. One function, three callers.

**If we skip.** The next change to the refusal (a new field, a doc URL) is a three-file edit
that nobody will remember to make in all three.

---

## 7. Postgres duplicates the search-text predicate four times; SQLite factored it once

**What.** The same `strpos(lower(...))` / `jsonb_array_elements` predicate block is written
out inline in:

- `internal/cache/envelopes.go:241-255` (`ListFiltered`)
- `internal/cache/envelopes.go:268-282` (`CountFiltered`)
- `internal/cache/search.go:57-68` (`Search`)
- `internal/cache/search.go:114-127` (`SearchAll`)

SQLite solves it: `internal/storage/sqlite/cache.go:236-260` (`listFilterConds`) and
`:296-335` (`searchConds`) build predicates + args once. The doc comments on both sides
promise "the same predicates ... so a page and its match count cannot disagree" — that
promise is enforced by construction on one dialect and by hope on the other. A future filter
criterion (say "has attachment" by JSON, or a CC field) must be added in four places.

Marks: lean ✓ · load ✓ (−~50 lines) · correct ✓ (removes a drift path).

**Fix (smallest).** Extract two helpers in `internal/cache` mirroring SQLite's:
`textListCond(cols, term) (string, []any)` and `searchConds(...)`; keep the SQL strings in
one place. `CountFiltered` and `ListFiltered` then share the builder exactly as SQLite's do.

**If we skip.** The filtered-list page and its match count can diverge, which is the exact
failure mode the comments say they are avoiding.

---

## 8. Dead exported API: `store.Open`, `config.Duration.MarshalText`/`String`, `RebuildSearchIndex`

**What.** Verified with `go run golang.org/x/tools/cmd/deadcode@latest -test ./...` plus grep:

- `internal/store/store.go:111` — `func Open(ctx, dsn)` has **zero** callers, in production
  or tests (`OpenWithConfig` is what `internal/storage` uses).
- `internal/config/config.go:42` (`Duration.MarshalText`) and `:50` (`Duration.String`) —
  no callers; nothing encodes a `Duration` back to TOML.
- `internal/storage/sqlite/cache.go:401` — `RebuildSearchIndex` is documented as the repair
  path in the FTS migration comment (`migrations/sqlite/0008_envelope_fts.sql`), but nothing
  invokes it outside its own test. An operator cannot reach it: it is not on the seam, not
  in `cmd/`, and not in a maintenance sweep.
- `internal/store/migrate.go:81` — `loadMigrations()` is called only from
  `migrate_test.go:91,265`; production uses `loadMigrationsFrom(migrations.Postgres())`.
- Dangling doc comment for a symbol that no longer exists:
  `internal/storage/storage.go:24-26` ("`ErrSQLiteNotImplemented` used to report ...").

Marks: lean ✓ · load ✓ · safe ✓ · tested — `store.Open` has no test to update.

**Fix (smallest).** Delete `store.Open` and both `Duration` methods. Decide
`RebuildSearchIndex`: either wire it into `Backend.Maintain`/a documented one-shot (delete if
the Vacuum scenario is rejected) — a repair path nobody can call is documentation, not
code. Repoint `loadMigrations`'s two test callers at `loadMigrationsFrom(migrations.Postgres())`
and delete it. Delete the three-line dangling comment.

**If we skip.** `store.Open` invites a second way to build a pool (with the derivation
skipped), and the dangling comment is a small lie in the file every newcomer opens first.

---

## 9. The maintenance sweep is duplicated across the two backends

**What.** `internal/storage/postgres.go:57-75` (`maintainPostgres`) and
`internal/storage/sqlite.go:66-83` (`maintainSQLite`): identical control flow — purge expired
sessions, then drain stale rate-limit windows in batches of
`store.DefaultStaleFailureBatch` until a short batch — differing only in the concrete types
(`*session.Repository` vs `*sqliteStore.SessionRepository`).

**Problem.** Both packages already expose the two methods the sweep needs
(`PurgeExpired`, `PurgeStaleFailures`) with identical signatures. Two copies of a loop with
a termination condition that must not drift.

Marks: lean ✓ · load ✓ (−15 lines) · safe ✓.

**Fix (smallest).** One function taking
`interface{ PurgeExpired(context.Context) (int64, error) }` and
`interface{ PurgeStaleFailures(context.Context, time.Time, int) (int64, error) }`
(anonymous, declared in `internal/storage/storage.go`), called by both `open*`. The
error-wrapping strings are worth keeping identical anyway.

**If we skip.** A fix to the batch loop (a bound on iterations, a log line) lands in one
backend and not the other, and the SQLite deployment — the one with a single writer — is the
one nobody runs the sweep against in dev.

---

## 10. `config` has three near-copy env parsers and two near-copy path-segment validators

**What.**

- `internal/config/config.go:331-378`: `envInt`, `envInt64`, `envInt32` — same body, three
  widths.
- `internal/config/config.go:517-527`: the CardDAV block and the CalDAV block are the same
  three checks (`url.Parse` absolute, then `name == "" || "." || ".." || contains / or \`)
  with different field names; the two must change together (this is the validation that
  keeps a collection name a single path segment — a security-relevant check).

Marks: lean ✓ · load ✓ (−20 lines) · safe ✓.

**Fix (smallest).** `func envValue[T int|int64|int32](name string, target *T) error` using
`strconv.ParseInt(raw, 10, bits)` with `unsafe.Sizeof`-free bit size via a small per-type
map, or simply keep `envInt64` and convert at the two call sites; and one
`validateSegment(field, name string) error` used by both DAV sections.

**If we skip.** The next DAV-ish section (JMAP? a shared collection?) will copy the segment
check a third time, and the copies are one edit away from disagreeing on `\\`.

---

## 11. Service-worker precache list and `base.html`'s script list have drifted

**What.** `templates/base.html:14-24` loads 11 scripts; `static/sw.js:48-57`
(`SHELL_ASSETS`) precaches 6. Missing from the shell: `dialog-guard.js`, `realtime.js`,
`nav.js`, `ui.js`, `toast.js`, `selection.js`. The guard test,
`internal/server/pwa_test.go:180-206`, only checks that every *listed* asset is servable —
it cannot see a script that is loaded but not listed.

**Problem.** An offline navigation serves a cached page whose HTML references six scripts
the cache does not hold, so those requests fail and the page renders without selection, the
toast, the nav behaviour or the dialog guard. The list's own comment claims it is
"everything needed to render a cached page offline". Caveat: offline was superseded by a
later ADR (`docs/release-notes-v0.9.md:132` says offline is deferred and blocked on
superseding ADR-0014), so this may be deliberate scoping rather than an oversight — but
nothing in the file or the test says so, and `realtime.js`/`nav.js` are exactly what a
cache-served page would want.

Marks: correct ✓ (if parity is intended) · safe ✓ · tested ✗.

**Fix (smallest).** Either add the six paths, or — better — make the test read
`templates/base.html`'s `<script src>` list and assert every local script is in
`SHELL_ASSETS` (or in an explicit, commented exclusion list). The second turns a silent
drift into a failing test either way.

**If we skip.** Offline mode is subtly half-broken and stays that way; the next script added
to `base.html` silently widens the gap.

---

## 12. No golangci-lint config — is that a finding? Yes, a small one

**What.** No `.golangci.y*ml`, no `Makefile`, no `staticcheck.conf`. What CI does run:
`gofmt -l` (`scripts/ci.sh:32-39`, `.gitea/workflows/ci.yaml:52-58`), `go build` with
`CGO_ENABLED=0`, `go vet`, `govulncheck`, race + coverage, and `scripts/check-gate.sh`
(80% floor + every package has tests).

**Problem.** The existing gate is unusually good, and it already catches what most lint
configs are added for. The gap is the class `vet` does not cover and this repo demonstrably
has: `unused` (would have flagged `store.Open`, `Duration.MarshalText`,
`Duration.String`), `unparam` (the `ctx`-only wrappers), `errorlint`, and
`sqlclosecheck` (which is the check that guards the one thing a dual-driver store can get
wrong quietly). So: not a defect, but the cheapest way to stop findings like #8 recurring.

Marks: correct ✓ (preventive) · safe ✓ · tested n/a.

**Fix (smallest).** A `.golangci.yml` enabling `unused`, `unparam`, `errorlint`,
`sqlclosecheck`, `ineffassign`, `bodyclose` with the default linters off, and one CI step
(`golangci-lint run --timeout 5m`). Pin the version, or the lint result becomes a function
of the day.

**If we skip.** Nothing breaks; dead exports and unused parameters keep accumulating at
their current slow rate, and the reviewer pays for them instead.

---

## 13. God files: one split pays, one does not, one is optional

**Judged by job separation, not line count.**

**(a) `internal/server/calendar.go` (97 KB, 104 top-level funcs) — a split pays, but as a
move, not a fan-out.** Three unrelated jobs share the file:
1. HTTP handlers (`handleCalendar*`, `saveEvent`, `putEvents*`, invitation sending) —
   `calendar.go:496-1030`, `:1251-1660`.
2. Calendar *model* arithmetic that has no HTTP in it: `masterEvent`/`replaceOverride`/
   `occurrenceEvent`/`formatRecurrenceID`/`parseRecurrenceID` (`:1956-2060`),
   `parseFormWindow`, `encodeCalendar`, `newCalendarUID` (`:2072-2160`).
3. Pure *layout*: `gridBlock`/`layoutGrid`/`assignLanes`/`decorateDays`/`weeksOf`/
   `materializeDays` (`:2314-2520`) and the geometry helpers (`:345-353`).
Group 2 is an iCalendar/occurrence concern that already has a home (`internal/calendar`
holds `Event`/`Occurrence`/`PendingCancel`), and group 3 is geometry that any second view
would reuse. A same-package file split alone is churn; moving group 2 into
`internal/calendar` (and letting `calendar_internal_test.go`'s 80 KB split with it) is the
split that pays. Fix: move group 2 first, re-measure; do not mechanically slice at 500 lines.

**(b) `static/app.css` (127 KB, 3806 lines) — no split pays.** Measured: 253 distinct class
selectors, **0** unreferenced in `templates/**`, `static/*.js`, `internal/**/*.go` — the
sheet is dead-selector clean. It is already sectioned by surface (`== shared: the panel ==`,
`== surface: mail ==`, `== surface: message ==`, …) with a reason on nearly every rule, and
it is guarded by `internal/server/page_shell_css_test.go` (84 KB) and
`TestDesignMDMatchesAppCSS`. Splitting it by surface would buy cascade-order risk (the
reason those rules are in this order is the cascade) and lose the single-file review diff.
Leave it.

**(c) `tools/browser-smoke/cmd/smoke/main.go` (4335 lines, 88 funcs) — optional.** It mixes
chromedp plumbing (`doSteps`, `evalJSON`, `pollState`, `wait*`), fixture setup (`runIMAP`,
`loadDevEnv`, `ensureMailRows`) and eight feature checks (login, CSP, compose, search,
keyboard, message actions, filters, calendar). `leave.go` (497 lines) is the precedent for
splitting. Pay: low — it is a host-local tool, outside CI by design, and a reviewer reads
one check at a time anyway. Do it only when touching it: extract the calendar group
(`checkCalendar*`, `gridBlockProbeJS`, `waitGridBlock*`, ~600 lines) into `calendar.go` in
the same package.

---

## 14. Docs reference a `make dev` target that does not exist

**What.** `AGENTS.md` ("Log levels have a written policy") says "a plain `make dev` shows
the app working". There is no `Makefile`, `*.mk` or `justfile` anywhere in the repo
(`find . -maxdepth 2 -iname 'Makefile*'` → empty).

**Problem.** Small, but it is an instruction in the file every agent and newcomer reads
first, and it cannot be followed. Either the target exists somewhere else (the dev host) or
the sentence is stale from before `scripts/*.sh`.

**Fix (smallest).** Repoint the sentence at the real entry point (`./scripts/ci.sh`,
`go run ./cmd/webmail` with `WEBMAIL_CONFIG`), or add the 5-line `Makefile` with `dev` and
`test` targets. Deleting the clause is also fine.

**If we skip.** One wasted minute per new reader, and the phrase "the app's default log
level is what `make dev` shows" stops being a checkable claim.

---

# Checked and clean (negative results, so the next agent does not redo them)

- **Migration lockstep and the runner.** Both sets parse-identical under
  `TestMigrationSetsMatchSchema`; the SQLite-only FTS file and the 0008→0009 rename map are
  the only two recorded escapes and both are guarded. The runner takes a Postgres advisory
  xact lock inside the migration transaction, refuses `dbVersion > buildVersion` before
  applying anything, and applies the whole batch in one transaction on both backends. SQLite
  needs no lock (single writer) and its DSN sets `_txlock=immediate`, so the "upgrade to a
  write lock mid-transaction" failure cannot happen.
- **Transactions.** Every `Begin`/`BeginTx` in `internal/store`, `internal/cache`,
  `internal/storage/sqlite`, `internal/storage/migratestore` has a `defer Rollback` and a
  checked `Commit`. No transaction is opened and left to garbage collection.
- **Connection leaks.** No `rows` is read without a deferred `Close` in `internal/cache`,
  `internal/store`, `internal/session`, `internal/storage/sqlite` (checked mechanically and
  then by eye). Pool-open error paths close the pool (`openPool`, `openSQLite`'s
  `db.Close()` on a migrate failure, `migratestore`'s two defers).
- **SQLite placeholder blow-up.** `SetFlags` builds one `?` per UID (`sqlite/cache.go:439`)
  which would hit `SQLITE_MAX_VARIABLE_NUMBER` at scale — but the only production caller is
  the bulk path, capped at `maxBulkUIDs = maxSettingsPageSize` = **500**
  (`internal/server/bulk.go:35-45`, `internal/server/settings.go:38`). Not a finding;
  checked so nobody re-raises it.
- **Indexes that do exist and are used.** `sessions(user_id)`, `sessions(expires_at)`,
  `rate_limit(window_start)` back the sweeps; the envelope primary key covers every
  `(user, mailbox, uidvalidity[, uid])` lookup; `identities UNIQUE(user_id, address)` covers
  both the identity list and the reply matcher; `message_render`'s primary key is the whole
  lookup.
- **Config ↔ docs lockstep.** All 38 `WEBMAIL_*` overrides in `internal/config` appear in
  `config.example.toml` or `docs/`; every non-table key in `config.example.toml` has a
  struct tag. Unknown TOML keys are rejected (`DisallowUnknownFields`), validation joins all
  errors into one, and secrets are length/base64-checked.
- **Templates.** 52 `{{define}}` blocks, all used (checked across `{{template}}`/`{{block}}`
  and the Go render names). No dead fragment.
- **CSS.** 253 class selectors, 0 unreferenced (see 13b).
- **gofmt / vet.** `gofmt -l .` empty; `go vet ./...` clean; the CI workflow and
  `scripts/ci.sh` enforce both.
- **Dead-code sweep.** With `-test`, the only unreachable production symbol is
  `store.Open` (see #8); everything `deadcode` flags in
  `internal/storage/conformance/conformance.go` is reachable from the two `_test.go` files
  that drive it, i.e. not dead.

# Not checked

- No database was started and no test was executed: every claim above is from reading code
  and DDL, or from `gofmt`/`go vet`/`deadcode` (which need no services). Findings #1, #2, #3,
  #11 in particular deserve a failing test first.
- `internal/storage/conformance/conformance.go` (1716 lines) was skimmed, not read: I did
  not enumerate which of my findings its cases would already catch.
- Packages outside the audit's scope were skimmed at most: `internal/sanitize`,
  `internal/mailparse`, `internal/smtp`, `internal/managesieve`, `internal/addressbook`,
  `internal/dav`, `internal/undo`, `internal/updates`, `internal/plugins`, `internal/imap`
  beyond `sync.go`/`incremental.go`.
- `tests/faketier`, `tests/integration` were not read; `tools/browser-smoke` was skimmed for
  structure only.
- `internal/server/calendar.go` beyond the preference/handler sections; `app.css` visual
  correctness; `static/*.js` behaviour (only the `sw.js`/`base.html` parity check was made).
- The Postgres legs of the conformance suite were not run, so no dialect claim here is
  backed by a live query plan; #3 is a reasoning argument from documented NULL ordering.
- Release/deploy prose (`docs/deployment.md`) beyond the schema-gate references.
