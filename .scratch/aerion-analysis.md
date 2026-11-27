# Aerion analysis — lessons for our webmail

Status: research note. **Not** a design decision; every "suggestion" below needs a
ticket + (where it changes a rule) a DESIGN.md/ADR edit before implementation.

**Method caveat (read first).** This VM exposes no shell to this agent
(`read`/`write`/web tools only), so `git clone https://github.com/hkdb/aerion /tmp/aerion`
could not be run. Everything about aerion below was read from the **upstream
repository over HTTP at `main`** (`raw.githubusercontent.com` + the GitHub trees
API, commit `7f50a6260905c3…`, tree listing complete/non-truncated): `go.mod`,
`README.md`, `CHANGELOG.md`, `CONTRIBUTING.md`, `.golangci.yml`,
`.github/workflows/ci.yml`, `docs/KEYBOARD_SHORTCUTS.md`, `main.go`,
`internal/{sync,sync/engine.go,undo/undo.go,message/model.go,database/database.go,core/api/v1/errors.go}`,
`app/recover.go`, `frontend/src/{app.css,themes/_utilities.css}`,
`frontend/src/lib/keyboard/shortcuts.ts`,
`frontend/src/lib/components/kit/{ListPane,SidebarFrame}.svelte`.
No file was executed, no LOC counted, no benchmark run. Claims that would need
execution are labelled *inference*.

---

## (a) Aerion overview

| Axis | Aerion | Our webmail |
| --- | --- | --- |
| Product | **Desktop** mail client (Linux first, macOS/Windows), Wails v2 shell | Self-hosted **web** mail client, one person's accounts |
| Go | `go 1.25.0` | `go 1.27.1` |
| UI | **Svelte 5 (runes) + TypeScript + Tailwind + shadcn-svelte**, bundled by Vite, served from `//go:embed all:frontend/dist` | **Server-rendered html/template + htmx**, one `static/app.css` |
| Transport Go↔UI | Wails runtime bindings (`frontend/wailsjs/go/app/App.d.ts`, 26 KB of generated method signatures) + an event bus | HTTP + htmx swaps, `HX-Trigger`, OOB swaps |
| Storage | embedded **SQLite** (`modernc.org/sqlite`, WAL, cgo-free), hand-rolled forward-only migrations in `internal/database/migrations.go` (52 KB) | **Postgres** (`pgx/v5`), embedded SQL migrations |
| Mail libs | go-imap/v2 beta.7, go-message, go-sasl, go-webdav, go-ical, go-vcard, ProtonMail/go-crypto, pkcs7 — **same family we use** | go-imap/v2 beta.8, go-message, go-sasl, go-webdav, go-ical, go-vcard |
| Logging | `zerolog` (`internal/logging`), level chosen by firing frequency (documented in CONTRIBUTING) | `slog` (per BLUEPRINT) |
| Errors | typed structs + sentinels with user-facing `Message` fields (`internal/core/api/v1/errors.go`) | not yet surveyed |
| Layout | `main.go` → `app/` (Wails-bound façade, ~25 files, `app.go` 43 KB, `actions.go` 46 KB) → `internal/<domain>/{model,store,sync,…}.go` | `cmd/webmail` → `internal/{config,server,session,auth,imap,cache,mailparse,sanitize,compose,smtp,web,plugins}` |
| Extensions | manifest-based (`extensions/<name>/{manifest.json,backend/,frontend/}`) + capability-scoped core API `internal/core/api/v1` + UI registry `internal/extensions/ui/registry.go` | v1: no plugins; seams + `docs/plugins.md` planned in phase 8.4 |
| Scale signals | ~4.5 years of changelog in 10 months (v0.1.0 2026-01 → v0.3.6 2026-11), 167 open issues, Apache-2.0 | — |

**The headline structural fact:** *aerion is not an htmx/template app and has no
HTTP handler, template, or static-asset layer at all.* Its "UI/UX we like" is a
compile-time Svelte component tree talking to Go through generated bindings.
So **none of its UI code is copyable**; what transfers is the *interaction
model*, the *kit-of-primitives discipline*, and a handful of Go/ops decisions.

