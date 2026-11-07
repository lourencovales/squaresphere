# 01: Make the calendar month/week grid readable on narrow widths

**Status:** resolved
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

## Comments

- Implemented in commit `baf7a20` ("v1.8 ticket 01: stack the calendar month
  grid below 48rem", 7 files, +271/−18) by a worker subagent (tdd,
  use-modern-go, baseline-ui, fixing-accessibility skills applied). Chosen
  presentation: below 48rem the same month `<table>` lays out as a stacked
  column of day rows — cells block, height/overflow clip dropped, each cell's
  date label becomes visible, day number becomes a `+` create link, events
  show time + wrapping title at full width; explicit `role="table"/"row"/
  "columnheader"/"cell"` preserve table semantics. Desktop fix:
  `min-width: 0` + `overflow-wrap: anywhere` on event titles. Documented in
  DESIGN.md (Components "Calendar month grid" + the ≤48rem Layout list).
  Tests: 3 CSS-seam + 2 render tests in calendar_narrow_{css,internal}_test.go;
  two existing exact-tag assertions updated for `role="table"`.
- Independent review (reviewer subagent, fresh context, default model):
  **APPROVED** — all five acceptance criteria PASS with evidence; tests and
  `go vet` verified green. Two report-only P2s: (1) week/day hour grids keep
  their columns at phone widths by design (DESIGN.md documents this); the
  worker also flagged that their ~44px phone columns interact with
  `static/calendar-grid.js` drag geometry — candidate follow-up ticket if the
  next screenshot pass still shows it. (2) the ≤48rem `cell-label` carries the
  `visually-hidden` class while being made visible by `position: static` —
  functionally correct, could be renamed for clarity.
- Note: no live-browser screenshot was captured for this change (dev app
  server not running); the geometry is pinned by CSS-seam and render tests.
