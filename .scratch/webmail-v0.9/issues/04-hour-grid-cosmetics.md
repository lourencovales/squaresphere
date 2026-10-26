# 04: Hour-grid retry re-render and DST axis cosmetics

**Type:** task
**Blocked by:** —
**Status:** resolved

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

Commits `ff233b8` (the code), `400a01d`/`ea186de` (this resolution) and `4418f2d`
(the two review fixes below) on `v0.9`.

**A — retry re-render.** The `calendar-invite-retry` panel now also carries the
hidden `view` and `date` fields the submitting view needs (guarded so `date` is
omitted when `Grid` is empty, since the panel is shared with the owed-`CANCEL`
path from any view), and the `form.InviteRetry` success branch re-renders through
the same `buildPage` closure the rest of `handleCalendarSave` uses instead of
hard-coding `calendarView` (the agenda). A retry submitted from a day/week grid
lands back in that grid with the "Invitation sent." notice; a retry from the
agenda or an owed-`CANCEL` panel still renders the agenda, because the panel
posts `view=agenda` and no `date` there.

**B — week DST axis.** Chosen: **build the marks per column**. The week's
columns do not share a real duration across a DST transition (a spring-forward
column is 23 hours, its neighbours 24), so no single fixed ruler can carry a
label that is true for every column — the shared axis was up to ~4% out of step
with the transition column and even labelled a nonexistent local hour. Each
`.hourgrid-day` column now renders the hour labels from its **own** `Marks` (the
same list that draws its lines), so a label always sits on the line it names;
the leading axis cell stays empty only to keep the hour row aligned with the
"All day" gutter and the weekday header. `page.GridMarks` and the
`gridMarks(days[0])` limitation comment are gone. The `hourgrid-mark` rule moved
from the axis cell into the column (left-aligned, no vertical centring) so a
label is never half-clipped by the column's `overflow: hidden`.

**C — `America/Havana`.** Verified rather than assumed: the existing `gridMarks`
did **not** produce `01:00, 02:00, …`. Two defects surfaced.

1. `gridMarks` ended the day at `start.AddDate(0, 0, 1)`, which is next-day
   `01:00` when local midnight does not exist, so a day built at `01:00` emitted
   24 marks closing with a spurious `00:00` at 100%. It now ends at the next
   local midnight (`addDays(start, 1)`), giving the correct 23 marks
   `01:00 … 23:00` at `k/23`.
2. The day keys themselves were wrong. `time.Date(y, m, d, 0, 0, 0, 0, loc)`
   normalises a missing midnight into the **previous** day (Havana 2026-03-08 →
   2026-03-07T23:00), so `materializeDays`, `parseAnchorDate`, `viewWindow`,
   `weekStart`, `firstOfMonth`, `shiftAnchor`, `layoutGrid` and `windowLabel`
   all drifted: the Havana DST week rendered **eight** columns with a repeated
   Saturday and no Sunday, and the day view of 2026-03-08 rendered Saturday 7.
   Added `dayStart`/`addDays` (calendar-date arithmetic that resolves a missing
   midnight to the day's first real instant) and routed those callers through
   them. Inert for every zone whose midnight exists, so the New York and UTC
   pins are unchanged.

**Tests.** `TestGridHourMarksSupportAZoneWhoseDSTRemovesMidnight` (pins the 23
Havana marks, `01:00`–`23:00`, positions `k/23`, no `00:00`);
`TestCalendarWeekHourLabelsFollowEachColumnAcrossDST` (NY week: the 23-hour
column has no `02:00`, its `03:00` sits at `2/23`, a 24-hour column keeps 24
labels); `TestCalendarHavanaMidnightlessWeekAndDayKeepTheirHourGrid` (seven
columns, the `2026-03-08` transition column opens at `01:00`, the day view keeps
its date); `TestCalendarGridInviteRetryStaysInTheGrid` (drives the retry from the
rendered panel's own hidden fields and asserts the grid is re-rendered). The
existing `TestGridHourMarksStepOneRealHourAcrossDST` (NY spring/fall) and the
window/DST tests pass unchanged.

**Scope note.** C's acceptance was "pin the transition day's hour marks", but a
correct fix cannot be local to `gridMarks`: the hour marks inherit a day key that
was itself built by `AddDate` on a normalised instant. The day-start pipeline was
repaired because otherwise the fix would not change what the page actually
renders.

**Review fixes.** Both reviews returned OK with one P2 each, and both were closed
rather than recorded. The retry panel read its date from `(index .Grid 0)`, which
the month view has no `Grid` for, so a month retry re-anchored to *today*;
`agendaPage` now carries `AnchorDate` and the panel posts it unconditionally
(`TestCalendarMonthInviteRetryStaysInTheMonth` is red before the fix and pins that
a past month is returned to). `gridBlock` still computed its day end with a raw
`AddDate` on a local midnight — correct only while `materializeDays` keeps feeding
it real-midnight keys — and now uses `addDays`, removing that hidden invariant.
One cosmetic note accepted as-is: the hour labels now hang just below their line
rather than being vertically centred on it (the deliberate removal of
`translateY(-50%)`).
