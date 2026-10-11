# 03: Month/week/day calendar views

**Type:** task
**Blocked by:** 02
**Status:** resolved

**What to build:** replace the agenda-only calendar with day, week, and month
views, sharing one window/expand/place pipeline.

## Current state

`(*Server).calendarView` (`internal/server/calendar.go`) builds an `agendaPage`
for a fixed window `[today, today+30d]`: it lists each visible calendar's
objects over the window, `calendar.Expand`s recurrences, groups occurrences by
viewer-local day (`groupDays`), and `templates/partials/calendar.html` renders a
flat `Days` list under a "Next 30 days" label. There is no view selector,
navigation, or day grid.

## Scope

Add a `view` (`agenda|day|week|month`) and an anchor `date` (`YYYY-MM-DD`), as
query parameters on `GET /calendar`, plus toolbar controls. Reuse the existing
list → `Expand` → place pipeline unchanged; only the window and the rendering
differ.

- **Windows** (boundaries computed in the viewer's location via `AddDate`, so
  every window starts and ends at a local midnight and a DST-transition day is
  its true local length — 23h or 25h, not a fixed 24h):
  - `day`: `[anchor, anchor+1d)`.
  - `week`: `[weekStart(anchor), +7d)`, week starts Monday.
  - `month`: the 6-week grid containing the anchor month —
    `[weekStart(firstOfMonth), +42d)` — so leading/trailing days from adjacent
    months are included.
  - `agenda`: unchanged `[today, today+30d]`.
- **Rendering:** `agenda` keeps the existing list. `day` renders that day's
  events. `week` renders 7 day columns. `month` renders a 6×7 grid of day cells.
  Every day in the window renders, empty or not (a grid needs all cells), so add
  a day-materialising helper alongside `groupDays`.
- **Navigation:** Previous / Today / Next move the anchor by one view unit; a
  Day/Week/Month selector switches view. All are htmx `hx-get` links targeting
  `#calendar`, so the URL carries `view` and `date` (bookmarkable, back-button
  friendly).
- **Day-cell create:** clicking a day cell opens the create form prefilled with
  that date (`/calendar/new?date=YYYY-MM-DD`), preserving the current view.
- **Window label:** e.g. `March 2026`, `2–8 March 2026`, `2 March 2026`, and the
  existing `Next 30 days` for the agenda.
- **A11y:** the grid is a real `<table>` (or ARIA grid) with a caption; day cells
  have a heading; navigation controls are links/buttons with labels. No
  colour-only encoding.
- Event links keep the existing edit URL (including `recurrence_id`), so opening
  and editing an occurrence from any view is unchanged.

Out of scope (keep as follow-ups): an hour-by-hour time grid, drag/resize,
`THISANDFUTURE`, and persisting the chosen view as a user preference.

## Tests

- Go unit tests for the window math per view: month boundary, the 42-cell month
  grid including leading/trailing days, Monday week start, and a DST-transition
  day whose boundaries stay local midnights (asserting the real 23h/25h day,
  not a fixed 24h).
- Handler tests rendering each view: the grid/cells and the navigation links
  (`view`/`date`), and that an event occurrence appears in the correct cell.
- Existing agenda tests keep passing (the agenda is the `view=agenda` case).
- A browser-harness check in `tools/browser-smoke` (new `CALENDAR-VIEWS`):
  switch to month/week/day, assert the grid renders, navigate next/prev, and
  click a day cell to open the create form. Update the README's expected counts.

## Verification

- `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` (unit +
  integration) at the root.
- `cd tools/browser-smoke && go run ./cmd/smoke` green.
- Independent `reviewer` pass.
