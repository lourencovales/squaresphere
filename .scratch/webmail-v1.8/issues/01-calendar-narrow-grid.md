# 01: Make the calendar month/week grid readable on narrow widths

**Status:** ready-for-agent
**Type:** task

The v1.7-final screenshot review (rank 1 finding): at 390px the seven-column
`.calendar-grid` month view clips event times and hides event titles entirely,
and event-heavy cells wrap/clip long titles at the column edges on desktop.
The day and agenda views are fine; the week grid shares the month grid's
narrow-width failure.

## Acceptance

- On phone widths (≤ 48rem, the existing breakpoint family) the month grid
  presents every populated day's events readably: the event time and a title
  are visible without horizontal clipping — either a compact per-cell
  presentation (time + truncated-but-legible title) or a stacked/list
  representation, whichever fits the existing structure; the choice must be
  documented in DESIGN.md.
- Event-heavy desktop cells no longer overflow/clip mid-word at the column
  edge: titles wrap or truncate cleanly within the cell.
- The narrow-width presentation keeps the accessible table semantics (cells
  still expose their date and event list to assistive tech) and the
  `aria-current`/`data-*` hooks the existing calendar tests read.
- No change to routes, handler field names, or the agenda/day views.
- Existing calendar tests pass; new tests pin the narrow-width presentation
  (CSS seam test like the v1.7 `calendar_grammar_css_test.go` pattern, plus a
  template-render test if the markup changes).

## Files likely touched

`static/app.css`, `templates/partials/calendar.html`, `DESIGN.md`, plus tests
in `internal/server/`.