Notable frontend structure: `frontend/src/lib/components/` splits into
`kit/` (cross-surface primitives: `ListPane`, `ListRow`, `PaneLayout`,
`DetailPane`, `SidebarFrame`, `SourceSidebar`, `ConfirmDialog`), `ui/`
(shadcn-svelte wrappers), and per-feature dirs (`list/`, `viewer/`, `sidebar/`,
`settings/`, `composer/`, `rail/`); state lives in `stores/*.svelte.ts`;
`keyboard/shortcuts.ts` is the shared shortcut predicate module. Theming is 15
palette files (`themes/*.css`) setting HSL custom properties consumed by
Tailwind's `hsl(var(--…))`.

---

## (b) UI/UX lessons worth borrowing

1. **Three panes with an explicit, *named* focus model, not just DOM focus.**
   `getFocusedPane()/setFocusedPane()` (`stores/keyboard.svelte.ts`) is a store
   of `'sidebar' | 'messageList' | 'viewer'`; `Alt+H/L` (and `Alt+←/→`) cycle
   it; the focused pane takes DOM focus, and receives a 0.3 s `box-shadow`
   flash (`pane-focus-flash` in `app.css`). Each list primitive is
   `role="listbox" tabindex="0"` and owns its keys locally.
   *Why it matters for us:* our `static/keyboard.js` navigates rows well but has
   no "which region am I in" concept, so keys like `d`/`f` are global. A named
   pane variable is the missing piece that makes `j/k` unambiguous when the
   viewer has scroll focus.
   *Conflict to resolve:* DESIGN.md forbids `@keyframes` and transitions
   outright ("motion enters as a decision"). Borrowing the flash requires an
   ADR + a `prefers-reduced-motion` branch, or a non-motion indicator (focus
   ring on the pane container, which is already tokenisable as `focus`).

2. **"Selection" and "open" are separate verbs, with no fallback.**
   `ListPane`'s docstring is explicit: `onSelect` is *focus change only* — "do
   NOT load detail here" — and `onActivate` (Enter/`v`) is open; if no
   `onActivate` is wired, Enter is a deliberate **no-op** rather than falling
   back to open, "so consumers can't accidentally couple 'highlight changed'
   with 'viewer opens'". Our list already behaves this way (`j/k` moves, `o`/Enter
   opens) but the rule is implicit; it deserves a line in DESIGN.md or a code
   comment in `keyboard.js` so a later change doesn't "fix" the no-op.

