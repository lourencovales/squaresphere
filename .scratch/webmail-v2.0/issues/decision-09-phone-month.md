# Design decision 9: the phone's month list drops the per-day +, Today becomes a chip

**Status:** resolved (stylesheet-guarded)
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 9 ("Month at 390×844" 2-3), committed `cb7f5b3`
**Commit:** `b748079`

## The problem

At 390×844 the month collapses to one day per row — the right call — and then
every day carried a "+" add affordance, so roughly 35 plus signs ran down the page
as noise at equal weight to the dates. The "Today" row was outlined in a way that
read as a permanent focus ring, not as a date highlight.

## The ruling

The per-day `+` disappears below 48rem; the header's `+ New event` is the
affordance. Today is a **filled accent date chip** rather than an outline.
**Rejected:** keeping `+` only on the Today row (a single exception in a list of
equal rows reads as inconsistency, not as a pattern).

## What landed

`b748079`: the plus span was the stacked cell's alone and paints no more, so the
element and its rules go with it, and the phone's one way into the create form is
the header's `+ New event`. What the ruling assumed holds and was checked: the
create form's From and To fields are editable, so a date is still choosable. The
wide grid keeps its per-day link on the day number. Today is marked by the date
label taking the accent fill as a chip instead of the row taking an accent
outline.

## Checkable acceptance, as landed

- `TestAppCSSCalendarStackedCellShowsItsDayAndDropsThePerDayAdd`
- `TestAppCSSCalendarPhoneMarksTodayWithAFilledChip`
- `TestCalendarMonthCellCarriesNoPerDayAddGlyph` (the element is gone from the
  template, not hidden)

All three read the stylesheet or the template. **No browser measured this**: the
same limit as decision 8 — `go test` lays out no CSS, and no smoke check covers
the phone month list. The evidence is declarations plus one template assertion.

## Deferred

- Today's row outline removal and the wide grid's own Today marking were not
  re-measured at other viewports; the ruling is a phone rule.

## Files touched

`templates/partials/calendar.html`, `static/app.css`,
`internal/server/calendar_narrow_css_test.go`,
`internal/server/calendar_narrow_internal_test.go`.
