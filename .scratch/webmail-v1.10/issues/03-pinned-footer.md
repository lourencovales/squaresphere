# 03: Pinned footer

**Status:** open
**Type:** task
**Blocked by:** 01

The footer — the mode-bar band plus the connectivity line — sits in normal flow
directly under the content, so a short page ends in a void: the mode band starts
at y 446 of a 900px viewport on contacts (388px of blank page below the footer),
y 567 on search (529px) and y 309 on login (552px, with login's card top-anchored
at y 31 rather than centred). Band height is 44px on every desktop page measured
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) item 8 and
"Not in the list" item 3). Login is the one page with no band, only the 1px rule
and the "Online" strip.

The maintainer has accepted pinning the footer to the viewport bottom as a
design decision, recorded in [`../spec.md`](../spec.md) "Scope decisions" and not
re-opened here. This ticket implements that decision and nothing else: the
footer's contents, tone and composition stay as v1.9 left them (ADR-0018
decision 5, `TestLayoutRendersTheModeBarInTheFooter`).

## Design

- `.app-footer` takes `position: sticky; bottom: 0`, keeping the declaration
  block test `TestAppCSSKeepsTheFooterInFlow`
  (`internal/server/assets_test.go:924`) pins (`border-top`, `background:
  var(--bg)`, `color: var(--text-muted)`, `font-size: 0.8rem`,
  `env(safe-area-inset-bottom)`). That test bans `position:` outright, so it is
  co-edited in the same change and renamed
  (`TestAppCSSPinsTheFooterToTheViewportBottom`): it keeps the five token
  assertions and every other ban (`z-index`, `box-shadow`, `inset:`, `top:`),
  and adds `position: sticky` + `bottom: 0`.
- Sticky needs a taller-than-viewport body to stick inside: `body` becomes
  `display: flex; flex-direction: column; min-height: 100vh`, and `#main` takes
  `flex: 1 0 auto` so a short page's content box fills the viewport and the
  footer comes to rest at its bottom. No `position` on `#main`, no `z-index`
  anywhere: `TestAppCSSDocumentsStackingOrder`
  (`internal/server/login_css_test.go:85`) asserts the sheet holds *exactly* four
  `z-index` values, so a fifth fails the gate — this ticket must add none, and if
  one ever proves necessary the same commit updates that test's documented stack.
- The footer stays full-bleed and uncapped: `TestAppCSSShellIsCappedAndCentred`
  fails if `.app-footer` grows a `max-width`, and the shell cap must stay on
  `#main` alone.
- The phone bulk-action bar remains the only *fixed* bottom layer. The existing
  `body:has(.bulk-actions:not([hidden])) .app-footer` clearance rule
  (`static/app.css`, pinned by `bulk_css_test.go:141`) is kept as-is, so the
  docked bar and the footer never occupy the same band.
- **Assumption to state, not to assume away:** the baseline captures are
  full-page, so sticky behaviour, paint order against the fixed phone bar, and
  `env(safe-area-inset-bottom)` handling are unobservable in this phase's
  evidence ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
  "Fixed viewports only"; [`../spec.md`](../spec.md) "Open questions" 4). The
  implementer records the resolved behaviour in `## Comments` and 04 re-measures
  the 390px fold after this lands. If the sticky footer paints over the docked
  bulk bar, that is a defect this ticket owns, not a follow-up.

## Acceptance

- `internal/server` footer test (co-edited, assets_test.go):
  `cssRule(t, css, ".app-footer")` contains `position: sticky` and `bottom: 0`,
  and still contains the five declarations it pins today; the ban list keeps
  `z-index`, `box-shadow` and `inset:`.
- New assertion in the same file: `cssRule(t, css, "body")` contains
  `display: flex`, `flex-direction: column` and `min-height: 100vh`; and
  `cssRule(t, css, "#main")` contains `flex: 1 0 auto` (the two declarations that
  make the footer reach the viewport bottom).
- `TestAppCSSDocumentsStackingOrder` passes unchanged — still exactly four
  `z-index` values, unmatched in the header's `Stacking:` note.
- `TestAppCSSActionBarIsFixedAboveTheSafeAreaOnMobile`
  (`bulk_css_test.go:101`) and the `body:has(.bulk-actions:not([hidden]))
  .app-footer` clearance rule pass unchanged.
- Rendered: re-capture at 1440×900 light and read the footer's top ink edge off
  `contacts-1440x900-light.png`, `search-1440x900-light.png` and
  `login-1440x900-light.png`; on each, the connectivity line's bottom must sit
  within 1px of y = 900 (today the band starts at y 446 / 567 / 309, leaving
  388 / 529 / 552px of blank page —
  [`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md)
  "Not in the list" item 3). The capture is a viewport shot, not full-page, or
  the measurement cannot be made — say which and attach it. **The tool today
  cannot make one:** `cmd/shots` captures with `chromedp.FullScreenshot`
  (`tools/browser-smoke/cmd/shots/main.go:373`) and has no viewport mode, so if
  that mode has to be added, the tooling edit lands through ticket 12's lane
  (the nested `tools/browser-smoke/` module is 12's file target, not this
  ticket's) and the change is recorded in this ticket's `## Comments` —
  named there with the flag it adds. Until it exists, the criterion is met by
  the full-page capture plus the structural footer assertions above, and the
  substituted evidence is stated, not papered over.
- Rendered: on `mail-1440x900-light.png` (a page taller than the viewport) the
  footer is *not* painted over the first 900px of content: the mode band's ink
  stays below the last row's ink.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`templates/base.html`, `static/app.css`, `templates/partials/mode-bar.html`,
`internal/server/assets_test.go` (co-edit), `DESIGN.md` (not here — 11).

## Comments

- No passes yet.
