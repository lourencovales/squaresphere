# 04: Hour-grid retry re-render and DST axis cosmetics

**Type:** task
**Blocked by:** —
**Status:** open

Three v0.8 hour-grid cosmetics, recorded in
[`docs/release-notes-v0.8.md`](../../docs/release-notes-v0.8.md). Blocks are
placed correctly in every case; these are label and navigation defects.

## A — retry success drops out of the grid

The invitation-retry success path re-renders the **agenda**
(`s.calendarView(...)` in the `form.InviteRetry` branch of
`handleCalendarSave`, `internal/server/calendar.go`) even when the retry was
submitted from a day/week grid save, so a successful retry knocks the user out of
the hour grid. Re-render the view the submitting form came from. The hidden
`view`/`date` inputs on the grid save form carry what is needed; check the form
fields rather than assuming.

## B — week DST axis label drift

A week containing a DST transition builds **one** hour axis from the week's first
day, while each column draws its own real-duration lines, so the labels can sit
~4% out of step with a column (blocks still place correctly). Either build the
axis per column, or label it in a way that is true for every column — state which
and why in the resolution.

## C — `America/Havana` midnight hour marks

In a zone whose DST transition removes local midnight, the hour marks can start
at 01:00. This is not covered by tests and `America/Havana` is not one of the
pinned zones. Add it to the pinned cases with the correct expected marks.

## Acceptance criteria

- A successful invitation retry submitted from the day/week grid re-renders the
  grid, not the agenda.
- Week-axis hour labels agree with the column they label across a DST transition
  (pinned test).
- `America/Havana` is pinned with the correct hour marks for the transition day.
- No regression in block placement for the existing pinned zones.

## Verification

- Red-green tests for B and C (they are testable without a browser); a
  server-render test for A.
- Independent `reviewer` pass.

## Resolution

_(pending)_
