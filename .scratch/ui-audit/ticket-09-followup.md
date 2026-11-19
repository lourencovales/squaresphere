# Ticket 09 follow-up — a busy month cell counts what it hides

Ticket 09 (`calendar desktop cells`) is implemented and green but is not
finished: its `overflow: hidden` cap hid 16 of a busy day's 18 events with no
sign that anything was hidden. That is the phase-0 audit's "silently clipped"
complaint, tidier. This pass closes it. `**Status:**` in the ticket stays `open`
— the reviewer resolves it.

## N = 1, and why

`monthCellEvents = 1` (`internal/server/calendar.go`). The cell is a 5rem pitch:
80px less the 1px border and the padding ladder's first rung leaves ~71px of
content box; the day-number line takes ~22px, one 0.8rem event row ~22px and the
count's line ~19px, so one row plus the count is ~63px and fits with ~8px of
slack. A second row needs 22+22+19 = 63px against the 48.5px left after the day
number, which puts the cell near 85px and re-stretches the week row this ticket
exists to bound.

## Where the count comes from (Go, not a guess)

Both on `agendaDay` in `internal/server/calendar.go`, beside the type:

- `HiddenEvents() int` — `max(len(d.Events) - monthCellEvents, 0)`, read off the
  day's own event list, so it cannot disagree with what the cell hid.
- `MoreURL() string` — `calendarHref(viewDay, d.key)`, i.e.
  `/calendar?view=day&date=YYYY-MM-DD`.

## Markup and target

After the events `</ul>`, inside the cell:

```html
<a class="cell-more" href="/calendar?view=day&amp;date=2026-11-19">+17 more</a>
```

The link's text is its accessible name (no icon, no `title` attribute); it is an
ordinary anchor with an `href`, so it works with JavaScript off, is keyboard
reachable, and takes the sheet's one link treatment (accent ink, the hover
thickness step, the global focus ring) rather than a colour of its own.
`.calendar-cell .cell-more` declares only `font-size: 0.8rem` (the list's size)
and `white-space: nowrap`.

The template renders **every** event of the day, because the phone lists them
all. The wide grid hides the rows past the first
(`.calendar-cell .calendar-event:nth-child(n+2) { display: none }`) and the one
`@media (max-width: 48rem)` query gives them back (`display: flex`) and drops the
count (`display: none`) — one markup for both widths, no server-side branch on
viewport. `.calendar-cell .calendar-events` keeps `max-height` (now `1.5rem`,
one row plus slack) as the guard, so a wide title or a font step still cannot
grow the row.

## Red first

- Before the view model: the package did not compile — `undefined:
  monthCellEvents`, `agendaDay.HiddenEvents undefined`, `agendaDay.MoreURL
  undefined`.
- With the view model in place, no markup: `TestCalendarTemplateCountsTheEventsA
  MonthCellHides` failed on all three assertions (`"+17 more"` absent, 0
  `cell-more` controls, expected escaped `href` absent) and
  `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` failed with `app.css has no
  ".calendar-cell .calendar-event:nth-child(n+2)" rule`.

## Tests added / co-edited

- New `internal/server/calendar_cell_count_internal_test.go`:
  `TestMonthCellHiddenEventCountIsTruthful` (0 / 1 / 2 / 18 events → 0 / 0 / 1 /
  17), `TestMonthCellMoreLinkOpensTheDay` (`/calendar?view=day&date=2026-11-19`),
  `TestCalendarTemplateCountsTheEventsAMonthCellHides` (renders the `calendar`
  template: the busy day carries `+17 more` with its day-view href, exactly two
  controls for two days past the limit, and every event row is still in the
  document for the phone).
- New `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` in
  `internal/server/calendar_grammar_css_test.go`; its neighbour
  `TestAppCSSCalendarCellEventsAreSeparated` keeps every assertion and its stale
  "not counted" comment is corrected.
- `TestAppCSSCalendarStacksTheMonthGridOnAPhone` gained the two phone rules (rows
  restored, count dropped). Every ticket-01..08 assertion still passes.

## Measured (built from this tree, served on `:8082`; `:8080` untouched)

`/tmp/shots-bin -pages calendar` → 8 images, 0 failed, no horizontal overflow at
any viewport. Images: `.scratch/ui-audit/ticket-09-followup-shots/`.

| what | result |
| --- | --- |
| tallest week row, `calendar-1440x900-light.png` | grid lines at y 223, 303, 383, 463, 543, 623, 703 → **six 80px rows, still 80px** |
| dark `calendar-1440x900-dark.png` | lines at 303 / 383 / 543 / 623 — same 80px step |
| 4K `calendar-3072x1728-light.png` | lines at 304 / 384 / 544 / 704 — same 80px step |
| busiest cell, THU 19 (18 events) | `19` / `10:30–12:30 ● sp…` / **`+17 more`** (`busy-cells-1440-light-2x-bottom.png`) |
| WED 18 (18 events) | `10:00–11:00 ● sp…` / **`+17 more`**; SAT 31 Oct `+9 more` |
| dark busy cell | `19` / `10:30–12:30 ● sp…` / `+17 more` (`busy-cell-1440-dark-2x.png`) |
| phone `calendar-390x844-light.png` | **3562px** full page — the same height the previous pass measured; Wed 18 Nov lists all 18 events, full wrapped titles, no ellipsis, no clip, **no "+M more"** (`phone-stacked-18nov-390-2x.png`) |

## NOT MEASURED

- The click through "+M more": this harness cannot click it, and the navigation
  is asserted only as the rendered `href`. The target is the day view
  (`/calendar?view=day&date=…`), whose hour grid places one block per timed
  occurrence (structural — no cap in `layoutGrid` — not captured here).
- Hover/focus states of the new anchor: pinned structurally by the sheet's global
  link rules, not captured.

## Gate, in order

| step | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (0 files) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` | 0 (30 packages ok) |
| `scripts/seed-mail.sh test1` → appended 50 | 0 |
| IMAP INBOX MESSAGES (post-seed) | **50** |

Constraints held: `z-index` still only 2/5/10/100, one `@media (max-width:
48rem)` family, no added `filter`/`box-shadow`/`transition`/`@keyframes`/
`backdrop-filter`/`!important`/hand-set `letter-spacing`, tokens not literals, no
new colour token, no new radius, no commit/push/stash.

## Files changed

- `static/app.css` — list cap `2.5rem` → `1.5rem`; rows past the first hidden
  (and restored, plus count dropped, under the 48rem query); `.cell-more`.
- `templates/partials/calendar.html` — the `+M more` anchor.
- `internal/server/calendar.go` — `monthCellEvents`, `HiddenEvents()`,
  `MoreURL()`.
- `internal/server/calendar_cell_count_internal_test.go` (new),
  `internal/server/calendar_grammar_css_test.go`,
  `internal/server/calendar_narrow_css_test.go`.
- `.scratch/webmail-v1.10/issues/09-calendar-desktop-cells.md` — a `## Comments`
  follow-up entry; `Status` untouched.

`internal/server/state_css_test.go` was already modified before this pass (the
ticket-09 `.grid-event:hover` work) and was not touched here.
