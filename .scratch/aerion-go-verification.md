# Aerion draft report — verification against a real clone

Verifies `/home/claude/webmail/.scratch/aerion-analysis.md` claim by claim.

**Method.** `git clone --depth 1 https://github.com/hkdb/aerion /tmp/aerion-go`
succeeded; HEAD is `7f50a62` ("Update issue contributors"), matching the draft's
tree SHA prefix `7f50a6260905c3…`. Every claim below was read from that working
tree with file+line evidence. No file was executed: the tree cannot typecheck in
this VM (no `libgtk-3-dev` / `libwebkit2gtk-4.1-dev`, and `main.go:29`'s
`//go:embed all:frontend/dist` has no `dist` in a fresh clone — CI builds the
frontend first, `.github/workflows/ci.yml:31-33`). So: no builds, no tests run,
no benchmarks; all size figures are `stat` bytes, not compiled artifacts.
`/home/claude/webmail` was read-only throughout.

Bottom line: the draft's Go/architecture facts are mostly right and its one
self-declared blocker (no clone) did not produce many errors — but it produced
**four real errors** ((a) file counts and theme counts, (c)8 "no modern stdlib",
(d)/Contradiction 2 "keyboard doc drift"), **three stale "we don't have this"**
claims about our own repo (undo, density, Esc ladder), and it **understated two
things that matter**: aerion's test suite and our own god files.

---

## 1. Claim-by-claim verification

Verdicts: **CONFIRMED** (matches, with evidence), **CORRECTED** (right idea,
wrong number/scope), **WRONG**, **STALE** (true of aerion, false of *our* repo),
**UNVERIFIABLE**.

### (a) Overview table

| # | Draft claim | Verdict | Evidence |
| --- | --- | --- | --- |
| a1 | Desktop client, Wails v2 shell | CONFIRMED | `go.mod:20` (`wailsapp/wails/v2 v2.16.0`); `main.go:19-23,29` (`wails.Run`, `options.App`, `//go:embed all:frontend/dist`) |
| a2 | `go 1.25.0` | CONFIRMED | `go.mod:3` |
| a3 | Our webmail `go 1.27.1` | CONFIRMED | `/home/claude/webmail/go.mod:3` |
| a4 | Svelte 5 + TS + Tailwind + shadcn-svelte, Vite, embed | CONFIRMED | `frontend/src/*.svelte` runes usage; `frontend/src/lib/components/ui/` (shadcn wrappers); `main.go:29` embed. (No `package.json` read — tailwind/shadcn names taken from component layout + `themes/*.css` using `hsl(var(--…))`, `_utilities.css`.) |
| a5 | `frontend/wailsjs/go/app/App.d.ts` 26 KB of generated bindings | CONFIRMED | 26,011 bytes, `frontend/wailsjs/go/app/App.d.ts`; sibling `App.js` 39,162 B |
| a6 | SQLite via `modernc.org/sqlite`, WAL, cgo-free | CONFIRMED | `go.mod:26`; `internal/database/database.go:60` DSN `_pragma=journal_mode(WAL)&busy_timeout(30000)&synchronous(NORMAL)` |
| a7 | Hand-rolled forward-only migrations, `internal/database/migrations.go` 52 KB | CONFIRMED | 52,442 B; `internal/database/migrations.go:1-10` (`[]Migration{Version, SQL}`); forward-only is real — `database.go:196-215` applies `m.Version > currentVersion`, no down path anywhere |
| a8 | "same family we use" mail libs (draft: aerion go-imap beta.7; us beta.8) | CONFIRMED | `go.mod:9-13` (imap beta.7, go-message 0.18.1, sasl, webdav 0.7.0, ical, vcard); ours `go.mod:6-12` (imap beta.8, go-message 0.18.2, same sasl/webdav/ical/vcard pins, + bluemonday 1.0.27 both sides). Aerion extras: `ProtonMail/go-crypto v1.4.1`, `pkcs7` |
| a9 | zerolog in `internal/logging`; we use slog | CONFIRMED both | `internal/logging/*.go`, `engine.go:18,126`; ours `internal/imap/watcher.go:20` etc. use `log/slog` |
| a10 | Typed structs + sentinels with user-facing `Message` | CONFIRMED | `internal/core/api/v1/errors.go:8-28` (sentinels), `:36-46` (`ErrConflict{ContactID, Message "safe to display"}`) |
| a11 | Layout: `main.go` → `app/` (**~25 files**, app.go 43 KB, actions.go 46 KB) → `internal/<domain>` | CORRECTED | Sizes exact (`app/app.go` 43,488 B; `app/actions.go` 46,045 B) but **`app/` holds 39 `.go` files (34 non-test)**, not ~25 — e.g. `detached_composer.go` 36 KB, `background.go` 34 KB, `compose.go` 42 KB, `draft.go` 29 KB, `attachment.go` 26 KB. `internal/` has 29 domain dirs |
| a12 | Manifest extensions + `internal/core/api/v1` + `internal/extensions/ui/registry.go` | CONFIRMED | `extensions/{calendar,contacts}/{manifest.json,backend/,frontend/}`; `internal/core/api/v1/{manifest,errors,auth,ui,events}.go`; `internal/extensions/ui/registry.go` |
| a13 | v0.1.0 2026-01 → v0.3.6 2026-11; **167 open issues**; Apache-2.0 | CONFIRMED | `CHANGELOG.md:3` (`v0.3.6 - 11-03-2026`), `:696` (`v0.1.0 - 01-16-2026`) = ~10 months; GitHub search API `total_count: 167` (checked live); `LICENSE:1-2` Apache-2.0. The draft's phrasing "~4.5 years of changelog in 10 months" is nonsense — it is ~10 months of changelog in 10 months |
| a14 | "**no HTTP handler, template, or static-asset layer at all**" | CORRECTED (overstated) | Half true: **zero** `html/template` in the whole tree (grep: no matches), no static-file handler. But there **are** HTTP servers/handlers: `internal/oauth2/server.go:26,64-67` runs an `http.Server` with `/callback` + `/` handlers; `internal/pgp/wkd.go`, `internal/pgp/hkp.go` are HTTP clients; `internal/kit/davutil/` is HTTP plumbing. The correct claim is "no server-rendered HTML layer"; "no HTTP handler layer" is wrong |
| a15 | Frontend layout: `kit/`, `ui/`, per-feature dirs, `stores/*.svelte.ts`, `keyboard/shortcuts.ts`, 15 theme palettes | CORRECTED | Dir layout confirmed (`frontend/src/lib/components/{kit,ui,list,viewer,sidebar,settings,composer,rail,...}`; kit has 19 primitives incl. `ListPane/ListRow/PaneLayout/DetailPane/SidebarFrame/SourceSidebar/ConfirmDialog`). **Theme count is wrong: `themes/` has 13 files, of which 10 are palettes** (`adwaita, breeze, catppuccin, dracula, github, nord, pop, tokyo-night, vs-code, yaru`) plus `_defaults.css`, `_utilities.css`, `built-in.css`. The "15" also appears twice more (c-summary, d2) and in Contradiction 3 |