3. **A written action-target hierarchy.** `docs/KEYBOARD_SHORTCUTS.md`: actions
   apply to (1) checked messages, else (2) the keyboard-focused row; the
   *viewed* conversation is deliberately independent, "you can navigate to and
   delete a different message without opening it first". We have bulk mode and a
   selected row but (per the blueprint's phase 7 notes) no written precedence.

4. **An Escape ladder.** First `Esc` clears checkboxes, second closes the
   viewer. Cheap, and it removes the "which thing did Esc mean" ambiguity in
   bulk mode.

5. **Range-extend selection that includes both ends.** `Shift+J/K` moves the
   cursor one row *and* checks both the row you left and the row you arrived
   at; the primitive swallows the key even when no handler is wired so it cannot
   bubble into a *different* pane's delete. That defensive swallowing is worth
   copying verbatim in spirit to our single global handler (we currently rely on
   `isTyping()` guards only).

6. **Refuse to fire dangerous globals while composing.** With the composer open,
   `Ctrl+R` / `Ctrl+Shift+R` / `Ctrl+F` are blocked to prevent accidental
   replies; everything else keeps working. Concrete, cheap, high-value.

7. **Honest partial-data messaging in empty states.** "Empty folders now say
   when there are messages older than the sync period"; "Mark all as read" asks
   first when older mail exists. Our `message-list.html` already has
   `.message-syncing` / `.message-status` / `.message-warning` slots and a
   "Syncing" line — the aerion lesson is to make the *scope* explicit ("older
   than the sync window") rather than a bare spinner.

8. **Remote-image UX as a first-class action.** `Ctrl+L` loads remote images for
   the viewed message; `Ctrl+Shift+L` opens the "Always load images" dropdown; a
   Settings → Images tab manages the allow-list per sender. We have a
   click-to-load banner (phase 5.3) but no keyboard path or allow-list UI.

9. **Density as a parameter, not a stylesheet fork.** `ListPane`/`ListRow` take
   `density: 'micro' | 'compact' | 'standard' | 'large'`. For us this maps onto
   a `data-density` attribute on `.message-list` (which already exists in our
   markup) driving token steps — no new CSS architecture needed.

10. **Undo for destructive actions.** `internal/undo` is a real timed stack
    (`Stack` with `maxSize` + `timeout`, `Execute/Undo/Description/CreatedAt`
    commands, expired entries pruned on every access). Trash-with-undo beats
    confirm dialogs for bulk delete. (Whether aerion wires it to the UI is not
    verified — see Missing evidence.)

11. **In-app help generated from the same source as the handler.** Their help
    card, `docs/KEYBOARD_SHORTCUTS.md` and the implementation are three
    hand-kept copies and have visibly drifted (the doc lists `F` "focus mode"
    and `Alt(L)+Alt(R)` context menu, which have no predicate in
    `shortcuts.ts`). Our setup (bindings enumerated in a `keyboard-shortcuts.html`
    template + `/help`) is the better side of this; the borrowable discipline is
    **one table, two renderings, plus a test that the rendered help names every
    key `keyboard.js` handles.**

12. **Cheap personalisation that reads well:** optional unread forms (accent bar
    / dot / glow dot), account colour-coding in the unified inbox, per-folder
    filters for unread/starred/attachments. Each is one token + one class.

---

## (c) Go / architecture lessons and comparison to ours

### Validations (aerion agrees with us)

1. **Same library stack.** Both use emersion's go-imap/v2 + go-message +
   go-sasl + go-webdav/go-ical/go-vcard, `bluemonday` for sanitising, `modernc`
   SQLite (they; we additionally have pgx/Postgres). Independent convergence on
   this stack is mild evidence we picked correctly.
2. **Same package shape per domain.** `internal/account/{model,store,errors}.go`,
   `internal/folder/model.go`, `internal/message/{model,store}.go`,
   `internal/sync/{engine,fetch,condstore,folders,threading,folderlock,bodygate}.go`
   is essentially our blueprint layout (`internal/cache`, `internal/imap/sync.go`,
   …). Our `model.go`/`store.go` split is theirs too.
3. **Their sync engine's design decisions already match our phase-3 design:**
   batched header fetch (`headerBatchSize = 50`), hybrid byte+count body batching
   (512 KB / ≤50 msgs, "like Geary"), CONDSTORE flag sync with a periodic full
   sweep counter for large mailboxes, per-folder serialisation under *separate
   namespaces* for header-sync vs body-fetch (so a body download never queues a
   header sync — `folderlock.go`), and a per-account bound on concurrent
   background body fetches (`bodygate.go`). Those last two are sharper than our
   blueprint's single "single-flight coordinator" and are worth folding into
   phase v0.2-1.1's scope.
4. **Hard size caps at every parse boundary** (`maxPartSize 10 MB`,
   `maxMessageSize 50 MB`, `maxInlineContentSize 5 MB` as named constants with
   comments) — the same instinct as our 4.1/4.3 caps.

### Better than aerion (don't regress)

5. **No `init()` mutation of library globals.** `internal/sync/engine.go` does:
   ```go
   func init() {
       gomessage.CharsetReader = func(name string, r io.Reader) (io.Reader, error) { return r, nil }
   }
   ```
   to disable go-message charset decoding globally. It works, and it is
   process-global action at a distance: any other package that parses MIME now
   silently gets raw bytes. Our blueprint instead configures a `mime.WordDecoder`
   per IMAP client (task 2.1) — keep it that way.
6. **Constructor injection over setter injection.** `NewEngine(pool, accountStore,
   folderStore, messageStore, attachmentStore)` then
   `SetProgressCallback`, `SetFolderCountsCallback`, `SetSMIMEVerifier`,
   `SetPGPVerifier` — four post-construction mutators, which means the valid
   states of `Engine` are not expressible in the type. Prefer one `EngineOptions`
   struct (or plain fields set by a single constructor). Ours should use
   functional options / a config struct from the start.
7. **File size.** Their `internal/message/store.go` is 85 KB, `app/actions.go`
   46 KB, `app/app.go` 43 KB, `internal/database/migrations.go` 52 KB,
   `internal/sync/fetch.go` 34 KB; on the frontend `Composer.svelte` 87 KB,
   `ConversationViewer.svelte` 80 KB, `MessageList.svelte` 72 KB,
   `AccountForm.svelte` 72 KB, `App.svelte` 67 KB. **Do not copy this.** Our
   review protocol (bounded reviewer prompts, named files) works precisely
   because files stay reviewable.
8. **Go style is conservative, not modern.** Evident from the sampled files:
   no `slices`/`maps`/`cmp`, no `errors.AsType`, mutex + `make([]T,0)`
   idioms, `fmt.Errorf` used both bare and with `%w`, hand-rolled `indexOf`
   loops. Our Go 1.27 `use-modern-go` rule puts us ahead; nothing in aerion is
   a modern-stdlib model to copy.

### Genuinely worth borrowing (Go/ops)

9. **Error taxonomy with a user-facing field.** `internal/core/api/v1/errors.go`
   defines sentinels (`ErrDisabled`, `ErrCapabilityDenied`, `ErrAccountNotFound`,
   `ErrUnimplemented`) *and* struct errors carrying `Message string // safe to
   display` (e.g. `ErrConflict{ContactID, Message}`), documented as "extensions
   should `errors.Is(err, …)`". We render errors into templates, so an
   error type that distinguishes *operator detail* from *safe-to-display text*
   directly solves our "don't leak IMAP server text into the page" problem.
10. **A schema-version gate that refuses to open a newer database.**
    `ErrSchemaTooNew{DBVersion, BuildVersion}` makes `Migrate()` fail loudly when
    the DB was written by a newer build, with a doc (`docs/SQL_ROLLBACK.md`).
    Postgres equivalent: record the applied migration high-water mark and refuse
    to boot below it. Cheap, and it converts a silent data-mangling failure into
    a startup refusal — consistent with our "fail fast with actionable error"
    config rule (1.2).
11. **Log the thing that silently degrades.** `Checkpoint()` logs
    `busy/walFrames/checkpointed` on every WAL checkpoint specifically so "the
    WAL never resets" is observable instead of theoretical. Directly applicable
    to our pool, cache-validation ladder, and sync coordinator.
12. **Documented log-level policy by firing frequency** (CONTRIBUTING.md): `info`
    = one line per decision/outcome (sync finished, IDLE connection replaced,
    token refreshed); `debug` = per-message, per-IMAP-command, per-batch,
    per-autosave, or timer-driven; `warn`/`error` = carried on / broke. That is
    a better rule than "don't log too much" and belongs in our AGENTS.md or
    `docs/dev-environment.md`.
13. **Lint config as a documented compromise.** `.golangci.yml` v2 disables
    `unused` with a written reason ("reachable via runtime bindings"), drops
    `staticcheck`'s `QF*`/`ST*` categories to keep a v2 upgrade behaviour-
    equivalent, and scopes `errcheck` exemptions to the CardDAV interop paths
    that carry deliberate non-compliant-server workarounds — each with a comment.
    If we add golangci-lint, copy the *pattern* (every exemption carries its
    reason and its path scope), not the exclusions.
14. **Extension capability model** (relevant to our phase 8.4 hook bus):
    a versioned API package (`internal/core/api/v1`) with a manifest
    (`internal/core/api/v1/manifest.go`) declaring required `AuthScope`s, a
    capability denial error, and a separate UI registry
    (`internal/extensions/ui/registry.go`) for cross-surface slots. That is a
    concrete answer to "typed hook bus + UI slots" and cheaper than inventing
    one: **grants are declared, denials are typed errors, UI registration is a
    registry, not a template hack.**
15. **CI split by job with the real prerequisite documented.** `ci.yml` has
    `lint` (golangci v2.12.2, pinned because v1.64.8 can't lint a `go 1.25`
    module), `check` (svelte-check), `test` (`make test`), and every Go job
    **builds the frontend first** because of `//go:embed all:frontend/dist`.
    Our equivalent problem doesn't exist (no build step) — that is a structural
    advantage of htmx worth stating in DESIGN.md's rationale rather than leaving
    implicit.

---

## (d) Things NOT to copy

1. **The Svelte SPA + generated-bindings architecture itself.** 26 KB of
   `App.d.ts` bindings, a `models.ts` of 96 KB, a Vite/Tailwind/shadcn/postcss
   build, `//go:embed`-before-compile coupling, `package.json.md5` staleness
   hacks, and a second nested app (`ComposerApp`) with its own HTML entry point
   and an IPC channel. Our htmx templates keep the server as the single source of
   truth for markup *and* behaviour; adopting any of this would trade that away.
2. **Tailwind + shadcn-svelte + `hsl(var(--x))` token plumbing** alongside a
   15-file theme matrix. Our DESIGN.md gets the same expressive range from one
   sheet, two palettes, and test-guarded tokens — with the added advantage that
   a rule cannot be composed ad hoc in a component.
3. **`init()`-time mutation of a third-party package global** (see c5).
4. **God files and 70–90 KB components.** Also note the internal contradiction:
   CONTRIBUTING.md says "keep components focused and under 500 lines" while
   `Composer.svelte` is 87 KB. Don't inherit the aspiration without the check.
5. **Global window keydown handler + per-component `stopPropagation` chains.**
   This is the mechanism that produced their `onDelete` docstring ("without it
   the event bubbles to mail's global window-level handler which deletes the
   focused message in the background"). Our `keyboard.js` already takes the
   better route: **every shortcut activates an existing htmx-enabled control**,
   so markup stays authoritative. Keep that rule; adopt pane scoping, not event
   interception as the primary mechanism.
6. **Per-theme CSS duplication** (`themes/*.css` each re-declaring the token
   set, plus `.dark mark` global overrides in `_utilities.css`). If we ever add a
   theme, it must be a second palette block in `app.css` under the existing
   adversarial tests, not a parallel sheet.
7. **Backend-built HTML strings for highlighting** — `ConversationSearchResult`
   carries `HighlightedSubject` pre-wrapped in `<mark>` from Go
   (`internal/message/model.go`). Our `MarkMatches` + `html/template` escaping is
   safer; do not let highlighting escape the template.
8. **JSON-encoded arrays stored in string columns** (`ToList string // JSON
   array`). That is a SQLite/`modernc` convenience; our `jsonb` envelope columns
   are the right shape.
9. **Desktop-only machinery:** single-instance lock + activation IPC, detached
   composer windows, `AttachConsole`, WebKitGTK pre-init ordering hacks, Flatpak
   manifests, portal/D-Bus notifications, `MonitorGBMErrors`. Not applicable.
10. **Their `--log-level` default of `fatal`** (a plain `make dev` prints
    nothing). Our server should default to `info`.

---

## (e) Concrete actionable suggestions, ranked

Effort: S ≤ half a day, M ≤ ~2 days, L > 2 days. "Ticket?" = needs a `.scratch/`
ticket; "ADR?" = changes a DESIGN.md rule and needs an ADR first.

| # | Suggestion | Why (evidence) | Effort | Where |
| --- | --- | --- | --- | --- |
| 1 | **Write the action-target precedence + Escape ladder into the keyboard contract**: checked rows > focused row > viewed message independent; `Esc` clears selection then closes the message; `d`/`f`/`s` refuse to fire while an input or the composer has focus. | aerion states all three explicitly; we implement parts of it implicitly in `static/keyboard.js`. Removes the class of bug their `onDelete` stopPropagation comment exists to prevent. | S | `static/keyboard.js`, `templates/partials/keyboard-shortcuts.html` |
| 2 | **Named pane focus** (`sidebar` / `list` / `message`) + `Alt+H/L` cycling, keys scoped to the active pane, with a non-motion focus indicator on the pane container. | Only real structural gap vs aerion's UX. Indicator must be a focus ring, not their `@keyframes` flash, or it needs an ADR. | M | `static/keyboard.js`, `static/app.css`, DESIGN.md (ADR for the focus-ring-on-pane rule) |
| 3 | **Typed errors with a safe-to-display field.** One package (`internal/web/uerr` or `internal/mailerr`) of sentinel + struct errors; templates render only `.Message`, logs get the wrapped chain. | aerion's `internal/core/api/v1/errors.go` shows the shape and the `errors.Is` contract. Directly protects against IMAP server text reaching the page. | M | new `internal/…/errors.go`, handlers, `templates/partials/error*` |
| 4 | **Split the folder lock namespace: header/flag reconcile vs body fetch**, plus a per-account body-fetch gate. | aerion's `folderlock.go` + `bodygate.go` solve a stall our single-flight coordinator doesn't (a long body download must not queue a header sync). Fold into v0.2-1.1's scope. | M | `internal/imap/` (or `internal/cache`), blueprint v0.2-1.1 |
| 5 | **A help-vs-handler test**: parse `static/keyboard.js`'s binding table and assert every action appears in `templates/partials/keyboard-shortcuts.html`. | aerion's three hand-kept copies have already drifted (doc has `F` focus mode and `Alt(L)+Alt(R)` that `shortcuts.ts` doesn't implement). | S | `static/keyboard.js`, `keyboard-shortcuts.html`, test |
| 6 | **Schema high-water-mark gate** — refuse to boot when the DB's applied migration is newer than the binary's, with an actionable error. Mirrors our "invalid config fails fast". | aerion `ErrSchemaTooNew` + `docs/SQL_ROLLBACK.md`. | S | `internal/store` migrations, `cmd/webmail/main.go` |
| 7 | **Undo for destructive mail actions** (timed stack, trash = undoable, empty-trash = confirm). | aerion `internal/undo` is a clean, ~130-line, test-covered primitive; better UX than a confirm dialog for bulk delete. Confirm our project has no equivalent before adding. | M | new `internal/undo`, handlers, toast partial |
| 8 | **Keyboard paths for the two reader actions we only have as buttons**: load remote images for this message, and open the "always allow sender" control. Plus a density step (`data-density`) driven by the existing attribute. | aerion `Ctrl+L` / `Ctrl+Shift+L`, Settings→Images allow-list, and `density` prop show both are cheap and expected by keyboard-first users. | S/M | `static/keyboard.js`, message-view partial, `static/app.css` |
| 9 | **Log-level policy by firing frequency + "log the degraded state"** written into AGENTS.md/dev docs, applied to pool/reconnect and cache-validation metrics. | aerion CONTRIBUTING + `Checkpoint()` logging `busy/walFrames`. | S | `AGENTS.md`, `docs/dev-environment.md`, `internal/imap/pool.go` |
| 10 | **Adopt the capability-grant shape for the phase-8.4 hook bus**: manifest with declared scopes, typed denial errors, UI slot registry — not a free-form handler map. | aerion `internal/core/api/v1/{manifest,errors,ui}.go` is a working precedent at the same problem. | M (design note only now) | `docs/plugins.md` (8.4) |

Suggestion 2 is the only one that changes a DESIGN.md rule today; everything
else is behaviour, tests, or docs.

---

## Contradictions

1. **Stated code-size rule vs actual files.** CONTRIBUTING.md: "Keep components
   focused and under 500 lines". Actual: `Composer.svelte` 87 KB,
   `ConversationViewer.svelte` 80 KB, `MessageList.svelte` 72 KB,
   `AccountForm.svelte` 72 KB, `internal/message/store.go` 85 KB. Recorded, not
   resolved: no rule without a check.
2. **Keyboard docs vs keyboard code (drift).** `docs/KEYBOARD_SHORTCUTS.md`
   documents `F` / `Shift+F` "focus mode" and `Alt(L)+Alt(R)` context menu; the
   shared predicate module `frontend/src/lib/keyboard/shortcuts.ts` has no
   predicate for either. Either implemented elsewhere (unverified — the consumer
   is `App.svelte`, 67 KB, not read) or the doc is stale. This is exactly the
   failure our suggestion 5 tests for.
3. **"Lightweight" positioning vs shipped surface.** README leads with
   "Resource Efficiency / lightweight"; the tree carries 15 theme palettes, a
   590 KB `node-sources.json`, a 249 KB `package-lock.json`, and an extension
   system with two ALPHA extensions shipped disabled by default. Not a defect —
   just don't take "lightweight" as evidence the feature surface is small.

## Missing evidence / unverified

- **No clone, no execution.** No LOC, no dependency age audit, no benchmarks, no
  runtime profile. All per-file sizes above come from the GitHub trees API
  (`size` in bytes), not from a build.
- **`app/app.go` (43 KB), `app/actions.go` (46 KB), `App.svelte` (67 KB),
  `MessageList.svelte` (72 KB), `ConversationViewer.svelte` (80 KB),
  `internal/message/store.go` (85 KB) were not read.** Conclusions about Go
  idiom rest on `engine.go`, `database.go`, `undo.go`, `model.go`, `errors.go`,
  `recover.go`, `main.go` only. Their `errors.go` quality may not be
  representative of the rest.
- **Whether `internal/undo` is wired to any UI action** — the package and
  `app/undo.go` exist; the CHANGELOG mentions "undo delete regression" fixes, so
  it is at least reachable, but I did not trace the call sites.
- **Our own codebase was only partially sampled** (no shell → no `ls`/`find`):
  `AGENTS.md`, `DESIGN.md` (first 320 lines), `BLUEPRINT.md` (phases 1–v0.2-2),
  `go.mod`, `templates/partials/message-list.html`, `static/keyboard.js`
  (first 60 lines). I did **not** read our handlers, `internal/store`, or our
  full `static/app.css`, so statements like "we have no named pane focus" are
  inferred from `keyboard.js`'s header comment + blueprint notes, not from a
  complete audit. Verify before filing tickets.
- **Whether we already have** an undo package, an error taxonomy, or a
  golangci-lint config — unknown, no directory listing available.

## Sources

- Kept: [hkdb/aerion repository](https://github.com/hkdb/aerion) — README (tech
  stack, feature list, roadmap), CHANGELOG (release cadence, bug classes),
  CONTRIBUTING (principles, log levels, style rules), `go.mod` (Go 1.25, deps),
  `.golangci.yml`, `.github/workflows/ci.yml`, `docs/KEYBOARD_SHORTCUTS.md`,
  `main.go`, `internal/sync/engine.go`, `internal/database/database.go`,
  `internal/undo/undo.go`, `internal/message/model.go`,
  `internal/core/api/v1/errors.go`, `app/recover.go`, `frontend/src/app.css`,
  `frontend/src/themes/_utilities.css`, `frontend/src/lib/keyboard/shortcuts.ts`,
  `frontend/src/lib/components/kit/{ListPane,SidebarFrame}.svelte`.
  Retrieved from `main` via raw.githubusercontent.com + the GitHub trees API on
  this run; tree SHA `7f50a6260905c3…`, `truncated: false`.
- Kept: our own `AGENTS.md`, `DESIGN.md`, `docs/BLUEPRINT.md`, `go.mod`,
  `templates/partials/message-list.html`, `static/keyboard.js`.
- Deprioritized: ZDNET/LinuxLinks/Bright Coding reviews of aerion — marketing
  summaries of the same README, no engineering detail.
- Deprioritized: `pkg.go.dev` listings for aerion — stale versions, nothing about
  structure.
- Rejected: the many GitHub forks of aerion (`MartinLKing`, `DavideSpecter`,
  `clabs-public-forks`, …) — unmodified mirrors, would only add noise.

## Next steps

1. Verify the "Missing evidence" items against our own tree with a shell
   (`ls internal/`, `wc -l static/keyboard.js`, does `internal/undo` exist, is
   there a `.golangci.yml`), then re-rank (e) accordingly.
2. If suggestion 2 (pane focus) survives, write the ADR first — the motion ban in
   DESIGN.md means the indicator is a design decision, not an implementation
   detail.
3. Optionally: ask the user *which* aerion affordances they actually like (the
   pane-focus model? the vim shortcuts? the theme variety? the three-pane
   density?). This report assumes the appeal is the keyboard-first three-pane UX;
   if what they like is the theme switcher, the ranked list is wrong.
