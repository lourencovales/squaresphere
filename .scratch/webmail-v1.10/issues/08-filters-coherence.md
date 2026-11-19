# 08: Filters coherence

**Status:** resolved
**Type:** task
**Blocked by:** 01, 02, 06

Filters shows three states that contradict one another at once: the red "The
filter server could not be reached" notice, an "Open script: (no scripts yet)"
picker, a "Script name" box that reads `vacation`, and "Server SIEVE: none
advertised" ([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md)
"Not in the list" item 3). Reading the template explains the fourth item: the
"filled" value is not filled — `name="name"` renders `value="{{.Selected}}"` with
`placeholder="vacation"` (`templates/partials/filters.html:37-43`), so the
apparent value is a placeholder the reader cannot tell from content. That is a
correction to the audit's wording and it changes the fix: the placeholder must
not survive into a state where no script is loaded.

Three geometry defects sit on the same page: the Script name input is 475px wide
over a 1152px textarea, the Scripts panel's content occupies ~200px of a 1152px
box, and `Revert` is a bare underlined link beside the boxed `Check & save` and
`Check` ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
"Not in the list" item 5). At 390px the rules builder's `Then` select starts 48px
right of the field it pairs with and the right edges are ragged by up to 143px
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) "Not in the
list" item 4).

## Design

- **One availability state.** The partial renders exactly one of three branches:
  unavailable (`filters-unavailable`), error (`filters-error`), or the usable
  surface. The picker, the `(no scripts yet)` option, the `placeholder="vacation"`
  name field and the `Server SIEVE:` cap are rendered only in the usable branch,
  so no error notice can appear beside a script-name affordance or beside a
  "none advertised" extension line. The notice keeps `role="alert"`/`role="status"`
  as today.
- **One width per panel.** The Script name field joins 02's primitive and takes
  `max-width: none` inside `.filters-editor`, so it and the textarea it sits over
  share both ink edges (the editor is the one place the form measure does not
  apply — a Sieve line is long).
- **The Scripts panel uses its width.** The picker, Activate and Delete move into
  one `.filters-scripts-row` flex row: `.filters-picker` takes `flex: 1 1 auto`
  with its `<select>` at `flex: 1; min-width: 0`, and the two buttons keep their
  own boxes at the row's end. No new wrapper around the whole fieldset — the
  legend stays where the parser expects it.
- **Revert is a control.** The anchor carries `class="btn-secondary"` (the same
  class compose's `Resume draft` uses for a link that must look like a button),
  so the action row is three boxed controls and the danger-free one is not the
  odd one out.
- **The builder's rows share one column.** Each `.filters-row` becomes
  `display: grid; grid-template-columns: auto minmax(0, 1fr)` with the
  `If`/`Then` label in the first column and the row's controls wrapped in one
  `.filters-row-controls` flex container in the second, so every control on every
  row starts at the same x — including at 390px, where the wrap happens inside
  the second column instead of ragged across the card.
- **No z-index, no new colour.** `TestAppCSSDocumentsStackingOrder` holds the
  sheet to exactly four `z-index` values; a new colour token would need a pair in
  `TestAppCSSTokenContrast`'s role table.

**Flagged scope unknown.** Whether these contradictions are template-only or
need handler logic is not answerable from the pixels
([`../spec.md`](../spec.md) "Open questions" 1): the template shows three
independent fragments, which suggests template, but a stale server-rendered
script list would look identical in a screenshot. If the fix needs
`internal/server/filters.go`, that is a file target outside this ticket's table
and the maintainer signs the scope change before it lands; the acceptance below
is written so it holds either way.

## Acceptance

- `internal/server/filters_internal_test.go`: `TestFiltersRendersOneState` renders
  the handler's filters page with ManageSieve unavailable and asserts the body
  contains `filters-unavailable` and neither `filters-picker`,
  `(no scripts yet)`, `placeholder="vacation"` nor `Server SIEVE:`; a second
  render with an error set asserts `filters-error` and the same absences. This
  is a render test, not a screenshot — the reference dev server has no
  ManageSieve on :4190, so the populated state cannot be captured at all
  ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
  "Filters").
- Template test: the `Revert` anchor renders with `class="btn-secondary"`, and
  each `.filters-row` wraps its controls in `class="filters-row-controls"`.
