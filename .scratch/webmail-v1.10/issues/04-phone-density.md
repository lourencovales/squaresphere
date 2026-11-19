# 04: Phone density

**Status:** open
**Type:** task
**Blocked by:** 01, 02

At 390px the mailbox spends 345px — 41% of the 844px viewport — on chrome above
the first row: a 58px title card, a 68px folder card, a ~110px filter card (whose
44px input duplicates the search surface) and the "50 messages" line
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 7 and
"Not in the list" item 2). Only ~11 of 50 rows are reachable in the fold. The
rows themselves are not the problem here — their pitch and tracks are pinned and
belong to 05; this ticket reclaims the space above them.

Two facts bound the work. No capture shows the fold as it scrolls: the phone
images are full-page, so the 844px arithmetic is extrapolated from the measured
44px row pitch ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
"Full-page, not above-the-fold"). And the bulk-action bar is not baselined — no
capture has a selection made — so nothing here may claim a rendered check of it
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 4).

## Design

- The filter card stops duplicating the search surface at phone width:
  `.quick-filter-label` (the "Filter" caption and its 44px `type="search"`
  input) is `display: none` inside the 48rem query, with a source comment
  naming search as the text-search surface on a phone. `.quick-filter-chips`
  keeps its pinned one-row scrolling treatment
  (`TestAppCSSQuickFilterChipsScrollAtPhoneWidth` must pass unchanged), so the
  filter block becomes one chip row instead of a caption + input + chip row.
- The title card compresses to a control-height row: `.mail-toolbar`'s phone
  declaration block trades its literal `gap: 0.4rem 0.5rem` and
  `padding: 0.4rem 0.5rem` for ladder rungs (`var(--space-1)`,
  `var(--space-2)`) and takes `min-height: var(--control-height-touch)`, so the
  58px card is a 44px one with Compose and Menu on it.
- The folder card's strip and its quota become one row: `.folder-pane` gets
  `display: flex; align-items: center; gap: var(--space-2)` at phone width,
  `.folder-list` takes `flex: 1 1 auto; min-width: 0` (it already scrolls
  horizontally) and `.folder-quota` takes `flex: 0 0 auto; margin-top: 0;
  flex-direction: row` so "Quota unavailable" is a trailing muted segment of the
  strip instead of a third line under it. `.folder-pane`'s phone padding
  `0.25rem 0.4rem` and `.folder-list`'s phone `gap: 0.35rem` become ladder rungs
  in the same edit, so no new raw rem enters the phone query.
- The count line and the list header keep their place and their spacing
  (`.list-header` is pinned by `TestAppCSSMailSurfacesSpaceOnTheLadder`); the
  row pitch (`2.75rem`), the density blocks and every row track are untouched —
  `TestAppCSSAutoDensityDeclaresNothing` and `TestAppCSSDensityAdjustsOnlyThePitch`
  must pass unchanged.
- The search page's phone block gets the same treatment where it costs a text
  row (its `.search-form` fields collapse to `.field` in 02); no new
  breakpoint and no second width query — everything lands inside the existing
  `@media (max-width: 48rem)` block, which `phoneRule` reads.

## Acceptance

- New tests in `internal/server/mail_density_css_test.go`, using `phoneRule`:
  `TestAppCSSPhoneHidesTheDuplicateFilterField` asserts
  `phoneRule(t, css, ".quick-filter-label")` contains `display: none`;
  `TestAppCSSPhoneCompressesTheChrome` asserts `phoneRule(t, css,
  ".mail-toolbar")` states `min-height: var(--control-height-touch)` and no
  `0.4rem`; `TestAppCSSPhoneFoldsTheQuotaIntoTheStrip` asserts
  `phoneRule(t, css, ".folder-pane")` contains `display: flex` and
  `phoneRule(t, css, ".folder-quota")` contains `margin-top: 0` and
  `flex-direction: row`.
- `TestAppCSSQuickFilterChipsScrollAtPhoneWidth`, `TestAppCSSAutoDensityDeclaresNothing`
  and `TestAppCSSDensityAdjustsOnlyThePitch` pass unchanged.
- Rendered: re-capture `mail-390x844-light.png` (light and dark, 390×844,
  `tools/browser-smoke`) and measure the ink of the first message row;
  its top edge must be at y ≤ 220 (today 345). Rows fully inside the 844px fold
  must be ≥ 14 by the 44px pitch (today ~11).
- Rendered: on the same capture, `.folder-quota`'s ink sits on the same line as
  the folder chips (one row, not two), and the filter block's height is at most
  one 44px chip row.
- No horizontal overflow at 390px: the capture tool's `scrollWidth` report stays
  clean, as it does today.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/mail.html`,
`templates/partials/message-list.html`, `templates/partials/search-page.html`,
`internal/server/mail_density_css_test.go`.

## Comments

- No passes yet.
