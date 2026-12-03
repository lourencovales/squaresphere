# 07: One home for every compose route

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 03
**Scope doc:** `.scratch/recon/one-composition-scope.md` §2.2 (the compose
family). Recon artefacts are not committed.

## Problem, in the reader's terms

The seven compose routes were two different documents. Each rendered a page of
its own on a plain GET and a pane's content on an htmx swap, and the draft
autosave carried its own non-htmx branch — so a compose opened by a click, a
compose reached by a typed URL and a compose restored from history were three
renderings of one form, and only the click-landing one looked like part of the
app.

## What landed

Commit **`de545d6`** (`compose: one home for every compose route`).

- `internal/server/compose.go`, `reply.go`, `compose_draft.go` — `/compose`,
  `/compose/reply`, `/compose/reply-all`, `/compose/forward`, `/compose/draft`,
  `/compose/draft/resume`, `/compose/draft/discard/confirm` all render the mailbox
  page with the form in `#mail-pane` on every entry path. The form itself is
  unchanged; it is the pane's content now.
- Swap sites name the region they replace and never the page: the toolbar's
  Compose button selects `#mail-pane` (`outerHTML`); the autosave POST and Send
  select `#compose-status`; the draft region's own actions select
  `#compose-draft`; Resume draft and "Compose another message" select
  `#mail-pane`. Nothing selects `#main`.
- `internal/server/composition_internal_test.go` loses its seven compose
  divergence records in the same commit, and the deletion was **proven**: making
  one compose route answer a swap with a fragment again fails
  `TestEverySurfaceRendersOneComposition` on `/compose` ("0 main#main",
  "0 header.app-bar", "no #mail-pane for the swap site's hx-select").
- Four new compose goldens plus the mail-page goldens (whose only change is the
  toolbar button's swap attributes), captured with `-update-render-baseline`.
- The geometry probe's section selector follows the route into the pane
  (`#main > section.compose` → `#mail-pane > section.compose`).

## Acceptance, as checkable statements

- Ticket 01's rows pass for all seven compose routes on all three entry paths.
- The draft autosave still targets `#compose-status` / `#compose-draft` only.
- The browser caret probe `COMPOSE-CARET` types into the body, lets the autosave
  land, and asserts value, `activeElement` and `selectionStart` are unchanged.
  (This probe is also the measurement that **withdrew** ticket 02's "a widened
  swap always loses the caret" claim; see `03-one-document-one-branch.md`.)
- Zero divergence records remain — this is the commit that empties the table.

## Geometry debt reported, not absorbed

`geometry -check` was **248/276** at this commit and the baseline was not
regenerated. Twelve `/compose` metrics move because a pane compose takes the
pane: `content-fill` 67.5% → 78.5% at 1440, `content-left` 247 → 302px, so the
editor is *wider* (1104px at 1440, 2224px at 2560) against a 972px capped column
before, matching the mailbox's own full-width measure. Sixteen further failures
were `/mail/search`, already red on `main` since `ed4dedf` landed without a
baseline update. The re-baseline covering both is a separate commit.

## Also in the commit

A stale message string in `internal/server/page_shell_css_test.go` named
`partials/search-page.html` while reading `partials/search.html`.

## Deferred

- The geometry re-baseline (`geometry-rebaselines.md`).
- The compose form's own layout defects — three field widths and Send below the
  fold — which the design pass ruled on separately
  (`decision-06-compose-one-measure.md`).

## Files touched

`internal/server/compose.go`, `internal/server/reply.go`,
`internal/server/compose_draft.go`,
`internal/server/composition_internal_test.go`,
`templates/partials/compose.html`, `templates/partials/mail.html`,
`internal/server/testdata/golden/*.html`,
`tools/browser-smoke/cmd/geometry/main.go`,
`internal/server/page_shell_css_test.go`,
`tools/browser-smoke/cmd/smoke/main.go`.
