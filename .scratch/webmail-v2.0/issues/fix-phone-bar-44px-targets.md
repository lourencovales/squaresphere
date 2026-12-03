# Fix: every app-bar destination gets a 44px hit box on a phone

**Status:** resolved
**Lane:** 2.0 design pass — the triage's last outstanding small item
**Commit:** `20299d9`
**Ruling source:** triage §"State at the time of the decisions" (the paragraph
left outstanding after decisions 1-10)

## The problem

At 390 the phone bar held five destination labels about 22.5px tall beside a
44×44 account control: two of the six things on the bar were thumb-sized and five
were not. The primary navigation — the one control a phone user reaches for on
every screen — was the hardest thing on the bar to hit.

## The constraint that was not open

Bringing the links to 44px must not wrap the bar to two rows or change its 61px
height. The target size and the bar's geometry were both constraints, and neither
may be traded for the other (ticket 08b had just bought the one row).

## What landed

`20299d9` (`fix: give every app-bar destination a 44px hit box on a phone`). Each
link takes the control scale's touch step as its **block** size and centres its
own label, in the block the rest of the bar's phone rules live in. The links take
no inline padding on purpose: the row's fit is inline (labels plus gaps in the
track at 390), so block size is the only axis with room, and the bar's height is
already the account control plus its inset.

Measured, links painted:

| viewport | shortest link | bar | rows | overflow |
| --- | --- | --- | --- | --- |
| 390×844 | 44.00 | 61.00 | 1 | 0 |
| 360×640 | 44.00 | 61.00 | 1 | 0 |

Red first, with the harness's own words: "at 390x844 the shortest destination link
is 22.5px tall, under the 44px touch floor; only the account control is 44x44".

The probe grew the assertion that measures it: `MinDestination` is the shortest
link's `getBoundingClientRect().height` — not a class, not a computed value —
asserted at both phone widths, plus the bar's 61px so a taller link cannot grow
the row and a wrap cannot hide as a height change.

## Deferred

- Desktop targets were not changed; the constraint was a phone one.
- The bar's destinations are text labels at 390, not glyphs. That was never ruled
  on; nothing here changes it.

## Files touched

`static/app.css`, `tools/browser-smoke/cmd/smoke/main.go`.
