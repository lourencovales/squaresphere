# 04: Calendar surface

**Type:** task
**Status:** resolved

## Work

Apply the grammar to the calendar: grid (month/week/day), hour grid, agenda list, event forms, and the delete-confirmation step. Fix uncapped widths and placement so the calendar composes with the other panes; keep the v1.6 single period label, semantic reminder colors, and all CRUD/recurrence behavior unchanged.

## Acceptance

- Calendar surfaces sit within the documented measure and pane composition.
- Single period label, semantic colors, and all calendar tests (unit and browser) pass unmodified.
- Both themes, no horizontal overflow at 1440×900 and 390×844.
- Reviewer pass with screenshots passes; maintainer eyeball accepts.

## Blocked by

01

## Answer

Landed as commit f5570b1 plus review-fix 32288fe (branch `v1.7-ticket-04`, merged to `v1.7`): event form capped at `--measure-form` with the 7rem label column collapsing below 48rem; day-view hour grid at `--measure-prose` (week grid keeps pane width); agenda at the prose measure; standalone `/calendar` takes the page inset and the in-pane calendar keeps its v1.6 placement; delete confirmation at the dialog measure. `templates/partials/calendar.html` is structure-only (explicit label/input pairs, `data-single-day` marker) with every handler-read field name unchanged; seam tests in `calendar_grammar_css_test.go` / `calendar_grammar_internal_test.go`; full gate green, existing tests unmodified.

Independent reviewer pass: **PASS** (deepseek-v4.1-flash, image-capable; 34 lane screenshots in `/home/claude/webmail-shots/shots-t04-final`, 32 of 34 verified free of horizontal overflow at both sizes both themes, phone event form now inside 390 where v1.6 widened to 551). Findings: P3 data-single-day emitted empty on week grids — fixed in 32288fe (attribute now emitted only when true). P3 calendar delete-confirm keeps its v1.6 left placement (not centred) — accepted as the documented v1.6 placement, not a regression. P3 swap focus ring around the calendar heading — pre-existing focus behaviour, out of scope for a layout-only ticket.
