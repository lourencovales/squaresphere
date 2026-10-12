# 05: Calendar hour grid with drag-to-move and drag-to-resize

**Type:** task
**Blocked by:** —
**Status:** resolved

The day and week views are list-in-cell grids: an event is a row in the day's
list, and the only way to change a time is the edit form. This ticket gives them
a real hour grid with direct manipulation — the last substantial calendar UI
item from the v0.5 deferred list.

## Work

- **Hour grid** for the day and week views: a time axis, events positioned and
  sized by their start/end, all-day events in a separate band, overlapping
  events laid out side by side. Local-midnight windows and DST-correct placement
  stay as they are (the v0.5 views already get this right; do not regress it).
- **Drag to move** and **drag to resize** an event, snapping to a sensible
  increment. On drop, persist the change (the existing save path, so `SEQUENCE`
  and the invitation rules are reused) and re-render.
- **Accessibility and no-JS**: the grid must not be the only way in. Keep the
  create/edit form and the existing cell-click path working, and give the grid
  keyboard reachability; a drag is an enhancement over the form, not a
  replacement.
- **CSP**: no inline script (the app-global policy is `script-src 'self'`); the
  interaction goes in a `static/` script.
- Browser harness: extend `tools/browser-smoke` so the drag path is exercised
  and the persisted time is asserted.

## Acceptance criteria

- Day/week events render at their true position and height, including across a
  DST transition day.
- Dragging and resizing persists the new times (verified in the browser
  harness), and an invitation-bearing event still follows the ticket-07/08 rules.
- The form path still works with the grid present, and the grid is keyboard
  reachable.
- Month and agenda views are unchanged.

## Verification

- Unit tests for the placement/layout maths; the browser harness for the
  interaction; independent `reviewer` pass.


## Resolution

Commits `fdbcb6f` and `cca40f3` on `v0.8-05`, merged into `v0.8` (`cab1885`),
plus harness fixes `adaee09` and the loop-bound fix on top.

Day and week views render a real hour grid: the time axis steps one real hour
(so spring-forward skips 02:00 and fall-back repeats 01:00), and an event is
placed by the elapsed fraction of its column's local-midnight window, so a 23- or
25-hour DST day is exact. Events are dragged to move and dragged by a bottom
handle to resize, snapping to 15 minutes, and the same moves are available from
the keyboard with focus restored to the moved block across the htmx swap (htmx 4
dispatches `htmx:after:swap`, the colon form). The change persists through the
existing save path, so SEQUENCE and the invitation rules still apply; the grid is
an enhancement, not a replacement — the form and cell-click paths still work and
the grid degrades cleanly without JavaScript. Month and agenda views are
unchanged. `GridBlocks` are only built for the views that render them.

Independent server-side and client-side reviews both passed with no blockers.
The browser gate then earned its place: `CALENDAR-GRID` failed on its first real
run, and the two causes were **both in the new check, not the grid** — a create
that navigated away before the asynchronous save landed (so the block probe
polled a page that predated the write), and `chromedp.KeyEvent("ArrowDown")`,
which types the nine letters rather than pressing the key because chromedp
encodes special keys as single runes. With those fixed the check exercises the
drag (+3600 s), the resize (+3600 s) and two keyboard moves (+900 s each) with
focus retained across both swaps. The live run is **18 PASS / 2 SKIP, exit 0**.

Known cosmetic limitation: a week containing a DST transition shares one axis
built from the week's first day while each column draws its own real-duration
lines, so its labels can sit ~4% out of step with that column (blocks are placed
correctly). Recorded in ticket 06.
