# 09: Calendar desktop cells

**Status:** open
**Type:** task
**Blocked by:** 01, 02

In the desktop month grid consecutive events inside a day have no gap, border or
fill, each title wraps into about three lines ("10:00–11:00 ● spike-event-" /
"1794921822" / "084433708") and every wrapped line is underlined, so a day column
reads as one wall of blue; and because nothing truncates, one busy day sets the
height of the whole week row (THU 19) while its six siblings stay empty
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) "Not in
the list" item 6; `calendar-1440x900-light.png`). At 390px the stacked cell is
fine — events fit, nothing clips, and no "+N more" is needed at that width — so
that half of the old claim is refuted and stays untouched
([`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 2).

The CSS explains both: `.calendar-cell` is `height: 5rem; overflow: hidden` (a
minimum on a table cell, which content can still push past), and
`.calendar-cell .calendar-event .title` is `min-width: 0; overflow-wrap: anywhere`
— it breaks inside words instead of truncating, which is what produced the
per-line-underlined fragments.

## Design

- **Truncate, don't wrap.** `.calendar-cell .calendar-event .title` becomes
  `white-space: nowrap; overflow: hidden; text-overflow: ellipsis`, keeping
  `min-width: 0` so the title still cannot push past the column; `overflow-wrap:
  anywhere` moves to the phone query only, where it is what keeps a narrow stacked
  title inside its row. The ellipsis is the affordance the audit says is missing.
- **Separate the stack.** `.calendar-cell .calendar-event + .calendar-event`
  takes `border-top: 1px solid var(--border)` and the events keep their
  `padding: 0.1rem 0`-equivalent as a ladder rung (`var(--space-1)` block), so two
  events read as two rows instead of one run-on fragment.
- **Cap the stack, not the row.** `.calendar-cell .calendar-events` takes a
  `max-height` of the cell's box less one rung and `overflow: hidden`, so a busy
  day clips inside its own 5rem cell and cannot stretch the `<tr>`; the cell's
  `height: 5rem` stays the wide grid's pitch. The stacked (≤48rem) cell keeps
  `height: auto; overflow: visible` and is unaffected —
  `TestAppCSSCalendarStacksTheMonthGridOnAPhone` must pass unchanged.
- **Leave the day and week views alone.** The hour grid positions events
  absolutely and is a different surface (`.grid-event`); it is not in this
  ticket.
- **Flagged unknown.** What a clipped cell shows for the events it hides is not
  settled by the evidence: the phase refuted the "+N more" need at 390px but
  never measured a desktop cell's overflow count, and adding a count is new
  markup and a new string. This ticket clips and records the count's absence in
  `## Comments`; if the maintainer wants a "+N more" affordance it is a separate
  decision, not an acceptance criterion here.
- Also recorded as out of this ticket: the same blue link styling is used for day
  numbers, event titles and toolbar actions
  ([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) "Not in
  the list" item 7). No ticket in this phase owns it; it is named here so it is
  not mistaken for something 09 fixed.

## Acceptance

- `TestAppCSSCalendarCellTitlesStayInsideTheirColumn`
  (`internal/server/calendar_narrow_css_test.go`) is co-edited: the wide
  `.calendar-cell .calendar-event .title` must contain `min-width: 0`,
  `white-space: nowrap`, `overflow: hidden` and `text-overflow: ellipsis` and no
  `overflow-wrap: anywhere`; the phone rule for the same selector is asserted to
  carry the `overflow-wrap: anywhere` instead.
- New `TestAppCSSCalendarCellEventsAreSeparated` in
  `internal/server/calendar_grammar_css_test.go`:
  `cssRule(t, css, ".calendar-cell .calendar-event + .calendar-event")` contains
  `border-top: 1px solid var(--border)`, and
  `.calendar-cell .calendar-events` states a `max-height` and `overflow: hidden`.
- `TestAppCSSCalendarStacksTheMonthGridOnAPhone`,
  `TestAppCSSCalendarStackedCellShowsItsDayAndKeepsCreate` and
  `TestAppCSSCalendarCellTitlesStayInsideTheirColumn`'s phone half pass: the
  stacked cell is still `height: auto; overflow: visible`.
- Rendered: re-capture `calendar-1440x900-light.png` (month view, November 2026,
  the same fixture week) and read THU 19's column — no event title is rendered on
  more than one line, and each title's ink ends inside the column with an
  ellipsis where it was cut.
- Rendered: on the same capture every `<tr>` in the month body is the same height
  within 1px (the fixture's busiest day no longer sets the row); today THU 19's
  row is taller than its siblings.
- Rendered: consecutive events in one cell are separated by a visible 1px rule in
  both themes (`calendar-1440x900-dark.png` too).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/calendar.html`,
`internal/server/calendar_narrow_css_test.go`,
`internal/server/calendar_grammar_css_test.go`.

## Comments

- No passes yet.
