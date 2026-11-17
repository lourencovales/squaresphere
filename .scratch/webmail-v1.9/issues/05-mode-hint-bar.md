# 05: Mode hint bar — draw the keyboard

**Status:** resolved
**Type:** task
**Blocked by:** 01

Parcel's identity move ([`../parcel-analysis.md`](../parcel-analysis.md) §0,
§7.7): a permanent bar where every key is shown and clickable. Ours already
has the keys — `static/keyboard.js` — they're just invisible.

## Design

- A bar pinned to the app footer (where `ui.js` renders the online/offline
  line — compose, don't replace). Height ≈44px, `bar` tone, no top border.
- **Left: mode badge.** A solid `accent` tile, uppercase, no radius on the
  outer corners, naming the current surface: `MAIL` (folder list),
  `READ` (open message), `SEARCH`, `COMPOSE`, plus the section pages'
  modes. The badge is text, not decoration — it names where the keymap
  applies.
- **Middle: key hints.** For the active mode, the handful of keys
  `keyboard.js` already implements (`j/k`, `Enter`, `x`, `;`, `l`, `a`, `e`,
  `/`, `Esc`, `Ctrl+K`, …): monospace glyph in `accent`, one-space gap,
  label in `text-muted`. **No keycap boxes.** Each pair is a `<button>`
  that dispatches the same event the key press does (the skill's parity
  rule from parcel `kit.zig`: a click presses the key).
- **Right:** `Ctrl+K commands` (today: opens the existing help dialog).
- No-JS fallback: buttons are hidden without script (they do nothing
  without it); the help dialog stays reachable via its link.
- The bar is hidden on phone widths (there is no keyboard) — the space is
  not spent there.

## Acceptance

- A `static/` module (or an extension of `keyboard.js`) owns the bar's mode
  awareness (body/`data-*` driven) and the button→event wiring; **no new
  client state** beyond the current keymap (ADR-0006/0017 boundary holds).
- Every hint button dispatches exactly the event `keyboard.js`'s key handler
  listens for — verified by a DOM-level test in the browser-smoke module if
  wired, else a unit test of the dispatch helper.
- Render/template test pins the bar's structure and per-mode hint sets;
  CSS-seam test pins badge/glyph/label tokens.
- Accessibility: buttons carry accessible names (`aria-label` = "Press j:
  next message"); the bar is a `nav` landmark labelled "Keyboard shortcuts";
  contrast of glyph/label pairs meets AA in both themes.
- Existing keyboard/help-dialog tests pass; build/vet/test green.

## Files likely touched

`templates/base.html` (or a partial), `static/app.css`,
`static/keyboard.js`, `static/icons/` (if any glyphs needed), tests.

## Comments

- Implemented in-session by the `worker` subagent, tdd (red: `mode_bar_internal_test.go`,
  `mode_bar_css_test.go`; then green). Not committed — the working tree is left dirty for
  review.
- **Files.**
  `templates/partials/mode-bar.html` (new: the bar — badge + per-mode hint groups, all
  server-rendered, no view model), `templates/base.html` (the footer now renders the bar above
  the connectivity line instead of the line alone), `static/keyboard.js` (+47 lines: mode
  awareness and the button→key wiring), `static/app.css` (`/* == surface: mode bar == */`,
  +122 lines), `data-mode` on the root of the ten fragments that name a surface
  (`message-list`, `message`, `search`, `search-page`, `compose`, `calendar`, `contacts`,
  `settings`, `filters`, `help`), and the tests listed below.
- **Mode seam.** `data-mode` sits on the **root element of the fragment the swap replaces** —
  `#message-list` (`mail`), `.message-view` (`read`), `#search-results` and `.search-page`
  (`search`), `#compose`, `.calendar`, `.contacts`, `.settings.page`, `#filters`, `.help`. That
  is the only seam that survives `hx-swap="innerHTML"` on `#mail-pane` *and* the section pages
  that replace `#main`: the attribute travels with the markup, so no document-level setting and
  no second source of truth. `static/keyboard.js` reads it with
  `document.querySelector("#main [data-mode]")` on load and on every `htmx:after:swap`, reveals
  the matching `[data-mode-group]`, and hides the bar when the surface names no mode (login, an
  error fragment, a delete-confirmation fragment) — the bar never claims a keymap that is not
  there. **No new client state:** the script only reads the mode; a test forbids it writing one.
- **Per-mode hint sets, checked against `static/keyboard.js` one pair at a time** (the parity
  rule): `MAIL` = `j`/`k`/`Enter`/`x`/`;`/`/`; `READ` = `j`/`k`/`r`/`f`/`s`/`d`; `SEARCH` =
  `j`/`k`/`Enter`. `COMPOSE`, `CALENDAR`, `CONTACTS`, `SETTINGS`, `FILTERS`, `HELP` carry the
  badge and the right-hand hint only: keyboard.js ignores every unmodified key while a text
  field has focus (so compose has no working binding) and the section pages have no list or
  reader to act on, while the ticket's `e` (done) does not exist in keyboard.js at all —
  inventing pairs would break the same parity rule. `HELP` is in the set because `/help` is a
  real route (the bar must not go blank on it). The keys not drawn in the middle are still in
  the help dialog: `o`, `l`, `a`, `Ctrl+K`, `?`, `Esc`.
- **Right-hand hint — decision, corrected by the supervisor.** The ticket's item 4 asked for
  `Ctrl+K commands` opening the help dialog, but keyboard.js binds `Ctrl+K` to *navigate to
  `/mail/search`*; the help dialog is bound to `?`. A button labelled `Ctrl+K` that opened the
  dialog would break ADR-0018 decision 5's parity rule, and one that dispatched `Ctrl+K` would
  not open the dialog. Supervisor decision: **A — label `? shortcuts`, dispatch `?`**; the
  label becomes `Ctrl+K commands` only if a command palette lands (a future version's call, not
  this ticket's).
- **Wiring.** A hint is a `<button type="button" data-mode-key="…">`; one document-level click
  handler reads that attribute and dispatches `new KeyboardEvent("keydown", {key: key,
  bubbles: true, cancelable: true})` on the document, so the existing keydown handler *is* the
  code that runs — a click on a pair is the key, not a second implementation. Nothing in
  keyboard.js was restructured; the block is appended.
- **No-JS.** The `<nav>` carries `hidden` in the markup and only the script reveals it; the
  groups are flex boxes, so `.mode-bar[hidden]` and `.mode-bar [hidden]` declare
  `display: none` (a UA `[hidden]` rule loses to `display: flex`). Without script the bar is
  invisible; the help dialog stays reachable from the mail toolbar's "Keyboard shortcuts" link.
  There is no `html.js`/`no-js` class convention in this repo, so `hidden` is the existing-mechanism
  answer.
- **Measured contrast (WCAG relative luminance, both palettes).** The bar paints `--surface`,
  not the footer's `--bg`, for a measured reason: `--accent` on `--bg` is **4.35:1** in the
  light palette — below AA (4.5:1) for the 12.8px glyph the bar draws — while on `--surface` it
  is **4.62:1 light / 5.74:1 dark**, a pair `TestAppCSSTokenContrast` already holds to 4.5:1.
  Fully recorded pairs, all existing tokens, no gate change and no new token (so DESIGN.md is
  untouched and `TestDesignMDMatchesAppCSS` stays green):
  - `--accent` on `--surface` (key glyph): **4.62:1** light, **5.74:1** dark.
  - `--text-muted` on `--surface` (hint label): **5.01:1** light, **5.12:1** dark.
  - `--accent-contrast` on `--accent` (badge word on the accent tile): **4.62:1** light,
    **6.70:1** dark.
  - Rejected: `--accent` on `--bg` 4.35:1 light; `--text-muted` on `--bg` 4.72:1 light,
    5.97:1 dark (the label would pass there, the glyph would not).
- **CSS shape.** `.mode-bar`: `display: flex`, `align-items: center`, `min-height: 2.75rem`
  (44px, declared once), `background: var(--surface)`, full-bleed
  `margin: -0.4rem -1rem 0.4rem` so the band reaches the footer's edge and the badge sits in its
  corner (the footer keeps its own `0.4rem` top padding for the phone and no-JS case, where the
  bar is hidden), `padding-right: 1rem` for the right hint; **no top border, no layer, no
  shadow** (the 1px `--border` above it is the footer's own pre-existing
  edge, left as it was). `.mode-badge`: solid `--accent` tile, `--accent-contrast` word,
  `font-weight: 700`, `letter-spacing: 0.08em`, `border-radius: 0` (square outer corners),
  `align-self: stretch` so the tile is the bar's height. `.mode-hint`: `background: none`,
  `border: 0`, `border-radius: 0`, `padding: 0`, muted ink — **no keycap box**, and an explicit
  `background: none` on hover (the sheet's `button:hover` fill would otherwise turn the pair
  into a box; the label brightens instead). `.mode-hint-key`: `ui-monospace` stack,
  `color: var(--accent)`, `font-weight: 700`. Hidden at `max-width: 48rem` (there is no
  keyboard on a phone).
- **Accessibility.** `nav` landmark `aria-label="Keyboard shortcuts"`; each pair's
  `aria-label` is `"Press j: next message"`-shaped (the key, then the action) and overrides the
  visible glyph+label; the badge is real text (`MAIL`, not decoration); the buttons are
  `type="button"` so a footer inside a form can never submit it; focus uses the sheet-wide
  `:focus-visible` ring.
- **Tests.** `internal/server/mode_bar_internal_test.go` — every surface root carries its
  `data-mode` (template-source seam); the bar draws exactly the modes the surfaces name, in both
  directions, each with its uppercase badge; **parity** — every `data-mode-key` in the rendered
  bar has a `case "<key>":` in `static/keyboard.js`, every hint has the `Press <key>: …` name,
  `type="button"` and the `mode-hint` class, and `?` is present; the script owns the bar
  (reads `#main [data-mode]`, syncs on `htmx:after:swap`, dispatches `KeyboardEvent("keydown",
  {key: key, …})`, writes no mode). `internal/server/mode_bar_css_test.go` — the layout render
  (one `nav`, `hidden`, all nine groups + badges, the mail pairs, the right hint, the
  connectivity line still after the bar, no `hx-` in the footer), the CSS seams
  (`.mode-bar`/`.mode-badge`/`.mode-hint`/`-key`/`-label` tokens and the absent border/fill/
  radius), the 48rem hide plus both `[hidden]` rules, and a guard that the gate measures the
  three ink pairs the bar uses. Updated `TestBaseRendersOneConnectivityFooter` (the footer is no
  longer the line alone; it now pins one footer, one connectivity line inside it, its place
  after `</main>`, and no `hx-` in it).
- `go build ./...`, `go vet ./...`, `gofmt -l internal cmd` clean, `go test ./internal/...`
  green (env sourced). `./tests/...` deliberately not run: a browser-smoke worker was using the
  dev app on :8080 this session.
- **Not done / left open.** No DOM-level (browser-smoke) assertion of the click→keydown wiring
  this session — it is pinned at the source level instead; a browser-smoke pass on the mode bar
  would close that gap. The bar hides while a mode-less fragment is on screen (delete
  confirmation, error fragments) and returns with the next list render.

## Comments

- Implemented by a worker subagent (tdd, use-modern-go, worktree; synced to
  main and committed as "v1.9 ticket 05: the mode hint bar - per-mode badges
  and clickable key hints", 19 files, +1003/−19), then follow-ups in aa1240e.
  The bar: server-rendered nav in the app footer, nine mode groups, hint
  buttons dispatching real KeyboardEvents through the existing keyboard.js
  handler; data-mode on every surface root; hidden without JS and ≤48rem.
  Supervisor decisions during implementation: the right-hand hint is `?
  shortcuts` (the ticket's literal `Ctrl+K commands` would break the
  ADR-0018 parity rule, since Ctrl+K navigates to /mail/search); badge-only
  groups on surfaces with no keymap (COMPOSE and the section pages).
- Independent review (reviewer subagent, fresh context): **CHANGES-REQUIRED**
  once — P1: READ's j/k pairs were dead (the opened-message fragment replaces
  the list, so j/k are no-ops there); P2: the `?` hint was dead on every
  surface without the help dialog. Fixed in aa1240e: j/k dropped from READ
  (comment records why); the help dialog moved to the base layout (new
  partial keyboard-help-dialog.html; the shortcut data now lives in
  internal/web as exported KeyboardShortcuts with a layout template
  function, help.go aliasing it), so `?` works on every page. Three tests
  with over-broad bans (the word "Move", any `<form`, "Move to") were
  narrowed to the actual controls — the dialog's own text and close form
  trip the broad forms.
- Re-review: **APPROVED** — (a) no dead pairs anywhere, every offered key
  bound in keyboard.js and acting on its surface; (b) dialog rendered once
  per page from base, single source of truth in internal/web; (c) the
  narrowed tests keep their intents; (d) gate green (run by the supervisor,
  both packages ok). Resolved. Open for the browser pass: mode sync after
  back/forward (htmx:restore path).
