# Aerion lessons — reconciled report

**Status:** final report (reconciled against two verification passes)
**Scope:** what to borrow from [hkdb/aerion](https://github.com/hkdb/aerion) into this
webmail, what not to, and the tickets it produces (`.scratch/aerion-lessons/issues/`,
indexed in [`spec.md`](spec.md)).

## Provenance and confidence

| Input | What it is | Standing |
| --- | --- | --- |
| [`../aerion-analysis.md`](../aerion-analysis.md) | First draft, written with **no shell** (HTTP reads of `main` only) | Superseded where corrected below. Kept as evidence, not edited. |
| [`../aerion-ui-verification.md`](../aerion-ui-verification.md) | Claim-by-claim verification of the draft's UI/UX half against a full clone | Authoritative for UI/UX |
| [`../aerion-go-verification.md`](../aerion-go-verification.md) | Claim-by-claim verification of the draft's Go/architecture half, plus a verification of the draft's claims *about our own repo* | Authoritative for Go/architecture and for "what we already have" |

Both verification passes read the same upstream commit:
`git clone --depth 1 https://github.com/hkdb/aerion` at
`/tmp/aerion` (UI pass) and `/tmp/aerion-go` (Go pass), **HEAD `7f50a62`**
(`7f50a6260905c31099033bdaad01d1e74456d895`, 2026-11-03) — the same tree the draft
cited, so the two evidence lines are comparable.

**The clones are under `/tmp` and may not survive this session.** Every `file:line`
below is a citation into a tree that may already be gone; treat it as evidence for a
claim, not as a path a reader can open today. Nothing in aerion was built, run, linted
or benchmarked: a fresh clone cannot typecheck in this VM (no `libgtk-3-dev` /
`libwebkit2gtk-4.1-dev`, and `main.go:29`'s `//go:embed all:frontend/dist` has no
`dist`). Aerion size figures are `stat` bytes; aerion line counts are `wc -l`. Our own
figures were re-read in this working tree and are reproducible.

Where the three documents disagree, **this report is the reconciliation**; §e records
each correction and what was wrong with the original wording.

---

## (a) Verified overview

Replaces the draft's table row-by-row where noted. "Verified" = read in the working
tree; nothing was executed on either side.

| Axis | Aerion | Our webmail |
| --- | --- | --- |
| Product | Desktop mail client, Linux-first, Wails v2.16 shell (`go.mod:20`), plus a detached-composer mode with its own window and IPC (`main.go:35,127`, `app/ipc.go`) | Self-hosted web client, `cmd/webmail`, htmx + `html/template` |
| Go | `go 1.25.0` (`go.mod:3`) | `go 1.27.1` (`go.mod:3`) |
| UI | Svelte 5 (runes) + TypeScript + Tailwind + shadcn-svelte-style vendored components, bundled by Vite; served from `//go:embed all:frontend/dist` (`main.go:29`) | Server-rendered templates + htmx; one `static/app.css` (3,601 lines / 117 KB) |
| Transport | Wails generated bindings (`frontend/wailsjs/go/app/App.d.ts` 26,011 B; `models.ts` 96,272 B) + event bus + composer IPC | HTTP + htmx swaps, `HX-Trigger`, OOB swaps |
| Storage | SQLite (`modernc`, WAL — `internal/database/database.go:60`), 52,442 B of hand-rolled forward-only migrations, **plus a schema-newer-than-binary gate** | pgx/Postgres **and** SQLite; two embedded migration sets kept in lockstep by a schema-equality test, advisory-lock serialised runner (`internal/store/migrate.go:16-22`); **no** schema-newer gate |
| Mail libs | go-imap/v2 beta.7, go-message 0.18.1, go-sasl, go-webdav 0.7.0, go-ical, go-vcard, ProtonMail/go-crypto, pkcs7, **tnef** | go-imap/v2 beta.8, go-message 0.18.2, same sasl/webdav/ical/vcard pins, bluemonday 1.0.27, go-smtp, managesieve; no TNEF, no PGP/S-MIME crypto |
| Logging | zerolog (`internal/logging`); level chosen by firing frequency (`CONTRIBUTING.md:74-78`); **default `fatal`** (`main.go:61`) | `log/slog`; no written level policy |
| Errors | Sentinels + structs carrying `Message string // safe to display`; `errors.Is` contract (`internal/core/api/v1/errors.go:8-60`); `ErrSchemaTooNew`, `ErrAdditionalConsentRequired` | None; constant user text on IMAP paths, `err.Error()` in compose field validation (`internal/server/compose.go:242-261`) |
| Backend layout | `main.go` → `app/` **39 `.go` files (34 non-test)**, ~570 KB → `internal/` 29 domains | `cmd/` → `internal/server/` → 20 domains |
| Extensions | Manifests + capability strings + `internal/core/api/v1` + `internal/extensions/ui/registry.go`; two ALPHA extensions (calendar, contacts) | None; `internal/plugins` + `docs/plugins.md` seam (phase 8.4) |
| Tests | 102 `_test.go` files, 18,782 lines against 94,077 Go lines (≈20 %), including sync concurrency tests (`bodygate_test.go`, `folderlock_test.go`, `condstore_test.go`) and a 542-line migration test | 260 test files / 59,790 lines under `internal/` |
| Lint | golangci-lint v2.12.2, v2 config, exemptions each with a reason (`CONTRIBUTING.md:99` vs the file sizes below) | none (no `.golangci*` at repo root) |
| Theming | **11 palettes in 13 files** under `frontend/src/themes/` (`_defaults.css`, `_utilities.css` + 11 palette files, registry `themes.css:14-24`), HSL custom properties consumed as `hsl(var(--…))` | one sheet, token-guarded by tests |
| Framework | Wails v2 (`go.mod:20`), `//go:embed all:frontend/dist` | stdlib `net/http` mux, embedded `templates/` + `static/` |

**Structural headline, corrected:** aerion has **no server-rendered HTML layer** — zero
`html/template` in the tree, all markup is `.svelte`. It does have `net/http` servers
(`internal/oauth2/server.go:26,64-67`) and HTTP clients (`internal/pgp/wkd.go`,
`internal/pgp/hkp.go`, `internal/kit/davutil/`). So **none of its UI code is
copyable**; what transfers is the interaction model, the primitive-with-a-contract
discipline, and a set of Go/ops decisions.

**God files exist on both sides** — state the rule with numbers, or the comparison is a
double standard:

| Aerion | Ours |
| --- | --- |
| `composer/Composer.svelte` **2,340 lines** (87,901 B); `list/MessageList.svelte` 1,927; `viewer/ConversationViewer.svelte` 1,872; `App.svelte` 1,803 | `tools/browser-smoke/cmd/smoke/main.go` **139,560 B**; `internal/server/calendar.go` **97,554 B**; `internal/storage/conformance/conformance.go` 65,734 B; `static/app.css` **117 KB / 3,601 lines** |
| `internal/message/store.go` 85,646 B (largest Go file) | largest non-tool Go file 97,554 B — **we are bigger** |

---

## (b) Verified UI/UX lessons

Every row is verified in `/tmp/aerion` (HEAD `7f50a62`). The aerion reference is given
as a path:line from `aerion-ui-verification.md`'s evidence columns; our current state
as a path:line in this repo.

| # | Lesson | Aerion evidence | Our state | Borrow? |
| --- | --- | --- | --- | --- |
| U1 | **Named pane focus** is a state variable, not DOM focus: `FocusablePane = 'sidebar' \| 'messageList' \| 'viewer'`, `Alt+H/L` cycles, the focused pane takes DOM focus *and* flashes | `lib/stores/keyboard.svelte.ts:7-9,24,30,50-60`; `lib/keyboard/shortcuts.ts:87-92`; `app.css:73-84` (`@keyframes pane-focus-flash`); `kit/ListPane.svelte:253-257` | no pane state at all: `static/keyboard.js` (355 lines) has no `pane` variable; `pane` appears only as a DOM region (`:204,217,351`) | Partly. The *state* is the valuable half; the indicator must be a focus ring, because `DESIGN.md:315-318` bans `transition` and `@keyframes` outright. Not ticketed — it needs an ADR before code. |
| U2 | **Selection and open are separate verbs with no fallback**: `onSelect` is focus-only, `onActivate` absent ⇒ Enter is a deliberate no-op | `kit/ListPane.svelte:41-58` (docstring: "do NOT load detail", "intentionally no fallback"), enforced `:226-232` | our behaviour already matches (`j`/`k` move, `o`/Enter open — `keyboard.js:252-261`), but the rule is implicit | Yes, as a **written contract** — folded into ticket 02 (precedence) and ticket 01 (ladder). |
| U3 | **A written action-target hierarchy**: actions apply to checked rows, else the keyboard-focused row; the *viewed* message is deliberately independent | `docs/KEYBOARD_SHORTCUTS.md` → "Message Actions Hierarchy"; code `App.svelte:1052-1075` (`Ctrl+U`), `:1447-1470` (`d`/Backspace/Delete) | bulk selection exists (`static/selection.js`, `templates/partials/bulk-actions.html`, `keyboard.js:16-17,280-285`); the precedence is nowhere written | Yes — **ticket 02**. |
| U4 | **An Escape ladder** with a defined order | `App.svelte:1268-1296` — five rungs: focus mode off → responsive viewer overlay → responsive sidebar overlay → clear checkboxes → close conversation (the draft's "two rungs" was wrong) | **half-exists**: `keyboard.js:286-299` closes the help dialog, else clears the selection, else falls through. Missing: the "close the open message" rung | Yes — **ticket 01**. |
| U5 | **Range-extend checks both ends** and the primitive **swallows the key even with no handler**, so it cannot bubble into another region's delete | `kit/ListPane.svelte:158-188`, `:236-250` (comment: "Always swallow the key … even when no callback is wired") | no range-extend selection; our single global handler relies on `isTyping()` (`keyboard.js:37-42`) and a `dialog[open]` early return (`:249`) | The *defensive swallowing* idea belongs to ticket 06 (dialog guard), not to a range-select feature. |
| U6 | **Refuse to fire dangerous globals while composing.** The intent is right; aerion's own implementation is coarser than its doc claims | `App.svelte:919-927` returns for **every** key while the composer overlay is open | we block keys only inside a text field (`isTyping`) and inside an open dialog; `d`/`f`/`s` still fire with the composer open on another element | Yes — **ticket 01** (destructive-key guard). |
| U7 | **Responsive three-pane → one-pane with overlay + scrim + back affordance** | `lib/stores/layout.svelte.ts` (`getLayoutMode()` narrow ≤767 / medium ≤1024 / wide, `getResponsiveView()`); `kit/PaneLayout.svelte:1-45`; `kit/DetailPane.svelte:13,51,58-61` (`translateX` overlays + click-scrim) | narrow viewport **stacks** the panes: `static/app.css:637-645` (grid) and the 48rem query at `:1998-2012` sets `grid-template-columns: minmax(0, 1fr)`. There is no `position: fixed` overlay for the mail panes and no scrim (`app.css:1450` is a scrim comment for one dialog; `:2313` the single `position: fixed`) | **The most transferable idea in the repo** and CSS-only, so it survives htmx. Needs investigation before a spec — **ticket 07** (research). |
| U8 | **A dialog/menu suppression layer** distinct from `stopPropagation`: a counter of open dialogs gates background reloads *and* key handling | `lib/stores/dialogGuard.ts`; `App.svelte:897`, `:889` (`[role="menu"]` portal check on every keystroke) | `isTyping()` only (`keyboard.js:37-42`), plus a single `helpDialog()` early return (`:245-250`) | Yes — **ticket 06**. |
| U9 | **Toasts carry actions**, and undo is the main one — undo is a *toast-with-undo*, not a modal | `viewer/ConversationViewer.svelte:7,254,806,822-827,869-873,893,901,963-975`; also `sidebar/FolderTreeItem.svelte:108-120` | no toast surface at all (no `toast` in `templates/`, `static/*.js`, `static/app.css`); destructive actions are plain form posts | Yes — **ticket 05**. |
| U10 | **Undo is scoped by count *and* time**: `undo.NewStack(50, 30*time.Second)`, expiring on access | `internal/undo/undo.go:42-56,113-124`; wired at `app/app.go:732`, `app/actions.go:521-529`, `app/undo.go:18,35,40` | no `internal/undo` (directory absent; no undo references in `internal/`) | Yes — the parameters are the borrowable part: **ticket 05** starts at 50 / 30 s. |
| U11 | **Density is a parameter with four steps** (`micro`/`compact`/`standard`/`large`), not a stylesheet fork | `kit/ListPane.svelte:19,36`; `kit/ListRow.svelte:14-32` (`PADDING` map); driven by `MessageList.svelte:1703,1773,1851` | **already shipped**: `templates/partials/message-list.html:2` `data-density="{{.Density}}"`, `static/app.css:885-893`, `internal/store` density constants, tests `messages_density_internal_test.go`, `messages_earlier_internal_test.go:195`, `messages_row_css_test.go:170` | **No ticket** — nothing to build. Recorded here so it is not re-opened. |
| U12 | **Honest partial-data messaging**: say the scope ("older than the sync period") instead of "no messages"; scope prompt for bulk actions when out-of-window mail exists | `list/MessageList.svelte:1829` (comment citing issue #458); `sidebar/MarkAllScopeDialog.svelte:1-40` (three-way scope prompt with a count) | `.message-syncing` / `.message-status` / `.message-warning` slots exist (`templates/partials/message-list.html:20,24`) and the "earlier messages" line ships (`messages_earlier_internal_test.go`) | No ticket; the discipline is already ours. If a gap appears it belongs to a mail-surface ticket, not this set. |
| U13 | **Accessibility shape**: rows are `role="option"` **non-focusable** divs so DOM focus stays on the `role="listbox"` container, with documented `svelte-ignore` deviations rather than silent lint suppression | `kit/ListRow.svelte:4-8,39-41`; `kit/SidebarFrame.svelte:64-66` | our rows are table rows with a `.selected` class and a focusable link (`keyboard.js:52-70`) | Not ticketed; a11y correctness belongs to the existing mail-surface work, not to a borrowed lesson. |
| U14 | **Empty/loading/footer slots are part of a primitive's contract** | `kit/ListPane.svelte:37-47` (`empty`, `loading`, `loadingSnippet`, `footer`) | our partials encode the same states ad hoc | No ticket (no primitive layer to put them on in an htmx app). |

Cross-cutting verification result on the UI side: of the draft's UI/UX claims, **~15
confirmed, 4 corrected** (theme count, ladder depth, composer-guard scope, theme-matrix
size), **1 wrong** (the "docs have drifted" claim — see §e), **1 open question closed**
(undo *is* wired to the UI). The single claim that would have sent a ticket the wrong
way is the drift claim; the single biggest idea the draft missed is U7.

---

## (c) Verified Go / architecture lessons

### Aerion agrees with us (independent convergence — keep doing it)

| # | Lesson | Aerion evidence | Ours |
| --- | --- | --- | --- |
| G1 | Same library family | `go.mod:9-13` (imap v2 beta.7, go-message 0.18.1, sasl, webdav 0.7.0, ical, vcard) | `go.mod:6-12` (beta.8, 0.18.2, same pins) — mild evidence we picked correctly |
| G2 | Same per-domain package shape (`model.go` / `store.go` / `errors.go`) | `internal/{account,folder,message,sync}/…` | `internal/{cache,imap,store,mailparse}/…` |
| G3 | Batched header fetch and hybrid byte+count body batching | `internal/sync/engine.go:32` (`headerBatchSize = 50`), `:36-41` (512 KB / ≤50 messages, "like Geary"), `:44-48` (10 MB / 50 MB / 5 MB caps as named constants) | our blueprint's phase-3 batching and 4.1/4.3 caps — same instinct, same numbers class |
| G4 | Per-folder serialisation split into two namespaces so a body download never queues a header sync, plus a per-account body-fetch gate of 3 | `internal/sync/folderlock.go:8-22`, `internal/sync/bodygate.go:8-15`, `engine.go:107-110` | our single-flight coordinator does **not** draw this distinction; the sharper design is a blueprint amendment, not a ticket here |
| G5 | Sanitise at the parse boundary, in its own package, reused by the decrypt path | `internal/email/{Sanitizer,AttachmentExtractor}`, wired at `engine.go:94-95,124-125` | `internal/sanitize` + `internal/mailparse` already follow this split |

### Genuinely worth borrowing (Go / ops)

| # | Lesson | Aerion evidence | Why it matters to us | Ticket |
| --- | --- | --- | --- | --- |
| G6 | **A user-facing error field on typed errors.** Sentinels *and* structs carrying `Message string // safe to display`, with a documented `errors.Is` contract; extensions are told to match on identity, not text | `internal/core/api/v1/errors.go:8-28` (sentinels), `:30-46` (`ErrConflict{ContactID, Message}`), `:48-60` (`ErrAdditionalConsentRequired{…, MissingScopes []AuthScope}`) | we render errors into templates, and `internal/server/compose.go:242,251,256,261` (also `:271`) write `err.Error()` straight into the page. The fix is a type that separates *operator detail* from *safe-to-display text* | **04** |
| G7 | **A schema-newer-than-binary gate.** `ErrSchemaTooNew{DBVersion, BuildVersion}` makes `Migrate()` fail loudly when the DB was written by a newer build, with `docs/SQL_ROLLBACK.md` to explain the recovery | `internal/database/database.go:170-183` (type + doc), `:196-215` (gate before applying, `:212` returns), caught at `app/app.go:388` | our runner applies every migration whose version is not yet recorded (`internal/store/migrate.go:178`) and has no upper bound: an older binary against a newer `schema_migrations` silently runs on a schema it does not understand. Postgres equivalent: record the applied high-water mark and refuse to boot below it. Same "fail fast with an actionable error" rule as config validation | **09** |
| G8 | **Log the thing that silently degrades.** The WAL checkpoint logs `busy/walFrames/checkpointed` so "the WAL never resets" is observable instead of theoretical | `internal/database/database.go:122-141` (comment at `:124-126`) | apply to the pgx pool, cache validity, and the sync coordinator | **11** (with G9) |
| G9 | **A written log-level policy by firing frequency**: `info` = one line per decision/outcome; `debug` = per-message, per-command, per-batch, per-timer; `warn`/`error` = carried on / broke | `CONTRIBUTING.md:74-78` — including "The default is `fatal`, so a plain `make dev` prints nothing" (`main.go:61`), which is the part *not* to copy | we have `slog` and no policy. The rule is better than "don't log too much" and it is a review criterion | **11** |
| G10 | **Pool tuning driven by account count**: `MaxOpenConns 12`, `BaseIdleConns 3`, `IdleConnsPerAccount 1`, `MaxIdleConns 6`, with `UpdateIdleConns(numAccounts)` re-tuning on account add/remove | `internal/database/database.go:18-38,92-112` | our `pgxpool` config is static at boot (`internal/store/store.go:25-46`); the account count is known and changes rarely, so the idle pool can follow it | **11** |
| G11 | **Per-message failure bookkeeping so one bad message cannot stall a mailbox** — a recovery path for a malformed header, a `body_failed` marker, and an `UnsafeContent` flag for non-compliant encodings | `internal/sync/header_recovery.go` (+ test), `body_failed_test.go`, `internal/message/store_body_failed_test.go`, `engine.go:61`; the bug class is in `CHANGELOG.md` ("sync stalling on an empty-subject message … malformed ENVELOPE") | our cache has no per-message failure record: a parse error either aborts the pass or is swallowed. This is the *durability* decision the blueprint's coordinator does not cover, and it is more valuable than the lock-splitting the draft caught | **08** (research) |
| G12 | **TNEF (`winmail.dat`) decoding** | `github.com/teamwork/tnef` (`go.mod:18`), `internal/sync/parse_tnef_test.go` | Outlook-on-IMAP senders produce these constantly; we have no TNEF path in `internal/mailparse/` | **considered — declined by maintainer, no ticket** |
| G13 | **Charset recovery as a first-class, logged per-message outcome** rather than a silent best-effort | `internal/sync/charset.go` (8 KB), the outcome surfaced via `ParsedBody.UnsafeContent` (`engine.go:61`), enabled by the process-global `init()` at `engine.go:21-28` | our per-client `WordDecoder` (`internal/imap/envelope.go:81,116,130`) is better *scoped* but has no "this message was non-compliant, here is what I did" signal. Same theme as G11 → folded into **08** | 08 |
| G14 | **Documented lint exemptions**: every exclusion carries its reason and its path scope | `.golangci.yml:3-12` (`unused` disabled — "reachable via runtime bindings"), `:13-22` (`QF*`/`ST*` dropped for a behaviour-equivalent v2 upgrade), `:36-45` (errcheck scoped to the CardDAV interop paths) | we have no golangci config; when we add one, copy the *pattern*, not the exclusions | not ticketed (no config exists to amend — a decision for later) |
| G15 | **Capability-grant shape for the phase-8.4 hook bus**: versioned API package, manifest declaring required scopes, typed denial error, separate UI-slot registry | `internal/core/api/v1/{manifest,auth,errors,ui}.go`, `ErrCapabilityDenied` (`errors.go:15-18`), `internal/extensions/ui/registry.go` | a concrete answer to "typed hook bus + UI slots" that is cheaper than inventing one. Design note only, for `docs/plugins.md` when 8.4 opens | not ticketed (out of scope for this effort) |
| G16 | **CI split by job, with the real prerequisite documented**, and `make test` as the one command local and CI share | `.github/workflows/ci.yml:6,14,28-33,45-46,71,85-89`; `Makefile` (11 KB) | our equivalent embed-before-compile problem does not exist (templates and `static/` are committed source, `assets.go`), which is a structural advantage worth stating in `DESIGN.md` rather than leaving implicit | not ticketed |

### Where we are ahead — do not regress

| # | Our position | Evidence |
| --- | --- | --- |
| G17 | **No `init()` mutation of a library global.** Aerion disables go-message charset decoding for the whole process (`engine.go:21-28`) | we configure a `mime.WordDecoder` per IMAP client: `internal/imap/envelope.go:81,116,130`, `internal/imap/client_test.go:54-55` |
| G18 | **No post-construction setters.** `NewEngine(5 stores)` + four `Set*` mutators means the valid states of `Engine` are not expressible in the type | `engine.go:117-130,144,149,154,159` vs our constructor-injected stores |
| G19 | **One shortcut table, not three.** `internal/web/shortcuts.go:20-46` is a single Go slice rendered by `templates/partials/keyboard-shortcuts.html` into both `/help` and the mail page's help dialog | the *dispatch* side is still independent (`static/keyboard.js`), which is what **03** tests |
| G20 | **No HTML built in Go for highlighting.** AEerion's `ConversationSearchResult.HighlightedSubject` arrives pre-wrapped in `<mark>` | `internal/message/model.go:189-191` vs our `MarkMatches` + `html/template` escaping |
| G21 | **Typed columns, not JSON-in-strings**: `ToList string // JSON array` | `internal/message/model.go:27-29` vs our `jsonb` envelope columns |
| G22 | **Modern Go (1.27)**: `slices`/`maps`/`cmp`, `errors.AsType`, `t.Cleanup`/`t.Context`, `wg.Go`. Aerion is **conventional, low-generics Go** — `slices` *is* used (7 call sites), mutex + `make([]T,0)` idioms (`undo.go:52,109`), `fmt.Errorf` both bare and `%w` (`database.go:52,63,75` vs `:129`), hand-rolled index loops | direct read of the sampled files. Nothing in aerion is a modern-stdlib model to copy |

---

## (d) Things not to copy

1. **The Svelte SPA + generated-bindings architecture.** 26 KB of `App.d.ts`, 96 KB of
   `models.ts`, a Vite/Tailwind/postcss build, embed-before-compile coupling, a second
   nested app (`ComposerApp.svelte` + `ComposerApp.d.ts`) with its own HTML entry and an
   IPC channel (`main.go:35,127`, `app/ipc.go`, `app/detached_composer.go`). Our htmx
   templates keep the server as the single source of truth for markup *and* behaviour.
2. **Tailwind + shadcn-style vendored primitives + `hsl(var(--x))` plumbing with an
   11-palette / 13-file theme matrix.** The registry (`themes.css:14-24`), `_defaults.css`
   base and per-family overrides are a real mechanism, but our one sheet, two palettes
   and token-guarded tests get the same range with the rule that a style cannot be
   composed ad hoc in a component. If a theme is ever added here, it is a second palette
   block in `app.css` under the existing adversarial tests, not a parallel sheet.
3. **`init()`-time mutation of a third-party package global** (G17).
4. **God files.** Theirs: `Composer.svelte` 2,340 lines, `MessageList.svelte` 1,927,
   `ConversationViewer.svelte` 1,872, `App.svelte` 1,803, `internal/message/store.go`
   85 KB — against a written rule of "under 500 lines" (`CONTRIBUTING.md:99`). Ours are
   comparable or worse (`internal/server/calendar.go` 97 KB, `static/app.css` 117 KB,
   the smoke tool's `main.go` 139 KB). **The lesson is the check, not the aspiration:**
   a size rule without a gate is decoration on both sides.
5. **Global window keydown + per-component `stopPropagation` chains.** Three separate
   `window.addEventListener('keydown', …)` sites plus a `[role="menu"]` DOM query on
   *every* keystroke (`App.svelte:889`) and a shipped TEMP debug logger that logs every
   `j/k/d/Delete` at `error` level (`App.svelte:870-880`, comment "keypress-gate audit —
   remove in the fix commit"). Our rule — **every shortcut activates an existing
   htmx-enabled control**, so the markup stays authoritative — is the better route.
   Adopt pane/state scoping (U1, U8), never interception as the primary mechanism.
6. **Per-theme CSS duplication** (`.dark mark` overrides in `_utilities.css`, token sets
   restated per family).
7. **Backend-built HTML strings for highlighting** (G20).
8. **JSON-encoded arrays in string columns** (G21).
9. **Desktop-only machinery:** single-instance lock and activation IPC, detached
   composer windows, `AttachConsole`, WebKitGTK pre-init ordering
   (`main.go` + `webkit_preinit_{linux,other}.go`), Flatpak manifests, portal/D-Bus
   notifications. Not applicable to a web client.
10. **`--log-level` defaulting to `fatal`** (`main.go:61`; a plain `make dev` prints
    nothing). Ours should default to `info` — the level *policy* (G9) is what we borrow,
    not the level.
11. **"Lightweight" as evidence of a small surface.** The README leads with resource
    efficiency; the tree carries 11 palettes, a 590 KB `node-sources.json`, a 249 KB
    `package-lock.json`, and an ALPHA extension system. Not a defect — just do not
    infer scope from the positioning.
12. **An "in-app shortcut help card" built separately from the doc.** Aerion has no
    in-app shortcut help at all (only `WhatsNewDialog` / `TermsDialog`), so the draft's
    "three hand-kept copies" was one copy more than reality. What we should copy is the
    *test*, not the artifact — see §e / ticket 03.

---

## (e) Corrected-claim appendix

What the draft got wrong, and the corrected version. This is the audit trail; §a–d
already use the corrected text.

| # | Draft said | Verdict | Corrected |
| --- | --- | --- | --- |
| C1 | "Theming is **15** palette files" | **Wrong** | **11 palettes in 13 files**: `_defaults.css`, `_utilities.css` and 11 palette files under `frontend/src/themes/`, registry at `themes.css:14-24`. The "15" appeared three times (a-table, c-summary, d2) and once in the draft's Contradiction 3. |
| C2 | "Their help card, `docs/KEYBOARD_SHORTCUTS.md` and the implementation are three hand-kept copies and **have visibly drifted**" — cited `F` "focus mode" and `Alt(L)+Alt(R)` as unimplemented | **Wrong as stated** | Both examples **are implemented** (`App.svelte:1430-1455`, `:1105-1111`), and the doc describes them accurately. There is also **no in-app help card**: one copy fewer than claimed. The real defect is architectural: `shortcuts.ts` is advertised as the single source of truth (`docs/EXTENSIONS.md:1511`, `shortcuts.ts:1-7`) yet **~14 bindings live inline in `App.svelte`** as raw `switch (e.key)` cases (`:939` onward, `:1413` onward); only list/sidebar/pane-nav predicates are shared. **The surviving lesson for us:** a coverage test — every key handled in `static/keyboard.js` has a row in `internal/web/shortcuts.go`'s table and vice versa (**ticket 03**), not a doc-drift test. |
| C3 | "`app/` (Wails-bound façade, **~25 files**)" | **Wrong count** | **39 `.go` files, 34 non-test**, ~570 KB: `app/app.go` 43,488 B, `app/actions.go` 46,045 B, `app/compose.go` 42,276 B, `app/detached_composer.go` 36 KB, `app/background.go` 34 KB, `app/draft.go` 29 KB, `app/attachment.go` 26 KB. |
| C4 | "aerion … has **no HTTP handler, template, or static-asset layer at all**" | **Overstated** | Zero `html/template` and no static-asset handler, but real HTTP servers and clients: `internal/oauth2/server.go:26,64-67` (`http.Server` with `/callback` and `/`), `internal/pgp/wkd.go`, `internal/pgp/hkp.go`, `internal/kit/davutil/`. Correct claim: **"no server-rendered HTML layer"**. |
| C5 | "Go style is conservative, not modern: **no `slices`/`maps`/`cmp`**" | **Wrong** | `slices` **is** used (7 call sites under `internal/` + `app/`), and generic min/max are present. Correct statement: **conventional, low-generics Go with a small amount of `slices`**; `fmt.Errorf` mixed bare and `%w`; mutex + `make([]T,0)` idioms. The advice ("nothing here is a modern-stdlib model") still holds — but not as an absolute. |
| C6 | Escape ladder: "first `Esc` clears checkboxes, second closes the viewer" | **Understated** | Five rungs: focus mode off → responsive viewer overlay → responsive sidebar overlay → clear checkboxes → close conversation (`App.svelte:1268-1296`). Two rungs is the depth *after* the overlays are gone. |
| C7 | "While composing, `Ctrl+R`/`Ctrl+Shift+R`/`Ctrl+F` are blocked; **everything else keeps working**" | **Wrong about the code** | The guard returns for **every** key while the composer overlay is open (`App.svelte:919-927`); the doc's "other global shortcuts continue to work" is wrong about its own implementation. Borrow the intent (block reply chords), not the claim. |
| C8 | "`internal/undo` … **whether aerion wires it to the UI is not verified**" | **Open question closed** | It is wired, as a **toast action**: `undo.NewStack(50, 30*time.Second)` (`app/app.go:732`), `undo.NewMoveCommand` (`app/actions.go:521-529`), exposed via `app/undo.go:18,35,40`, and the toast `handleUndo` at `viewer/ConversationViewer.svelte:7,806,822-827,869-873,893,901,963-975`. Undo is a toast-with-undo, not a modal. |
| C9 | "our repo: **density step** (`data-density`) is new work" | **Stale** | Already shipped: `templates/partials/message-list.html:2`, `realtime.html:7`, `static/app.css:885-893` (`compact`/`comfortable`), `internal/store` density constants, tests `messages_density_internal_test.go`, `messages_earlier_internal_test.go:195`, `messages_row_css_test.go:170`. **No ticket.** |
| C10 | "our repo: **no Escape ladder**" | **Stale** | Half-exists at `static/keyboard.js:286-299` (help dialog → clear selection → browser default). Missing only the "close the open message" rung — **extend, don't build** (ticket 01). |
| C11 | "our repo: **no undo**" | **Confirmed, and genuinely absent** | No `internal/undo`, no undo references in `internal/`. **The one "we don't have it" claim that survives** (ticket 05). |
| C12 | "`~4.5 years of changelog in 10 months`" | **Nonsense** | ~10 months of changelog in 10 months: v0.1.0 2026-01-16 (`CHANGELOG.md:696`) → v0.3.6 2026-11-03 (`CHANGELOG.md:3`). |
| C13 | The reviewability boast: "our files stay reviewable, don't copy their god files" | **Needs a mirror** | Our largest files are **bigger**: `tools/browser-smoke/cmd/smoke/main.go` 139,560 B, `internal/server/calendar.go` 97,554 B, `internal/storage/conformance/conformance.go` 65,734 B, `static/app.css` 117 KB. Their largest Go file is 85,646 B. State the rule with a number and apply it to us. |
| C14 | The comparison implies aerion is undisciplined | **Unfair** | 102 test files / 18,782 lines against 94,077 Go lines (≈20 %), including the hard concurrency tests (`bodygate_test.go`, `folderlock_test.go`, `condstore_test.go`, `header_recovery_test.go`, `body_failed_test.go`) and a 542-line migration test. Ours is comparable (260 test files / 59,790 lines under `internal/`). The honest statement: **both projects test their sync engine seriously.** |
| C15 | "Elixir/D4: CONTRIBUTING says under 500 lines while `Composer.svelte` is 87 KB" | **Confirmed, and worse than stated** | `CONTRIBUTING.md:99`; the actual file is **2,340 lines** / 87,901 B, and `MessageList.svelte` (1,927), `ConversationViewer.svelte` (1,872), `App.svelte` (1,803) are the same class. Their keydown architecture also ships a TEMP debug logger at `error` level (`App.svelte:870-880`) — a live, acknowledged defect the draft missed. |
| C16 | "The draft's biggest miss" framing | **Reframed** | The draft's misses are: responsive pane degradation with overlay + scrim (U7), the dialog guard (U8), per-message sync-failure bookkeeping (G11), TNEF (G12 — since declined), `docs/SYNC_REWORK.md` as a written post-mortem of sync reliability, and the account-count pool tuning (G10). The pane-focus flash — the draft's ranked #2 — is the **least** transferable idea, because `DESIGN.md:315-318` bans motion. |

### Residual unknowns (carried forward, not resolved here)

- Anything requiring execution: aerion cannot be built in this VM (no GTK/WebKit dev
  libs, no `frontend/dist`), so no `go vet`, no lint, no benchmark on either side. All
  quality judgements above are from reading.
- `App.svelte` (67 KB) was grepped rather than read in full; the pane-store shape (U1)
  is confirmed by `keyboard.svelte.ts`, not by the app-level wiring.
- `internal/sync/messages.go` (32 KB), `internal/sync/parse.go` (28 KB), `app/app.go`
  (43 KB), `app/actions.go` (46 KB) were read at signature/comment level only.
- Our own `internal/imap` sync path, `internal/cache` and the `DESIGN.md` motion ban were
  spot-checked for this report (`DESIGN.md:315-318` confirms the ban) but not audited.
- The clones are in `/tmp` and may be gone; if a claim needs re-checking, re-clone
  `hkdb/aerion` at `7f50a62`.

---

## What this produces

Ten tickets in priority order, indexed in [`spec.md`](spec.md): 01 Escape-ladder
completion and destructive-key guard, 02 action-target precedence contract, 03 shortcut
coverage test, 04 typed user-facing error taxonomy, 05 toast-with-undo, 06 dialog guard
primitive, 07 responsive pane degradation (research), 08 per-message sync failure
bookkeeping (research), 09 schema-newer-than-binary gate, 10 pool and log-level
policies.

TNEF decoding (G12) was assessed and **declined by the maintainer**: no ticket.

Explicitly **not** ticketed: named pane focus (needs an ADR under the motion ban),
density (already shipped), remote-image keyboard paths, i18n, the extension capability
model (phase 8.4), golangci config, god-file splitting (needs its own audit, not a
borrowed lesson).
