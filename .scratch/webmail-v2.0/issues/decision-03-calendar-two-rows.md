# Design decision 3: the calendar's chrome, five rows to two

**Status:** resolved
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 3 (findings §2.1-§2.3), committed `cb7f5b3`
**Commits:** `1eef0b8`, `b4fcb8c`; re-baselines `d71c759`, `ddde807`

## The problem

Five stacked rows of chrome before the grid — "Back to mail", the "Calendar"
heading, the "Calendars" / "Show calendar" fieldset, "Prev Today Next", then the
"December 2026" caption — roughly 230px at 1440×900 before any content, and a
toolbar distributed across the full width as disconnected islands.

## The ruling

Two rows. Row one: the Calendar title left, `+ New event` right. Row two:
`Prev / Today / Next`, then the period, then the four view links pushed right.
`Show calendar` leaves the page and becomes a display preference in Settings.

**Rejected:** keeping `Show calendar` as a small toggle in row two (it is a
preference, not a per-visit control); moving only `+ New event` (row one would
hold a lone title and the row count would not change).

## What landed

- **`1eef0b8`** — the two rows. Every control keeps its `href`, `hx-get`,
  `hx-target`, `hx-swap` and `hx-push-url`, so Back/Forward and the no-JS paths
  are unchanged; only the layout moves. The period now lives in row two for every
  view, and the grids keep it as a visually hidden `<caption>` instead of
  repeating it above the table. Below 48rem the two rows stay two rows.
  `TestCalendarChromeIsTwoRows` replaces the two tests that pinned the old shape
  and asserts the relationship — title row holds the title and the one action,
  the second row is the only other chrome row before the grid, and the period
  nav, the period and the view switcher appear in that order within it — rather
  than the markup.
- **`b4fcb8c`** — the per-calendar "Show *name*" toggles move to Settings as a new
  panel beside the other display preferences. Unchanged: the post target
  (`POST /calendar/visibility`, form action and `hx-post` alike),
  `hx-trigger="change"`, the `name="visible"` / `calendar_path` / `color` values
  and `handleCalendarVisibility`. From Settings the handler's answer is a region
  that page does not show, so the form carries `hx-swap="none"`. The wide
  toolbar's fourth track and the ≤48rem `.calendar-legend` grid-area rule are
  retired.

Red proof, run **before** the move:

```
the calendar page still carries the visibility control ("/calendar/visibility")
the calendar page still carries the visibility control ("Show Work")
settings missing "hx-post=\"/calendar/visibility\""
settings missing "name=\"calendar_path\" value=\"/cal/work\""
```

## Checkable acceptance

- Two chrome rows before the grid, with the named contents and order.
- No visibility control on the calendar; the same post target and trigger in
  Settings.
- Every calendar control's navigation attributes unchanged.

## Measurement

`ddde807` re-baselines the calendar for the removed back-link row and `d71c759`
for the two-row chrome; the batch re-baseline `392fb5a` then attributes
`calendar.grid-gap` +26.3px and `calendar.week-gap` +26.3px at 1440 to
`b4fcb8c` — the legend leaving the toolbar is what grew the empty page below the
grid.

## Deferred

- §2.4 — the month grid stopping around 765px with ~60px of empty page below at
  1440×900 — was **not** revisited. It is the accepted trade-off of `62158cd`, and
  the triage records that it was never reviewed at other heights. Nothing in this
  decision changes it.

## Files touched

`templates/partials/calendar.html`, `templates/partials/settings.html`,
`static/app.css`, `DESIGN.md`, `internal/server/calendar_internal_test.go`,
`internal/server/calendar_css_test.go`, `tools/browser-smoke/geometry-baseline.json`.