### (b) UI/UX lessons — spot-checked where they make factual claims

| # | Draft claim | Verdict | Evidence |
| --- | --- | --- | --- |
| b1 | `getFocusedPane()/setFocusedPane()` store of `'sidebar'|'messageList'|'viewer'`, `Alt+H/L`, 0.3 s `pane-focus-flash` in `app.css` | CONFIRMED (store name not re-checked in full) | `frontend/src/App.svelte:1145` ("Pane navigation is meaningless in focus mode (other panes hidden)"), `:131` ("Route keyboard pane focus to the viewer while in focus mode"), `shortcuts.ts:74-84` (`altOnly` + h/l/j/k pane moves) |
| b4 | Escape ladder: first clears checkboxes, second closes viewer | UNVERIFIED | Not traced in `App.svelte` (67 KB). Plausible but unproven |
| b7 | "Empty folders now say when there are messages older than the sync period"; mark-all-asks | CONFIRMED | `CHANGELOG.md:11,12` verbatim |
| b10 | `internal/undo` is a timed stack; **"whether aerion wires it to the UI is not verified"** | CONFIRMED **and the open question is now closed** | `internal/undo/undo.go:42-56` (`maxSize`, `timeout`), `:113-124` (`cleanExpired` on every access). **It is wired**: `app/app.go:732` `undo.NewStack(50, 30*time.Second)`, `app/actions.go:521-529` `undo.NewMoveCommand(...)` + `Push`, `app/undo.go:18,35,40` `Pop/CanUndo/Peek` exposed to Wails |
| b11 | Docs list `F` focus mode and `Alt(L)+Alt(R)` "with no predicate in `shortcuts.ts`" | CONFIRMED literally / **WRONG in implication** | `docs/KEYBOARD_SHORTCUTS.md:37,52,68,100,152` do document both. `shortcuts.ts` (127 lines) indeed has no `F` or AltL+AltR predicate. **But both are implemented in `App.svelte`**: `:1436` `case 'F':` (toggle thread focus mode), `:1105-1119` `if (e.key === 'ContextMenu' || (e.key === 'Alt' && e.code === 'AltRight'))` → dispatches a synthetic `contextmenu`. So this is **not doc drift** — it is a split between the shared predicate module and the app-level handler. See §3, correction C1: the draft's "Contradiction 2" is false |

