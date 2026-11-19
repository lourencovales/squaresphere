# 08: Filters coherence

**Status:** open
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

- No passes yet.
