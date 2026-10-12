# 05: Calendar hour grid with drag-to-move and drag-to-resize

**Type:** task
**Blocked by:** —
**Status:** open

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