- `internal/server/account_pages_css_test.go`: `TestAppCSSFiltersFieldsFillTheirPanels`
  asserts `.filters-editor .field` states `max-width: none`,
  `.filters-scripts-row` states `display: flex` with a rung `gap`, and
  `.filters-picker` states `flex: 1 1 auto`. `TestAppCSSFiltersComposesPanelsWithinTheMeasure`
  passes unchanged or is co-edited in the same change, naming each replaced
  declaration.
- Rendered: re-capture `filters-1440x900-light.png` — the page renders only the
  `filters-unavailable` branch on the reference server (no ManageSieve on
  :4190), so this capture evidences the unavailable state and nothing else. The
  usable surface's geometry is therefore **not** a screenshot criterion; it is a
  render-level structural assertion on the usable branch, rendered through the
  test fixture (`TestFiltersRendersOneState`'s second render, with the editor
  reachable): the Script name input and the textarea below it share one column
  (both `.field`/`.field--wide` inside `.filters-editor`, whose primitive rule
  states `max-width: none`), and the Scripts panel's picker and buttons are
  children of one `.filters-scripts-row` flex row, so their span is the panel's
  inner width rather than a ~200px fragment. The CSS assertions below are what
  hold those numbers.
- Rendered: re-capture `filters-390x844-light.png` (again the unavailable
  branch) for the phone fold, and assert the builder's 390px alignment
  structurally instead: every `.filters-row` states
  `grid-template-columns: auto minmax(0, 1fr)` with its controls inside one
  `.filters-row-controls`, so every control on every row starts at the same x by
  rule. Any claim about the `Then` select's left ink edge is deferred until a
  ManageSieve-reachable instance exists for capture, and is not accepted on this
  server.
