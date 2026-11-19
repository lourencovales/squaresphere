# Ticket 03 — pinned footer: implementation pass

**Status:** implemented, uncommitted (tree was clean at `34547e8`).
**Ticket:** `.scratch/webmail-v1.10/issues/03-pinned-footer.md` (Status stays
`open`; the reviewer resolves it).

## The change

Two files. No fifth `z-index`.

`static/app.css`

- `body` becomes the page shell: `display: flex`, `flex-direction: column`,
  `min-height: 100vh` (and keeps `margin`, `background`, `color`, `font`).
- `#main` takes `flex: 1 0 auto` and keeps `max-width: var(--shell-measure)` and
  `margin-inline: auto`, so the content row stretches and the shell stays capped
  and centred while the banner and footer stay full-bleed.
- `.app-footer` adds `position: sticky` + `bottom: 0`; its declaration block is
  otherwise unchanged (`border-top`, `background: var(--bg)`,
  `color: var(--text-muted)`, `font-size: 0.8rem`,
  `env(safe-area-inset-bottom)`).

The stretch is what closes the void: on a short page the footer's row lands on
the viewport bottom with no positioning involved. Sticky then keeps the band on
the bottom edge while a tall page scrolls. Sticky stays in flow and in paint
order, so it needs no stacking context — **`grep -c 'z-index:' static/app.css`
is still 4** (10 skip link, 2 cell date, 5 dragged event, 100 offline banner),
and `TestAppCSSDocumentsStackingOrder` passes unchanged.

`internal/server/assets_test.go`

- `TestAppCSSKeepsTheFooterInFlow` → `TestAppCSSPinsTheFooterToTheViewportBottom`.
  It banned `position:` outright, which this ticket supersedes by decision; it
  keeps its five token assertions and every other ban (`z-index`, `box-shadow`,
  `inset:`, top offset) and now requires `position: sticky` and `bottom: 0`.
- New `TestAppCSSShellFillsTheViewportAboveTheFooter`: `body` declares
  `display: flex` / `flex-direction: column` / `min-height: 100vh`, `#main`
  declares `flex: 1 0 auto` alongside the shell cap and centring, and neither
  declares a `z-index`.

Both were written first and failed against the unedited sheet.

## Rendered measurement

Captured from a build of this tree (`go build ./cmd/webmail`, served on
`127.0.0.1:8081`) with
`cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8081 -out /tmp/t03-final -pages login,contacts,search,mail`
— 32 images, 0 failed, no horizontal overflow. Measured with a PIL
background-differenced scanline pass (dominant colour as background, per-row
pixel count above tolerance).

| image | image H | footer band (rows) | band bottom → image bottom | ink bottom → image bottom | before (blank page below chrome) |
| --- | --- | --- | --- | --- | --- |
| `login-1440x900-light.png` | 900 | 867–899 | **0px** | 12px (y 887) | 552px |
| `login-1440x900-dark.png` | 900 | 867–899 | **0px** | 12px (y 887) | 552px |
| `contacts-1440x900-light.png` | 900 | 823–899 | **0px** | 12px (y 887) | 388px |
| `contacts-1440x900-dark.png` | 900 | 823–899 | **0px** | 12px (y 887) | 388px |
| `search-1440x900-light.png` | 900 | 823–899 | **0px** | 12px (y 887) | 529px |
| `search-1440x900-dark.png` | 900 | 823–899 | **0px** | 12px (y 887) | 529px |
| `login-390x844-{light,dark}.png` | 844 | 811–843 | **0px** | 12px (y 831) | — |
| `contacts-390x844-{light,dark}.png` | 844 | 811–843 | **0px** | 12px (y 831) | — |
| `search-390x844-{light,dark}.png` | 844 | 811–843 | **0px** | 12px (y 831) | — |

Band rows: the footer's 1px top rule sits at y 867 on login (no mode bar) and
y 823 on contacts/search (44px mode bar inside the band, above the rule); at
390px the mode bar is hidden, so the rule is at y 811 and the band is the
1px rule plus the connectivity line (33px). The band's bottom edge is the image's
last row in every viewport-height capture.

One number to keep honest: on `contacts-390x844-light.png` a
background-differenced scan against the *dominant* colour (which there is
`--surface`, the panel filling the page) marks the `--bg` band as ink from y 774
to the last row. The footer's own box starts at its rule, y 811 — the 774–810
rows are the bottom of the stretched content column, i.e. 37px of page
background between the panel's last ink (y 773) and the chrome. That is inside
the content column, not a void below the chrome, and the footer's box reaches
the image bottom.

The 12px between the connectivity glyphs' bottom and the image bottom is the
footer's own `0.4rem` bottom padding (6.4px, kept and pinned) plus line-box slack
under a 12.8px glyph. The **band** is on the viewport bottom within 0px; only its
ink stops 12px short. That is why the acceptance's "connectivity line's bottom
within 1px of y = 900" is reported as ink 12px / band 0px rather than as a single
number.

## Not measurable with the current tool

`mail`. `cmd/shots` captures with `chromedp.FullScreenshot`
(`tools/browser-smoke/cmd/shots/main.go:373`) and has no viewport mode, so
`mail-1440x900-*.png` is 1440×2477 and `mail-390x844-*.png` 390×2546 — where the
band sits inside a 900px or 844px viewport cannot be read from it. The image does
show the band is not painted over content: its 1px top rule is at y 2387 and the
band runs 2387–2476 to the image bottom, far below the first 900px.

Consequences that remain unproven and belong to 04's re-measure:

1. The band pinned over content while a tall page is scrolled mid-way (the
   accepted "tall pages scrolling normally beneath it" behaviour).
2. Paint order of the sticky band against the docked phone bulk-action bar. The
   compositional answer is in place and passes its pinned test — the clearance
   rule reserves the bar's height **inside** the footer's padding, so the
   connectivity text sits above the fixed bar and the two cannot share a band —
   but the pixels were not checkable in a full-page capture.

No viewport mode was added: `tools/browser-smoke/` is untouched (ticket 12's
closed lane).

## Gate (in order, on the final tree)

| step | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no output) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` | 0 |
| `scripts/seed-mail.sh test1` | 0 ("appended 50 fixture messages") |

Post-seed IMAP: `STATUS INBOX (MESSAGES 50 UNSEEN 50)` (verified with
`imaplib.IMAP4_SSL`, not `curl /mail`).

## Pinned rules checked

- `TestAppCSSShellIsCappedAndCentred` — unchanged, passing: `#main` keeps the cap
  and centring; banner and footer carry no `max-width`.
- `TestAppCSSDocumentsStackingOrder` — unchanged, passing: exactly four
  `z-index` values.
- `bulk_css_test.go:141` clearance rule — unchanged, passing.
- `--space-*`/token discipline: the new declarations add no raw rem/px, no
  `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`, no `!important`, no
  hand-set `letter-spacing`.

## Residual risks

- `min-height: 100vh` (not `100dvh`): on a mobile browser with collapsing URL
  chrome the band can sit ~60px below the visual bottom until the chrome
  settles. The ticket's acceptance names `100vh`, so that is what shipped; `dvh`
  is a one-line follow-up if 04 measures a gap at 390px on a real device.
- The sticky band overlaps the last ~77px of content mid-scroll on a tall page,
  which is the accepted decision's reading of "scrolling normally beneath it";
  if 04 reads it as content occlusion, the fix is to drop `sticky` and keep the
  flex layout alone (the void is closed either way).
