# The calendar event block is one anchor; pointer drag and resize removed

**Status:** resolved
**Commit:** `1524c82`
**Supersedes:** the drag, resize and keyboard-move half of task v0.8-1.5
**Lane:** 2.0 (blueprint task v2.0-1.9)

## The problem

The hour grid's event block was a `div` whose title alone was the link, with a
pointer-capture drag handler owning the rest of the box. That handler is what
swallowed a press on the title and caused the `fdbcb6f` click regression, and it
had been patched by deferring the capture past a move threshold — managing a bug
class instead of removing it.

## What landed

The block is one anchor over its whole box: a press anywhere opens the editor,
and Tab reaches it and Enter/Space activate it, all natively. Deleted with the
drag: the document pointer listeners, the move threshold, the pointer capture,
the suppress-click flag, the resize handle, the arrow-key delta handlers, the
post-swap focus restoration they needed, and the hidden save form they submitted
through. `static/calendar-grid.js` is gone; the grid loads no script at all.

## Checkable acceptance

- A press anywhere on an event block opens the editor, and Tab plus Enter/Space
  reach the same block (the `CALENDAR-GRID` smoke check, which now presses the box
  body and then Tabs to it).
- `static/calendar-grid.js`, the pointer capture, the resize handle and the
  keyboard move/resize handlers are gone.
- The hour grid's time axis and DST-exact placement are unchanged, and the form
  and cell-click paths still work without JavaScript.

## Deferred / consequences

- **Dragging and resizing are gone as features.** The v0.8 acceptance criterion
  that promised them is superseded by this commit, and the blueprint was corrected
  to say so at `921ba5e`. A reader finding the old criterion should read this file.
- The rescheduling the drag used to offer is now the editor's own date/time
  fields; nothing else was added to replace it.

## Files touched

`templates/partials/calendar.html`, `static/app.css`,
`static/calendar-grid.js` (deleted),
`internal/server/calendar_grid_internal_test.go`,
`tools/browser-smoke/cmd/smoke/main.go`, `docs/BLUEPRINT.md`/`blueprint.json`
(later, `921ba5e`).
