# 04: calendar — one toolbar row, month by default, reminder consent in settings

**Type:** task
**Status:** resolved
**Blocked by:** `03` (the reminder consent section lives in `settings.html`; `03` owns that file first)
**Read first:** [`../brief.md`](../brief.md) — file ownership, the `app.css` banner rule, gates.

## Context

`templates/partials/calendar.html` has a toolbar that is three flex children wrapping onto
separate visual rows at ordinary desktop widths, and `.calendar-toolbar` uses
`justify-content: space-between` with `flex-wrap`, which is why the view switcher and New
event drift apart. `parseCalendarView` falls back to `viewAgenda`; the decision is **month**
as the default, with agenda still an explicit view.

The reminder block is a single container that both asks for notification permission and
carries the pending-alarm list the scheduler reads. Moving *consent* to settings while the
*list* stays on the calendar requires splitting those roles in `calendar-alarms.js`: a
settings page has no alarms to schedule, and must never post an empty schedule that cancels
the calendar's real one.

CalDAV event colours are the user's upstream choice and are **not** remapped (spec decision
6). The colour filter is already a `fieldset` with a legend from v1.2/04 — do not redo it.

## Work

**Calendar view default (`internal/server/calendar.go`)**

- `parseCalendarView` falls back to `viewMonth` for an empty/unknown value; update the type
  comment and the function comment. Keep every explicit view working.
- Update the calendar-views test that asserts the agenda default; assert month instead and
  keep a case proving `?view=agenda` still selects agenda.

**Toolbar (`templates/partials/calendar.html`, `static/app.css` calendar region)**

- One row at desktop: period nav left, view switcher centre, `+ New event` right. Use a grid
  (`grid-template-columns: auto 1fr auto`) or a flex row that does not rely on
  `space-between`; below `48rem` it may wrap into two deliberate rows (period+new, views),
  never three unordered fragments.
- Keep every `aria-label`, `aria-current="page"` and hx attribute.
- Remove the four `letter-spacing` declarations in the calendar region
  (`.calendar-grid th`, `.calendar-hourgrid th`, `.calendar-day`, and the now-redundant
  `.hourgrid-allday-label { letter-spacing: 0 }`) — the uppercase micro-labels read fine
  without tracked-out type. Do not add replacements.
- Add a short comment above the event-colour rules: colours arrive from CalDAV and are
  deliberately not mapped onto the palette.

**Reminder consent → settings, scheduler stays on calendar**

- `templates/partials/settings.html`: after `03`'s sections, add a
  `<section class="settings-reminders" aria-labelledby="reminders-title">` with a heading,
  one explanatory sentence ("Reminders fire while a webmail tab or the installed app is
  open."), a hidden `<button type="button" data-reminders-enable>Enable reminders</button>`
  and a hidden `<p data-reminders-state>`. No server view fields are needed: the state is
  browser-owned.
- `templates/partials/calendar.html`: remove the consent button from the reminder block;
  keep `<div class="calendar-reminders" data-reminders hidden>` and the hidden
  `<ul data-reminders-list>` exactly where the scheduler expects them.
- `static/calendar-alarms.js`:
  - Find the consent control with `[data-reminders-enable]` and the scheduling container
    with `[data-reminders]` independently; either may be absent on a page.
  - Reflect permission into `[data-reminders-state]` with plain sentences (granted,
    blocked/denied, unsupported, undecided) and show the button only while undecided. Wire
    the button on every page that has it, including after an htmx swap.
  - Schedule only when the page has a pending list with at least one item. Never post an
    empty `schedule-alarms` message from the settings page. Keep the open-tab timer fallback
    and the `request-alarms` response behaviour.
- `internal/server/assets_test.go`: update the reminder assertions — the calendar page keeps
  `[data-reminders]` and `[data-reminders-list]` but no longer ships
  `[data-reminders-enable]`; the settings page ships the consent control. Keep the check
  that the script is deferred and that no reminder markup is inline.
- `tools/browser-smoke/cmd/smoke/main.go`: the `checkCalendarAlarms` probe moves with the
  control. Assert the consent section on the settings page and the pending list on the
  calendar; drop assertions on the removed `dataset.state`. The nested module must still
  build (`cd tools/browser-smoke && go build ./...`); do not wire it into the root module or
  CI.

## Acceptance criteria

1. `/calendar` with no `view` renders the month grid and sets `aria-current="page"` on
   Month; `?view=agenda` still renders the agenda.
2. At 1440×900 the period nav, view switcher and New event occupy one toolbar row; at
   390×844 they wrap into at most two deliberate rows with no horizontal overflow.
3. Settings shows the reminder consent row and its current state; the calendar keeps the
   hidden pending list and fires reminders exactly as before.
4. Granting permission from settings and then opening the calendar schedules the pending
   alarms; a settings-only page never posts an empty schedule.
5. The colour filter remains a `fieldset`/`legend`; event colours are unchanged.
6. Calendar tests (including the updated default-view and reminder assertions) pass; new Go
   tests cover the month default and the settings/calendar split. `gofmt -l .`,
   `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` pass; the contrast gate
   stays green.

## Tests (drive with `tdd`)

Seams: `internal/server/calendar_views_internal_test.go` (default view, toolbar markup via
the rendered page), `internal/server/calendar_internal_test.go` (reminder list), and
`internal/server/assets_test.go` (served pages/scripts). Write the failing assertion first.
The JS split is covered through the rendered hooks and a source-level assertion that the
scheduler requires a list; do not build a JS test harness for this ticket.

## Evidence

Screenshot pair (1440×900, 390×844) of the month view and of the settings reminder row.