- The toolbar's `Activate`/`Delete` pair is *not* changed: the pixels show them
  already identical (~89×34 and ~74×34, same border, radius and height,
  [`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) item 3,
  refuted). Adding any difference there is out of scope.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`templates/partials/filters.html`, `static/app.css`,
`internal/server/filters_internal_test.go`,
`internal/server/account_pages_css_test.go`, `internal/server/filters.go`
(only with the scope decision above).

## Comments

- **State policy (choice + why).** One branch, keyed on a new `filtersPage.Loaded`
  (did `Load` return the script list/extensions/selected script?): `!Available` →
  `filters-unavailable`; `Available && !Loaded` → `filters-error` + a boxed
  **Retry** (`role="alert"` kept; the retry is a real link, reachable and
  announced by its text); `Loaded` → the editor. Keyed on `Loaded` rather than
  `Error` because a failed *save* (Sieve compile error) also sets `Error` but the
  store answered and the submitted text must stay fixable. `beginFilterWrite`
  now builds through `filtersView` too, so a rejected write re-renders with the
  real picker (or collapses to the error state if the reload fails) — one extra
  `Load` per write over the already-cached ManageSieve connection.
- **Defect 1** (four states at once): partial branch + `Loaded`; pinned by
  `TestFiltersRendersOneState` (unavailable / unreachable / usable). **Defect 2**
  (475/1152): `.filters-editor .field { max-width: none }`. **Defect 3** (~950px
  empty panel): `.filters-scripts-row` flex row, `.filters-picker { flex: 1 1
  auto }`, `.filters-picker select { flex: 1; min-width: 0 }`. **Defect 4**
  (`Revert` bare): `class="btn-secondary"` + `.filters a.btn-secondary` carries
  the button's box from the same tokens (also used by Retry, phone step
  included). **Defect 5** (47px, handed over by 02): `.filters-row` grid with
  `auto minmax(0, 1fr)`, controls in `.filters-row-controls`. **Defect 6**
  (clipped placeholder): `placeholder="folder or address"`, inputs `flex: 1 1
  8rem` at desktop and `flex: 1 1 100%` below 48rem.
- **One deviation to review.** The ticket prescribes `auto minmax(0, 1fr)` per
  row *and* one x for every control on every row; those contradict, because each
  row is its own grid and `auto` measures `If` and `Then` separately (measured
  fixture: If row 55.2 vs Then row 80.7, 25.5px apart). Kept the prescribed grid
  and gave the caption one stated width (`width: var(--control-height)`), so the
  `auto` track resolves identically in both rows. No new token, no literal.
- **Measured with PIL** (`ticket-08-shots/`): 1440 ink widths, Script name input
  vs textarea **921 / 921** (was 467/909 on the phase-0 capture; audit 475/1152)
  — `filters-usable-fixture-1440x2200.png`; 390 the same pair **347 / 347** and
  the `Then` select **82 vs 82 = 0px** against the target input (was 47px, 81 vs
  34) — `filters-usable-fixture-390x3400.png`; Scripts row spans 922 of a 948px
  panel; action row 36px/36px/36px at 1440 and 44px each at 390; Retry 62×36 at
  1440 and 62×44 at 390. The usable branch is a **static fixture** of the
  handler's render (real markup, real `app.css`, scripts stripped) because
  `:4190` is closed — not a served page.
- **What the served page shows now** (:8082, this tree): back link, `Filters`,
  the hint, *"The filter server could not be reached. Please try again."* and one
  boxed `Retry` — nothing else; a PIL ink-band scan finds no picker, name field,
  `Server SIEVE:` or builder. It is the **error** branch (`filters-unavailable`
  needs a build with no store). Images `filters-1440x900-light/dark.png`,
  `filters-390x844-light/dark.png`, plus 820 and 3072 (`no horizontal overflow`).
- **Red probes:** `TestFiltersRendersOneState/unreachable` reproduced all six
  contradictions + missing Retry before the handler change;
  `TestFiltersActionsAndRowsShareOneControlColumn` failed on the class, on
  `rows=2 columns=0` and on the placeholder;
  `TestAppCSSFiltersFieldsFillTheirPanels` failed on all three missing rules;
  `TestAppCSSFiltersRowsShareOneControlColumn` failed on the missing grid and
  `.filters-row-controls`.
- **NOT MEASURED:** the usable branch on a live server; the
  `filters-unavailable` branch in a browser; a forced save/compile error;
  hover/focus; the dark usable branch; any htmx swap.
- **Gate:** `go test ./internal/server/` 0 · `gofmt -l .` 0 (no output) ·
  `CGO_ENABLED=0 go build ./...` 0 · `go vet ./...` 0 · `go test ./...` 0 (30
  packages). The suite's first run exited 1 on
  `TestFixtureCorpusSeedAndReset` because `test1`'s INBOX held a stray
  *"shots sent-view probe 144516"* message left by another lane's `shots` run;
  that probe message was expunged and the clean run above is the record. After
  the gate: `scripts/seed-mail.sh test1` appended 50 fixtures, IMAP
  `SELECT INBOX` → **50 EXISTS**.
- Full pass notes: [`../../ui-audit/ticket-08-pass.md`](../../ui-audit/ticket-08-pass.md). `**Status:**` left `open`.

### Follow-up pass — review findings closed (handler P1 + five P2, CSS notes)

- **P1 policy: a write never renders without the text the user submitted.** Two
  rules. (1) `beginFilterWrite` echoes the submitted `content` into
  `filtersPage.Script` and sets a new `Submitted` flag, and (2) when its `Load`
  failed it **stops before dialing the write** and renders the load error
  (`role="alert"`), the boxed **Retry**, and the submitted name + script in a
  `.filters-draft` form that re-submits to `/filters/save` without JS ("Save
  again"). So the no-list render carries the text instead of a `Loaded=true`
  list, and no write error can overwrite the load error. Why this shape: with
  no readable list the page cannot state a script's fate truthfully — it does
  not know whether the script exists, what it compiled against, or what the
  list looks like afterwards — so the honest state is "we could not read the
  server; nothing was checked or saved; here is your text". Both recoveries
  (Retry = fresh load, Save again = re-POST) are real URLs/forms and work with
  no JS. The draft branch keeps the one-truthful-state rule: it renders no
  picker, no `(no scripts yet)`, no `placeholder="vacation"`, no `Server SIEVE:`
  cap and no builder.
- **P2-1 (stale error) — fixed at the source.** `reloadFilters`' success branch
  now clears `page.Error`. The reviewer's safety claim was verified by reading
  every path that sets a write error: `handleFilterSave` (name-nil, store error),
  `handleFilterCheck` (store error), `handleFilterActivate`/`handleFilterDelete`
  (store error) and `handleFilterBuild` (generate/unknown-action) all render and
  return *before* any `reloadFilters` call; only success paths reload.
- **P2-2 (two dials) — short-circuited (preferred option).** A dead store now
  costs **one** dial per write, not two: `beginFilterWrite` returns `false` with
  the load error rendered. Consequence stated for the record: a store that
  recovers mid-request is no longer saved through that request — the user saves
  again, which is one click and cannot discard the text.
- **P2-3 (dead errors) — deleted.** The four `if s.filters == nil { page.Error =
  "Filter editing is unavailable." }` blocks are gone from save/check/activate/
  delete; the `filters-unavailable` notice is the only no-store message. A `true`
  return from `beginFilterWrite` now implies a wired store and a loaded list
  (documented on the function), so the nil guards were unreachable.
- **P2-4 (test gaps) — closed.** (a) `TestFilterWritesKeepTheSubmittedScript-
  WithAnUnreadableStore` (save/check/build subtests) sets `loadErr` and asserts
  the submitted text, the draft form, the alert and Retry, the *absences* above,
  `loadCalls == 1` and that no write reached the store; (b) the `unavailable`
  subtest now asserts `filters-error` and `>Retry<` are absent; (c)
  `TestReloadFiltersClearsAStaleError` pins that a successful reload clears a
  stale error and installs the fresh list, and `TestFilterActivateAndDelete` now
  asserts the activated re-render shows the notice over the loaded picker and no
  `filters-error`. `fakeFilterStore` gained a `loadCalls` counter.
- **P2-5 (shots index) — fixed.** `ticket-08-shots/index.md` gained a "Static
  fixtures (not served pages)" section with the two
  `filters-usable-fixture-*.png`.
- **`.filters-delete` measured, and it was bare — boxed now.** Same harness as
  the pass (static fixture of the handler's usable render + real `app.css`,
  `chrome-headless-shell`, `getBoundingClientRect` dump): **before** Delete =
  x 1135.3, **45.7 × 22.5 at y 183.1** beside Activate **90 × 36 at y 176.4** —
  a bare link, baseline-shifted off the row's centre; the reviewer was right.
  The phase-0 "identically boxed" reading does not hold for this tree's markup
  (Delete is an anchor since the delete-confirmation work, not a button).
  **After** giving the anchor the same class as Revert/Retry
  (`class="filters-delete btn-secondary"`, boxed by `.filters a.btn-secondary`
  from the same tokens, no new colour or radius): Delete = **71.7 × 36 at
  y 176.4**, the same height and line as Activate; @390 it is **71.7 × 44**,
  wrapping to line 2 as before. Pinned by
  `TestFiltersActionsAndRowsShareOneControlColumn`.
- **CSS notes.** `.filters-activate { display: inline-block }` **deleted** (inert
  as a flex item, no test referenced it). `.filters-picker { flex-wrap: wrap }`
  **deleted** after measuring both ways at 390 and 1440: the full rect set is
  identical with and without it (picker 250 × 44 @390, 744.3 × 36 @1440, select
  162.9 / 657.1), because `min-width: 0` + `flex: 1` let the select shrink
  instead of wrapping — vestigial. `width: var(--control-height)` and
  `flex: 1 1 8rem` left as reviewed. Ticket wins re-measured after the change:
  name input and textarea both 922px at x 259 @1440 and 348px at x 21 @390; the
  If/Then control columns both x 82 @390 (0px); Check & save / Check / Revert
  all 36px high @1440 and 44px @390.
- **Red probes (each named; run by restoring the reviewed handler/template over
  this pass's files, then putting them back).**
  `TestFilterWritesKeepTheSubmittedScriptWithAnUnreadableStore` fails on all
  three subtests with the old code: `Your submitted script is kept below`,
  `action="/filters/save"`, `value="work"`, `keep;\nstop;\n` and `>Save again<`
  all missing, `load called 2 times, want 1`, `a write reached the unreadable
  store: saves=1`. `TestReloadFiltersClearsAStaleError` fails with "the stale
  error survived a successful load".
  `TestFiltersActionsAndRowsShareOneControlColumn` fails on "Delete is a bare
  link beside the boxed Activate". The new `unavailable` absences cannot go red
  against the previous markup (that branch already rendered neither fragment) —
  it is a tightened assertion, not a behaviour change.
- **Gate (required order).** `go test -count=1 ./internal/server/` → **0**;
  `gofmt -l .` → **0**, no output; `CGO_ENABLED=0 go build ./...` → **0**;
  `go vet ./...` → **0**; `go test -count=1 ./...` → **0** (30 packages,
  `tests/integration` included, 49.1s). Immediately after:
  `scripts/seed-mail.sh test1` → "appended 50 fixture messages"; IMAP
  `SELECT INBOX` → **50 EXISTS**.
- **NOT MEASURED:** the new draft branch in a browser (it needs a failing
  `Load` plus a submitted form; tests cover its markup only); the usable branch
  on a live server (ManageSieve `:4190` closed — fixture only); dark usable
  branch; hover/focus; any htmx swap. `**Status:**` left `open`.

### Close-out — 2026-11-19 (resolved)

- **State policy (the heart of the ticket).** The page renders **one** of three
  mutually exclusive branches, keyed on a new `filtersPage.Loaded` that only
  `reloadFilters` sets: `!Available` → one quiet `filters-unavailable` notice;
  store wired but `!Loaded` → `role="alert"` error plus a boxed **Retry**;
  `Loaded` → the editor. Keying on `Loaded` rather than `Error` is deliberate: a
  failed **save** also sets `Error`, but the store answered — the list is known
  and the user's script is still fixable, so keying on `Error` would have
  discarded the editor and the text with it.
- **The four contradictions are now structurally impossible, not merely
  absent.** The picker, the `(no scripts yet)` option, `placeholder="vacation"`
  and the `Server SIEVE:` cap live only inside the `Loaded` branch of a single
  if/else chain, so no error notice can ever render beside a script-name
  affordance or a "none advertised" extension line.
- **Geometry wins (numbers from the capture harness).** Field widths **922/922**
  (Script name input / textarea) at 1440 and **348/348** at 390 — were
  **475/1152**. The If/Then control columns both at **x 82** at 390: the **47px**
  hand-off from ticket 02 is closed at **0px**. The Scripts row spans **922 of
  948px** of its panel. Placeholders render whole (clipped → `folder or
  address`, `flex: 1 1 8rem` / `100%`).
- **The P1 the reviews caught.** With a failed load *plus* a failed write, the
  old path overwrote the load error, rendered the `!Loaded` branch, and
  **silently discarded the user's typed script**. Fixed by making
  `beginFilterWrite` echo the submitted content (`page.Script` + `Submitted`)
  and **stop before dialing the write** when the load failed, rendering a draft
  branch: alert + boxed Retry + a real `<textarea>` holding the text + a no-JS
  "Save again" form. A dead store now costs **one** dial per write instead of
  two. Trade-off recorded: a store that recovers mid-request is not saved
  through that request — the user retries, and the text cannot be lost.
- **The other four P2s, and where they landed.** Stale error cleared in
  `reloadFilters`' success branch (the safety argument — every write-error path
  renders before any reload — verified by reading the code); the four dead
  `page.Error = "Filter editing is unavailable."` assignments deleted; test gaps
  closed (`TestFilterWritesKeepTheSubmittedScriptWithAnUnreadableStore`,
  symmetric `unavailable` absences, `TestReloadFiltersClearsAStaleError`); the
  two `filters-usable-fixture-*.png` recorded in `ticket-08-shots/index.md` as
  static fixtures.
- **`.filters-delete` measured by capture, not grep.** **45.7 × 22.5 at y 183.1**
  (a bare, baseline-shifted link) → **71.7 × 36 at y 176.4**, boxed from the same
  tokens via `btn-secondary`. Recorded explicitly: this **contradicts** the
  phase-0 visual audit's "REFUTED" verdict that Activate and Delete rendered
  identically. Direct measurement is the authority here — Delete has been an
  anchor since the delete-confirmation work, so the audit's "already identical"
  reading does not hold for this tree.
- **Standing limit: the draft branch's pixels are NOT MEASURED.** Neither the
  served app (manageSieve `:4190` closed) nor a static fixture can produce
  load-failure plus a submitted form, so that branch is **markup-test-pinned
  only** — tests assert its text, form, alert and Retry, and the editor-fragment
  absences; nothing asserts its geometry.
- **Gate (exit codes).** `go test -count=1 ./internal/server/` → **0**;
  `gofmt -l .` → **0** (no output); `CGO_ENABLED=0 go build ./...` → **0**;
  `go vet ./...` → **0**; `go test -count=1 ./...` → **0** (30 packages,
  `tests/integration` included, 49.1s). Post-seed: `scripts/seed-mail.sh test1`
  → "appended 50 fixture messages"; IMAP `SELECT INBOX` → **50 EXISTS**. The
  suite was not re-run for the checkpoint commit (root `go test ./...` expunges
  test1's INBOX for no evidence gain).
