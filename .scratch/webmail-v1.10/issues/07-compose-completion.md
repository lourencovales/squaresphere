# 07: Compose surface completion

**Status:** open
**Type:** task
**Blocked by:** 01, 02

Compose is the one surface with no exit and the one surface whose widget does
not look like one. At 390px it opens with no "Back to mail" link — settings,
filters and calendar all have one — and offers only "Save draft" and "Send", so
the only escape is browser-back
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) "Not in the
list" item 5). Its attachment row is a browser-native file input, 35px tall with
a 22px inner "Choose Files" button inside the input's own border at phone width
(same source, item 6; the desktop rendering is measured as a double box with a
different font weight from every other control,
[`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
"Not in the list" item 4). And feedback has no reserved track: the uploading
line and the status block are inserted between the form and the footer, so the
page moves when a request starts or finishes.

01 and 02 already give compose its panel chrome and its one field primitive;
this ticket keeps only what is compose-specific. It touches the reader
(`compose-reply`) but may not be accepted from a reader screenshot — that view is
not in the baseline ([`../spec.md`](../spec.md) "Scope decisions").

## Design

- **One exit, the shared one.** `#compose` gains
  `<a class="section-back" href="/mail" hx-get="/mail" hx-target="#main"
  hx-swap="innerHTML" hx-push-url="true">Back to mail</a>` as its first child,
  above the `h2`, using 01's `.section-back` placement rule. The link targets
  `#main` rather than `#mail-pane` so it works on the whole-page render, which
  has no pane; the htmx fallback documented in the `compose-sent` comment
  applies to the sent section only and is not needed here.
- **The attachment control is a control.** `.compose-file-control` keeps its
  token paint and takes `min-height: var(--control-height-touch)` inside the
  48rem query, and `::file-selector-button` takes
  `min-height: calc(var(--control-height-touch) - 2 * var(--space-1))` with
  `border-color: var(--border-control)` on both the input and the inner button,
  so the box is 44px, the inner button is not a second frame, and the text sits
  on the same baseline as the text fields above it. No new colour token: the
  existing `--surface-muted`/`--border-control`/`--control-bg` pairs are already
  in `TestAppCSSTokenContrast`'s role table.
- **Two reserved tracks.** `#compose-status` takes
  `min-height: var(--control-height)` and `margin: 0`, and compose's uploading
  line reserves the same height, so the actions row and the footer do not move
  when a status appears or clears. The generic indicator toggle
  (`visibility` instead of `display`) belongs to 06 and is not restated here;
  this ticket adds only the reserved heights.
- Compose's one-measure budget is fixed by `composeMeasureDecls`: the section may
  state exactly one `max-width` (`--measure-form` on `.compose`), so none of the
  rules above may add a second measure.

## Acceptance

- Template test (in `internal/server/compose_internal_test.go`, alongside
  `TestComposeTemplateKeepsTheMeasuredSection`): the `compose` define block
  contains `class="section-back"` and the link appears before `<h2
  id="compose-title"`; it also contains `class="section-back"` inside the
  `compose-reply` render (the same partial path), so both entry points exit.
- `internal/server/compose_css_test.go`: `TestAppCSSComposeFileControlIsAControl`
  asserts `cssRule(t, css, ".compose-file-control")` still carries the three
  token declarations the existing test pins, and that
  `phoneRule(t, css, ".compose-file-control")` contains
  `min-height: var(--control-height-touch)`; and that
  `.compose-file-control::file-selector-button` contains the computed inner
  height. `TestAppCSSStylesComposeSurface` and
  `TestAppCSSComposeRhythmFromTheLadder` pass unchanged or are co-edited in the
  same change with the new declarations named in the diff.
- `TestAppCSSComposeSitsOnTheFormMeasure` passes unchanged: the section still
  states exactly one measure (`composeMeasureDecls(section) == 1`).
- Same file: `TestAppCSSComposeReservesTheStatusTrack` asserts
  `cssRule(t, css, "#compose-status")` contains `min-height: var(--control-height)`
  and that the uploading rule states a `min-height`.
- Rendered: re-capture `compose-390x844-light.png` and read it — the new
  "Back to mail" link is the first ink on the page, the attachment row is 44px
  tall with a single border, and its inner button's ink height is ≥ 36px.
  Re-capture `compose-1440x900-light.png` — the attachment row is no longer a
  double box (one border, one control fill).
- Rendered: a forced upload in progress at 1440×900 (`compose-1440x900-*-state.png`,
  recorded in `## Comments`) leaves "Save draft"/"Send" at the same y as the
  idle capture (difference 0px). No baseline shows this state; that is stated.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`templates/partials/compose.html`, `static/app.css`,
`internal/server/compose_css_test.go`, `internal/server/compose_internal_test.go`.

## Comments

- No passes yet.