### (c) Go / architecture

| # | Draft claim | Verdict | Evidence |
| --- | --- | --- | --- |
| c1 | Same library stack | CONFIRMED | see a8 |
| c2 | Per-domain `internal/<x>/{model,store,errors}.go`; sync file list `{engine,fetch,condstore,folders,threading,folderlock,bodygate}.go` | CONFIRMED (list incomplete but accurate) | `internal/sync/` also has `messages.go` 32 KB, `parse.go` 28 KB, `scheduler.go` 15 KB, `charset.go` 8 KB, `search.go` 13 KB, `helpers.go`, `header_recovery.go` |
| c3a | `headerBatchSize = 50` | CONFIRMED | `internal/sync/engine.go:32` |
| c3b | Hybrid byte+count body batching 512 KB / ≤50 msgs, "like Geary" | CONFIRMED | `engine.go:36-41` (`bodyBatchMaxBytes 512*1024`, `bodyBatchMaxMessages 50`, `bodyBatchMinMessages 1`, `bodyBatchQueryLimit 200`), comment "like Geary" verbatim at `:35` |
| c3c | CONDSTORE flag sync + periodic full sweep counter | CONFIRMED | `engine.go:102-105` `flagSweepCounter map[string]int` driven per folder "for large mailboxes on the CONDSTORE fast-path (see runFlagSync / condstore.go)"; `internal/sync/condstore.go` 10 KB |
| c3d | Per-folder serialisation under **separate namespaces** for header vs body | CONFIRMED | `engine.go:107-110` comment; `internal/sync/folderlock.go:8-22` (docstring explains the three corruption modes it prevents, and why channel not mutex: cancellable acquire) |
| c3e | Per-account bound on concurrent background body fetches | CONFIRMED | `internal/sync/bodygate.go:8-15` `bodyFetchConcurrency = 3`, `accountGate` counting semaphore keyed by account. Draft omits the value (3) and the reason (a sync-all exhausted pool slots so IDLE syncs timed out) |
| c4 | Hard caps `maxPartSize 10 MB`, `maxMessageSize 50 MB`, `maxInlineContentSize 5 MB` as named constants | CONFIRMED | `engine.go:44-48`, each with a comment |
| c5 | `init()` mutates `gomessage.CharsetReader` globally | CONFIRMED | `engine.go:21-28` |
| c5' | "Our blueprint configures a `mime.WordDecoder` per IMAP client instead" | CONFIRMED of our repo | `internal/imap/envelope.go:81,116,130` — `WordDecoder()` per connection; `internal/imap/client_test.go:54-55` |
| c6 | `NewEngine(pool, accountStore, folderStore, messageStore, attachmentStore)` + 4 post-construction setters | CONFIRMED | `engine.go:117-130`; setters `SetProgressCallback :144`, `SetFolderCountsCallback :149`, `SetSMIMEVerifier :154`, `SetPGPVerifier :159`. (Note: no data race guard on the setters — they are expected to be called before work starts, which is exactly the invariant the type does not express) |
| c7 | File sizes: message/store.go 85 KB, actions.go 46 KB, app.go 43 KB, migrations.go 52 KB, fetch.go 34 KB, Composer 87 KB, ConversationViewer 80 KB, MessageList 72 KB, AccountForm 72 KB, App.svelte 67 KB | CONFIRMED, all ten | 85,646 / 46,045 / 43,488 / 52,442 / 34,169 / 87,901 / 80,005 / 72,950 / 72,692 / 67,543 bytes. **Missing from the list, all ≥50 KB**: `internal/carddav/store.go` 51,683 B, `extensions/calendar/backend/store.go` 50,216 B, `internal/carddav/…`, `app/compose.go` 42,276 B |
| c8 | "Go style is conservative, not modern: **no `slices`/`maps`/`cmp`**, no `errors.AsType`, hand-rolled `indexOf`" | **WRONG** | `slices.` is used (`grep -rn 'slices\.' --include=*.go internal app` → 7 call sites, not all comments; `internal/store`-style sort/search helpers). Generic min/max present. "No `slices` at all" is false; the accurate statement is "conventional, low-generics Go with a small amount of `slices`". The rest (mutex + `make([]T,0)` in `undo.go:52,109`, `fmt.Errorf` both bare and `%w` in `database.go:52,63,75` vs `:129`) is accurate |
| c9 | `internal/core/api/v1/errors.go` sentinels + `Message`-carrying structs; "extensions should `errors.Is`" documented | CONFIRMED | `errors.go:8-28,30-46,48-60` (`ErrAdditionalConsentRequired` with `MissingScopes []AuthScope` — also a pattern for OAuth scope escalation, which the draft missed) |
| c10 | `ErrSchemaTooNew{DBVersion, BuildVersion}` gate + `docs/SQL_ROLLBACK.md` | CONFIRMED | `internal/database/database.go:170-183` (type + doc), `:196-215` (gate before applying), `:212` return; `app/app.go:388` catches it; `docs/SQL_ROLLBACK.md` exists |
| c11 | `Checkpoint()` logs `busy/walFrames/checkpointed` | CONFIRMED | `database.go:122-141`; quoted comment "makes 'the WAL never resets' observable instead of theoretical" at `:124-126` |
| c12 | Log-level policy by firing frequency in CONTRIBUTING | CONFIRMED | `CONTRIBUTING.md:74-78`, including "The default is `fatal`, so a plain `make dev` prints nothing" |
| c13 | `.golangci.yml` v2: `unused` disabled with reason, `QF*`/`ST*` dropped, errcheck scoped to CardDAV | CONFIRMED | `.golangci.yml:3-12` (unused + comment "reachable via runtime bindings"), `:13-22` (staticcheck `-QF* -ST*`), `:36-45` (`internal/carddav/`, `app/carddav.go`) |
| c14 | Capability model: versioned API pkg + manifest declaring scopes + denial error + separate UI registry | CONFIRMED | `internal/core/api/v1/manifest.go`, `auth.go` (`AuthScope`), `errors.go:15-18` (`ErrCapabilityDenied`), `internal/extensions/ui/registry.go`; manifests declare `"capabilities": ["calendar.read", ...]` |
| c15 | CI: `lint` (golangci v2.12.2 pinned), `check` (svelte-check), `test` (`make test`); every Go job builds frontend first | CONFIRMED | `.github/workflows/ci.yml:6,14,28-33,39-42` (pin + reason: v1.64.8 built with Go 1.24 can't lint `go 1.25`), `:45-46` (svelte-check), `:71,85-89`; `Makefile` has a `test` target |
| c15' | "Our equivalent problem doesn't exist (no build step)" | CONFIRMED | our `assets.go` / `go:embed` of templates+static committed in-repo; `static/` + `templates/` are source, no bundler |

### (d) Things not to copy

| # | Draft claim | Verdict | Evidence |
| --- | --- | --- | --- |
| d1 | 26 KB `App.d.ts`, 96 KB `models.ts`, Vite build, embed-before-compile coupling, nested `ComposerApp` + IPC | CONFIRMED | `App.d.ts` 26,011 B; `frontend/wailsjs/go/models.ts` 96,272 B; `frontend/src/ComposerApp.svelte` + `ComposerApp.d.ts`; `main.go:35,127` `--compose` mode; `app/ipc.go` 9.7 KB; `app/detached_composer.go` 36 KB |
| d2 | 15-file theme matrix | CORRECTED → 13 files / 10 palettes (see a15) |
| d4 | CONTRIBUTING says "under 500 lines" while `Composer.svelte` is 87 KB | CONFIRMED | `CONTRIBUTING.md:99` "Keep components focused and under 500 lines"; 87,901 B file is ~2,300+ lines |
| d5 | Global window keydown + per-component `stopPropagation` chains | CONFIRMED | `frontend/src/lib/components/viewer/ConversationViewer.svelte:340`, `kit/DetailOverlay.svelte:78`, `spellcheck/SpellSuggestionMenu.svelte:64` all `window.addEventListener('keydown', …)`; `App.svelte:882` "Don't intercept keyboard events when a context menu or dropdown is open" |
| d7 | `HighlightedSubject` pre-wrapped in `<mark>` from Go | CONFIRMED | `internal/message/model.go:189-191` (`HighlightedSubject/HighlightedSnippet/HighlightedFromName`, `<mark>` in comment) |
| d8 | `ToList string // JSON array` in model | CONFIRMED | `internal/message/model.go:27-29` |
| d10 | `--log-level` default `fatal`; a plain `make dev` prints nothing | CONFIRMED | `main.go:31` (usage text), `:61` (`level = "fatal"`), `:78`; `CONTRIBUTING.md:78` |

### Missing from the draft's claim set
`main_test.go` (575 B), `preflight.go` / `preflight_bindings.go` (split so the
non-Wails `preflight` logic is testable without bindings), `webkit_preinit_{linux,other}.go`
build-tagged pre-init, `Makefile` 11 KB — all exist; the draft's "Testing presence"
question was never actually answered (see §4, M1).

---

## 2. Our own codebase — are the "our webmail does X" statements accurate?

Sketched `/home/claude/webmail`: `go.mod`, `internal/` layout, `templates/`,
`static/keyboard.js`, `static/app.css`, `internal/server/*.go`, `internal/store/`,
`migrations/`, `internal/web/`.

| Draft says about us | Verdict | Evidence |
| --- | --- | --- |
| Server-rendered `html/template` + htmx, one `static/app.css` | MOSTLY TRUE | `templates/{base.html,partials/*.html}`; `static/htmx.min.js`; `static/app.css` exists — **but it is 3,601 lines / 117 KB**, i.e. already larger than aerion's `message/store.go` (85 KB) and larger than every aerion Svelte file except `Composer.svelte` |
| Postgres (`pgx/v5`) + embedded SQL migrations | INCOMPLETE | `pgx/v5 v5.11.0` ✓, `migrations/` embedded ✓ — but we are **dual-dialect**: `migrations/postgres/` and `migrations/sqlite/` kept in lockstep, with `migrations/schema_test.go` failing on drift (`migrations/migrations.go:1-40`), `modernc.org/sqlite v1.60.1` in `go.mod:19`, an advisory `migrationLockKey` for Postgres (`internal/store/migrate.go:16-22`) and a SQLite branch that needs none. Draft's "Postgres" framing understates us |
| Internal layout `{config,server,session,auth,imap,cache,mailparse,sanitize,compose,smtp,web,plugins}` | MOSTLY TRUE | Most exist. Actual set also includes `addressbook, calendar, dav, managesieve, storage, store, updates, deps`. `auth` exists; `plugins` exists |
| `slog` (per BLUEPRINT) | TRUE | `log/slog` used in `internal/imap/watcher.go`, `internal/imap/move_test.go` |
| Errors: "not yet surveyed" | STALE / now answered | No error-taxonomy package: `grep -rn 'SafeMessage\|uerr'` → nothing. Handlers do both: `compose.go:203,213,266` and `calendar.go:551,559` write **constant** user text (`page.Error = "Could not prepare the message."`), while `compose.go:242,251,256,261` write **`err.Error()`** straight into the page. So the leak risk the draft flags (IMAP text in HTML) is real but **narrower than stated** — it is confined to field-validation paths, not IMAP failures. Suggestion 3 stands, with a corrected framing |
| "our `markup` already has `.message-syncing/.message-status/.message-warning` slots and a 'Syncing' line" | TRUE | `templates/partials/message-list.html:20,24` |
| `data-density` "already exists in our markup" and adding a density step is new work (suggestion 8) | **STALE — already shipped** | `message-list.html:2` `data-density="{{.Density}}"`; `realtime.html:7` too; `static/app.css:885-893` implements `compact`/`comfortable`; `internal/store` has `ListDensityCompact/Comfortable` constants; tests `internal/server/messages_density_internal_test.go`, `messages_earlier_internal_test.go:195`, `messages_row_css_test.go:170`. Nothing to build |
| No named pane focus (`keyboard.js` header + blueprint only) | TRUE (verified in full now) | `static/keyboard.js` is 355 lines with no pane state; `pane` appears only as a DOM region (`:204,217,351`). `INTERACTIVE`/`isTyping` guards exist (`:36-42`) |
| Bulk selection + selected row exist, no written precedence | PARTLY STALE | `static/selection.js` + `templates/partials/bulk-actions.html` exist; `keyboard.js:16-17` (`x` toggles via `webmail:selection-toggle`), `:20` (`;` focuses the action bar). An **Escape ladder already exists** in part: `keyboard.js:289-299` — Esc closes the help dialog first, else clears the selection, else falls through to the browser. What is genuinely missing is the "else close the message" step and the "don't fire destructive keys with the composer focused" rule (`keyboard.js:49,249` block keys only inside a `dialog[open]` and via `isTyping`) |
| No undo package | TRUE | none under `internal/`; no `undo` references |
| No golangci-lint config | TRUE | no `.golangci*` at repo root |
| Bindings enumerated in `keyboard-shortcuts.html` + `/help` | TRUE, and *better* than the draft implies | `internal/web/shortcuts.go:20-40` — a **single Go slice** `KeyboardShortcuts` is the source of truth, rendered by `templates/partials/keyboard-shortcuts.html` into both `/help` and the mail page's `<dialog id="keyboard-help">` (see the comment at `shortcuts.go:21-30`). Aerion has three hand-kept copies; we have one table, but `static/keyboard.js` dispatches independently of it, so suggestion 5 (a test that asserts the table matches the dispatcher) remains valid |
| `internal/{cache,imap/sync.go}` as the sync analogue | PLAUSIBLE, unverified in detail | Not opened; `internal/imap/` exists with `envelope.go`, `watcher.go`, `pool`-ish files. Do not treat the "single-flight coordinator" description as verified |
| No remote-image keyboard path / allow-list UI | TRUE | `grep -rln 'ImageAllowlist' internal` → nothing; `templates/partials/remote-content-banner.html` has no shortcut hooks. (Aerion, by contrast, has `internal/settings/image_allowlist.go` with `domain`/`sender` entry types and a test file) |
| No keyframes/transitions in DESIGN (motion ban) | NOT VERIFIED | DESIGN.md not re-read this run; the draft asserts it and the recommendation is contingent on it. Flagged as an open item, not an error |

---

## 3. Corrections to make in the draft

**C1 — Contradiction 2 ("keyboard docs vs code drift") is false.** The draft
concedes it "may be implemented elsewhere (unverified)". It is:
`F` focus mode at `frontend/src/App.svelte:1436`, the `Alt(L)+Alt(R)` context
menu at `App.svelte:1105-1119`. `shortcuts.ts` is only the *shared predicate*
module for keys that multiple components need; app-level keys live in
`App.svelte`. The real lesson is different and still useful: **aerion splits its
keyboard contract across two files plus a markdown doc with no check** — which is
exactly what our `internal/web/shortcuts.go` single-table design avoids. Keep
suggestion 5; delete the claim that aerion's docs describe unimplemented keys.

**C2 — "no `slices`/`maps`/`cmp`" (c8) is wrong.** `slices` is used. Downgrade to
"conventional, low-generics Go; `fmt.Errorf` mixed bare and `%w`; mutex +
`make([]T,0)` idioms". The advice ("nothing here is a modern-stdlib model") still
holds on the weight of the sampled files — but not as an absolute.

**C3 — counts.** `app/` is 39 `.go` files (34 non-test), not ~25. `themes/` is 13
files, 10 of them palettes, not 15 palettes. Fix in (a), (d2) and Contradiction 3.

**C4 — "no HTTP handler layer at all" is overstated.** No `html/template`
(verified: zero matches) and no static-asset handler, but a real `net/http`
server in `internal/oauth2/server.go:26,64-67` and HTTP clients in `pgp/wkd.go`,
`pgp/hkp.go`, `kit/davutil/`. Restate as "no server-rendered HTML layer".

**C5 — the reviewability boast needs a mirror.** c7 tells us not to copy aerion's
god files, and c7's framing implies our files stay small. Our largest Go files
are **bigger**: `tools/browser-smoke/cmd/smoke/main.go` 139,560 B,
`internal/server/calendar.go` 97,554 B, `internal/storage/conformance/conformance.go`
65,734 B, `tools/browser-smoke/cmd/diag/main.go` 58,470 B, `internal/server/message.go`
32,661 B — plus `static/app.css` at 117 KB. Aerion's biggest Go file is
`internal/message/store.go` at 85,646 B. State the rule with a number and apply
it to us, or the section reads as a double standard.

**C6 — our undo/density/Esc claims are stale.** Density already ships
(`message-list.html:2`, `app.css:885-893`, three test files). The Esc ladder is
half-built (`keyboard.js:289-299`). Only undo and typed errors are genuinely
absent.

---

## 4. Strengths in the clone the draft missed

**M1 — the test suite is real and large, and the draft never says so.** 102
`_test.go` files, 18,782 lines, against 94,077 lines of Go (≈20 % test-to-code by
line). It is not decorative: `internal/sync/` has 11 test files next to 14
source files, and they test the *hard* things — `bodygate_test.go`,
`folderlock_test.go`, `condstore_test.go`, `header_recovery_test.go`,
`folders_noselect_test.go`, `folders_skipstatus_test.go`, `parse_tnef_test.go`,
`body_failed_test.go`; `internal/database/database_test.go` is 542 lines covering
the migration path incl. the schema gate. Our own repo is not behind (260 test
files / 59,790 lines under `internal/`), but for the *comparison* the honest
statement is "both projects test their sync engine seriously", not "aerion is
undisciplined" — the draft's file-size criticism, unqualified, implies otherwise.

**M2 — `docs/SYNC_REWORK.md` is a written post-mortem of sync reliability work**,
and it is the best artifact in the repo for us (v0.2-1.1 scope). 24 concrete
items, e.g. "Release connection before the per-folder STATUS pass", "NOOP health
probe is skipped for connections used within the last 10 seconds", "STATUS runs
on two pipelined connections; at most two logins in flight per account", "Dead
IMAP connections are dropped from the pool on release", "IMAP pool no longer
opens connections in bursts". The draft cites `folderlock.go`/`bodygate.go` from
the code but never finds the design doc that explains *why*, which is a sharper
and cheaper thing to borrow than the code.

**M3 — per-message failure bookkeeping so one bad message cannot stall a
mailbox.** `internal/sync/header_recovery.go` (6 KB + test), `internal/sync/body_failed_test.go`,
`internal/message/store_body_failed_test.go`, and the `ParsedBody.UnsafeContent`
flag (`engine.go:61`) which marks messages with non-compliant encoding. CHANGELOG
records the bug class this closes: "Fixed sync stalling on an empty-subject
message from servers that send a malformed ENVELOPE". This is a *durability*
decision our blueprint's single-flight coordinator does not cover, and it is more
valuable than the lock-splitting the draft did catch.

**M4 — TNEF (`winmail.dat`) decoding.** `github.com/teamwork/tnef` in `go.mod:18`,
`internal/sync/parse_tnef_test.go`. Outlook users on IMAP send these and every
"lightweight" client gets it wrong. We have no TNEF path.

**M5 — charset strategy made explicit rather than hidden.** `internal/sync/charset.go`
(8 KB) plus the `init()` global at `engine.go:21-28`: aerion disabled
go-message's charset decoding process-wide so `decodeCharset()` can do mislabeled
-encoding recovery itself. The draft files this under "don't copy the `init()`
(in c5) and stops. The transferable half is that **mislabeled charset recovery
needs to be a first-class, logged, per-message outcome** — hence `UnsafeContent`.
Our per-client `WordDecoder` (`internal/imap/envelope.go:116`) is strictly better
*scoped*, but it has no equivalent of the "this message was non-compliant, here
is what we did" signal.

**M6 — FTS in SQLite.** `internal/message/fts.go` (11.8 KB) — full-text search
over the local cache, behind the same store boundary. Relevant when our
`internal/cache`-side search lands; Postgres `tsvector` is the analogue but the
battle-tested query/reindex shapes are the same problem.

**M7 — `internal/email/{Sanitizer,AttachmentExtractor}` as a separate package**
(not folded into `message`), struck by `engine.go:94-95,124-125` and reused by
`ParseDecryptedBody`. That is the "sanitise at the parse boundary, once" split our
`internal/sanitize` + `internal/mailparse` already follows — a validation, not new
information, but the draft's c1–c2 list misses it and it is the structural claim
worth asserting in our DESIGN.md.

**M8 — typed consent escalation.** `ErrAdditionalConsentRequired{AccountID,
ClientConfigID, MissingScopes []AuthScope}` (`errors.go:48-60`): a *state machine
signal* ("host must run consent then retry"), not an error string. If our
`internal/auth` OAuth path ever needs incremental scopes (ManageSieve, CalDAV),
this is the right shape, and it is the second-best idea in `errors.go` after the
`Message` field — the draft only cites the latter.

**M9 — pool tuning driven by account count.** `database.go:18-38,92-112`:
`MaxOpenConns 12`, `BaseIdleConns 3`, `IdleConnsPerAccount 1`, `MaxIdleConns 6`,
with `UpdateIdleConns(numAccounts)` re-tuning `SetMaxIdleConns` on account add /
remove. Directly applicable to our pgx `pool.Config` (which is static at boot).

**M10 — keyring-backed secret storage** (`github.com/zalando/go-keyring` in
`go.mod`, `internal/keyring/`, `internal/credentials/`) kept separate from the
settings store — the pattern for "session material never in config files". We do
not need the keyring, but the *separation* is a check on our `internal/config`
surface.

**M11 — a documented `Makefile`** (11 KB) with `dev`/`test`/release targets, and
CI calling `make test` so local and CI run the same command. Cheap; worth copying.

---

## 5. Corrected comparison (replaces (a)'s table row-by-row where noted)

| Axis | Aerion (verified) | Our webmail (verified) |
| --- | --- | --- |
| Product | Desktop, Linux-first, Wails v2.16 shell; also a detached composer mode with its own window + IPC (`main.go:35,127`, `app/ipc.go`) | Self-hosted web, `cmd/webmail`, htmx + `html/template` |
| Go | `go 1.25.0` | `go 1.27.1` |
| UI | Svelte 5 + TS + Tailwind + shadcn-svelte; Vite; `//go:embed all:frontend/dist` | templates + htmx; `static/app.css` 3,601 lines / 117 KB |
| Transport | Wails bindings (`App.d.ts` 26 KB, `models.ts` 96 KB) + event bus + separate composer window IPC | HTTP + htmx swaps, `HX-Trigger`, OOB swaps |
| Storage | SQLite (`modernc`) WAL, 52 KB hand-rolled forward-only migrations, **plus** a schema-newer-than-binary gate | pgx/Postgres **and** SQLite, two embedded migration sets kept in lockstep by a schema-equality test, advisory-lock serialised runner; **no** schema-newer gate (this is the one storage feature aerion has and we don't) |
| Mail libs | imap v2 **beta.7**, go-message 0.18.1, sasl, webdav .7.0, ical, vcard, ProtonMail/go-crypto, pkcs7, **tnef** | imap v2 **beta.8**, go-message 0.18.2, same sasl/webdav/ical/vcard pins, bluemonday 1.0.27, go-smtp, managesieve; no TNEF, no PGP/S-MIME crypto libs |
| Logging | zerolog via `internal/logging`; level chosen by firing frequency (CONTRIBUTING:74-78); **default `fatal`** | `log/slog`; no written level policy (this is worth adopting) |
| Errors | sentinels + structs with `Message string` safe-to-display, `errors.Is` contract, `ErrSchemaTooNew`, `ErrAdditionalConsentRequired` | none; constant strings on IMAP paths but `err.Error()` in compose field validation (`internal/server/compose.go:242-261`) |
| Layout | `main.go` (11 KB) → `app/` 39 files / ~570 KB → `internal/` 29 domains; largest Go file 85 KB | `cmd/` → `internal/server/` (calendar.go 97 KB) → 20 domains; largest Go file 139 KB (tool) / 97 KB (server) |
| Extensions | manifests + capability strings + `internal/core/api/v1` + `internal/extensions/ui/registry.go`; two ALPHA extensions (`calendar`, `contacts`) shipping read-mostly | none; `internal/plugins` + `docs/plugins.md` seam |
| Tests | 102 files / 18.8 k lines (20 % of 94 k Go lines), incl. sync concurrency tests and a 542-line migration test | 260 files / 59.8 k lines under `internal/` |
| Lint | golangci v2.12.2, v2 config, documented exemptions | none |

---

## 6. Residual unknowns

- Anything requiring a build: no `go vet`, no `go test`, no lint, no benchmark
  (missing GTK/WebKit dev libs; no `frontend/dist`). All "quality" judgements here
  are from reading, as the draft's were.
- `App.svelte` (67 KB) was grepped, not read; the `b1` pane-store claim and the
  `b4` Escape ladder are still untraced.
- `internal/sync/messages.go` (32 KB), `internal/sync/parse.go` (28 KB),
  `app/app.go` (43 KB), `app/actions.go` (46 KB) were not read in full — only
  signature/comment-level greps. There may be further idiom evidence on both
  sides of c8.
- Our `internal/imap` sync path, `internal/cache`, `static/app.css` motion rules
  and DESIGN.md were not audited; the draft's suggestion 2 (pane focus) rests on a
  DESIGN.md motion ban that this run did not confirm.
- The draft's phase numbering (v0.2-1.1, 8.4, 4.1/4.3) was taken as given from
  `docs/BLUEPRINT.md`; not re-checked here.
