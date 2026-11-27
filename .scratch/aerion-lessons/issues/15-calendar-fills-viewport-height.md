# 15: Calendar fills the viewport height

**Status:** resolved
**Type:** task
**Blocked by:** 13

Ticket 13 released the shell's *width* cap for a workspace, so the month grid and the mail
panes take the window horizontally. The vertical axis was never part of that resolution, and
the maintainer now reports the other half: on the calendar the month grid is vertically
bounded — short week rows with empty page under them, or a scroll — while the mail view
appears to use the full window height. Diagnosis first, then the fix.

## Diagnosis

**The complaint's premise is half right, and the correction matters.** Mail has *no* height
chain at all: `.mail-body` is a two-column grid (`static/app.css:652-659`) whose tracks are
content-sized (`align-items: start`, `:658`), and the `#main` it sits in stops at its content.
With the 50-message fixture `.mail-body` measured 2370.6px tall at every viewport
(1440×900, 1440×1400, 2560×1440) and the page scrolled 1650/1150/1110px. So mail *appears*
full-height because its content overflows the window and the footer is sticky at the viewport
foot (`static/app.css:128-136`, `#main` at `:185-192`) — not because any rule stretches a
pane. The calendar is the app's only surface whose content is *shorter* than the window, and
so the only one that shows the void.

**The chain, top to bottom, measured** (`chrome-headless-shell`
155.0.8059.39, light theme, `test1`, `/calendar`, month view):

| element | rule | height at 1440×900 | at 1440×1400 | at 2560×1440 |
| --- | --- | --- | --- | --- |
| `body` | column flex, `min-height: 100vh` / `100dvh` (`static/app.css:128-136`) | 900 | 1400 | 1440 |
| `#main` | `flex: 1 0 auto` (`:186`), `max-width: none` for a workspace (`:199-202`) | **823** | **1323** | **1363** |
| `#main > section.calendar` | `padding: var(--space-3)`, `margin-inline: auto` (`:2452-2463`) — **a block, content-height** | **715.9** | **715.9** | **715.9** |
| `.calendar-grid` | `width: 100%; table-layout: fixed` (`:2587-2591`) | **534.3** | **534.3** | **534.3** |
| `.calendar-cell` | `height: 5rem; overflow: hidden` (`:2607-2613`) | **80** | 80 | 80 |
| week row (6 of them) | the cells' 5rem pitch — a table cell's height is a *minimum* | 80 | 80 | 80 |
| `.app-footer` | sticky, `bottom: 0` | 77 | 77 | 77 |
| **empty page under the grid** | `#main` bottom − grid bottom | **119.1** | **619.1** | **659.1** |

So the chain holds down to `#main`, which *is* viewport height: `body` is a `100dvh` column
and `#main` takes the slack above the footer. It breaks at `.calendar`, which is a plain block
whose height is its content. Inside it, the grid's rows are sized by nothing but the cells'
fixed `5rem` pitch (`:2613`) — not content, not aspect — and a `<td>`'s `height` is a minimum,
which is why the row pitch is 80px at every window and why ticket 09's "one busy day stretched
its whole week to 3850px" was possible before the event-count rule capped it (`:2635-2660`).

At 2560×1440 that is **659 of 1440px (45.8% of the window) empty page inside `#main`**, beneath
a grid that ends 659px above the footer. `document.scrollHeight == innerHeight` and
`scrollWidth == innerWidth` at every desktop viewport: the calendar is not overflowing, it is
short.

The week/day views have their own sizing rule and the same defect one view over:
`.calendar-hourgrid .hourgrid-hours td { height: 24rem }` (`:2858-2860`) makes the day column
384px at every window — measured 384.0 at all three desktop viewports, section 644.3 tall, so
**190.7px empty under the grid at 1440×900 and 730.7px at 2560×1440**.

**Why the obvious declarations do not work** (both measured, injected into the running page):

- `.calendar { height: 100% }` changes nothing (715.9 at every viewport): `body` has
  `min-height`, not `height`, so its height is not definite and the percentage does not
  resolve through the column.
- Making the hour grid's table grow *without* a row rule hands the entire surplus to the
  all-day band (`:2844-2856`, the first auto-height row): measured 691.1px at 1440×1400, with
  the hour column still 384px.

## The fix (approved by the parent, including the week/day views)

(a) **`#main` is a column flex container when it holds the calendar page.** The shell already
stretches to the window; the surface then grows into it instead of ending under its content.

```css
#main:has(> .calendar:not(.confirm-delete)) {
  display: flex;
  flex-direction: column;
}
```

(b) **The calendar page is that container's one flex item**, and a column flex container
itself, so it passes the height down:

```css
#main > .calendar:not(.confirm-delete) {
  margin-inline: auto;   /* kept */
  flex: 1 0 auto;
  width: 100%;           /* load-bearing: an auto inline margin on a flex item shrink-wraps it */
  display: flex;
  flex-direction: column;
}
```

(c) **The month grid takes the height the section passed down**, and the table then distributes
it over its week rows — a table's extra height is shared by its auto-height rows, so the 5rem
cell height stays the floor a short window needs:

```css
.calendar-grid { flex: 1 0 auto; }
```

(d) **The hour grid follows the same chain.** The hour column is the row that carries the
timed content, so the rows that do not — the weekday header and the all-day band — are pinned
out of the surplus with `height: 0` (a cell's height is a minimum, so they keep their content
height); without the rule the all-day row takes the whole surplus. The pinned rows still
receive a share proportional to their used height: the all-day band measured **24.4 → 34.3px
at 1440×900, → 64.2px at 1440×1400 and → 66.5px at 2560×1440**, ~6% of the surplus, with the
rest going to the hour column. That growth is a documented consequence (see Comments), not a
distortion: it scales with the window like every other row and shows more all-day events
rather than fewer.

No new token (`0`, `100%` and `auto` are not lengths the ratchet inventories), no new
breakpoint (`DESIGN.md:264-266`), one stylesheet, no motion, no palette change.

## Acceptance

- `DESIGN.md`'s shell paragraph states the vertical axis beside the horizontal one: a
  workspace takes the window in both.
- Tests: `TestAppCSSCalendarFillsThePageHeight` (`calendar_grammar_css_test.go`) proves the
  flex chain exists rule by rule, that the grid and the hour grid grow, that the phone's
  stacked grid is untouched, and that the mail pane — where the calendar is not the page's only
  child — is not made a flex container by any of it.
- Geometry: `tools/browser-smoke/cmd/geometry` gains a week-view route, a month-grid height,
  an hour-column height and a bottom-gap metric per view at the wide viewports, in the
  committed `geometry-baseline.json`; `-check` is green.
- Rendered at 1440×900 and 2560×1440: grid bottom flush to the footer's edge (gap = the two
  insets, 23.9px), month cells proportionally taller, no horizontal overflow, and the phone
  (390) byte-identical in geometry to today.
- `go build ./... && go vet ./... && go test ./internal/server/ -count=1` and
  `cd tools/browser-smoke && go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`static/app.css`, `DESIGN.md`, `internal/server/calendar_grammar_css_test.go`,
`tools/browser-smoke/cmd/geometry/main.go`, `tools/browser-smoke/geometry-baseline.json`,
`tools/browser-smoke/README.md`.

## Comments

- **The all-day band grows with the window, and that is a documented consequence, not a
  distortion.** A table distributes its surplus height over its rows, and the share a row takes
  follows the height it already has, so no CSS pins a row out of it entirely. The weekday header
  stays 24.9px; the all-day band measured **24.4 → 34.3px at 1440×900, → 64.2px at 1440×1400 and
  → 66.5px at 2560×1440** (≈6% of the surplus, the hour column taking the rest). It shows more
  all-day events rather than fewer, and it scales with the window the way every other row does —
  but it is a visible change the maintainer may veto after seeing it, in which case the fallback
  is the hour grid keeping its 24rem day column and the week view keeping its void. The parent
  approved shipping it on that basis.
- **The mail half of the reported premise is not a layout fact.** Mail has no height chain: its
  panes are content-sized in a `1fr` grid track and the 50-message fixture overflows the window
  (measured 2370.6px at every viewport, page scrolled 1110–1650px). It *looks* full-height
  because the footer is sticky and the content scrolls past the fold. Recorded rather than
  changed: making the mailbox panes viewport-height would replace the page scroll with a pane
  scroll, which is a different ticket.
- **`width: 100%` on the page section is load-bearing, and the guard proved it.** Removing the
  section's flex chain also removes the definite width an auto inline margin needs, and the
  month page's `calendar.content-left` moved from 8 to 19.1px at 390 and from 8 to 208.1px at
  768 — the section shrank to its content instead of filling the shell. Exactly the trap ticket
  13 recorded for `.message-body`.
- **The geometry capture absorbed four unrelated numbers.** `mail.subject-lane` at 390 (156 →
  140) and 768 (534 → 518) moved between two captures minutes apart because a new message with
  an attachment arrived in `test1`'s INBOX mid-run (the first row now carries
  `.message-glyph-attachment`). That is the recorded open debt
  (`.scratch/webmail-v1.10/backlog.md` item 5) which these metrics cannot pin against a live
  mailbox; no rule touching the mailbox changed here. Every other pre-existing number is
  unchanged.

## Implementation

Measured with a throwaway probe (a `cmd/` in a `/tmp` copy of the nested `tools/browser-smoke`
module, as the diagnosis did — the committed tool does not open a *pane* calendar), Chrome for
Testing 155.0.8059.39, light theme, `test1`, against an app built from this tree on `:8081`.

| surface | viewport | before | after |
| --- | --- | --- | --- |
| `/calendar` `#main` | 1440×900 / 2560×1440 | 823 / 1363 | unchanged (the shell already stretched) |
| `/calendar` `section.calendar` | 1440×900 → 2560×1440 | **715.9 at every viewport** | **811 / 1311 / 1351** (1440×1400 in the middle) |
| `/calendar` `.calendar-grid` | 1440×900 / 1440×1400 / 2560×1440 | **534.3 / 534.3 / 534.3** | **629.4 / 1129.4 / 1169.4** |
| `/calendar` week row (and cell) | 1440×900 / 2560×1440 | **80 / 80** | **95.8 / 185.8** |
| `/calendar` empty page under the grid | 1440×900 / 2560×1440 | **119.1 / 659.1** | **23.9 / 23.9** (the two page insets) |
| `/calendar?view=week` `.calendar-hourgrid` | 1440×900 / 2560×1440 | **462.6 / 462.6** | **629.4 / 1169.4** |
| `/calendar?view=week` day column | 1440×900 / 2560×1440 | **384.0 / 384.0** | **540.8 / 1048.5** |
| `/calendar?view=week` all-day band | 1440×900 / 2560×1440 | 24.4 / 24.4 | **34.3 / 66.5** (documented above) |
| `/calendar?view=week` empty page under the grid | 1440×900 / 2560×1440 | **190.7 / 730.7** | **23.9 / 23.9** |
| `/calendar` at 390×844 (phone, stacked) | 390×844 | section 4868.3, grid 4660.1, rows 781.1 / 486.1 / … | **identical** — the stacked grid is content-height and the page scrolls as designed |
| `/calendar?view=week` at 390×844 | 390×844 | section 644.3, day column 384.0 | **799.0 / 504.6** — the hour grid fills the phone's window too; the all-day band 24.4 → 32.0 |

`scrollWidth − innerWidth == 0` on both routes at all four viewports (390, 768, 1440, 2560), so
nothing overflows sideways and the phone's month grid is byte-identical in geometry.

- `static/app.css`: `#main:has(> .calendar:not(.confirm-delete))` becomes a column flex container
  (declared with the shell, after the width exception); `#main > .calendar:not(.confirm-delete)`
  takes `flex: 1 0 auto`, `width: 100%` and the column display; `.calendar-grid` and
  `.calendar-hourgrid` take `flex: 1 0 auto`; the hour grid's non-timed rows are pinned with
  `height: 0`. No token, no breakpoint, no new literal the ratchet inventories (`0`, `100%`,
  `auto` are not lengths).
- `DESIGN.md`: the shell paragraph states the vertical axis — a workspace takes the window in
  both directions — and why the mailbox needs no chain, naming
  `TestAppCSSCalendarFillsThePageHeight`.
- Tests: `TestAppCSSCalendarFillsThePageHeight` (`calendar_grammar_css_test.go`) pins the chain
  rule by rule (the shell's column, the surface as its flex item, both grids growing, the hour
  grid's row pin) and the two non-goals (the general `.calendar` rule stays a block so the
  in-pane calendar is not a flex container, and the phone's grid stays `display: block`).
- `tools/browser-smoke/cmd/geometry`: a `/calendar?view=week` route in its own group (the
  calendar has two sizing rules and one route could not catch the other), `calendar.grid-height`,
  `calendar.week-column-height` (new `contentHeight` helper) and `calendar.grid-gap` /
  `calendar.week-gap` (new `bottomGap` helper) measured at the wide viewports;
  `geometry-baseline.json` regenerated: **160 → 192 entries**, of which the only pre-existing
  calendar numbers that moved are `calendar.week-row-height` 80 → 95.9 (1440) and → 185.9
  (2560), both themes — the intended change — plus the four fixture-driven `mail.subject-lane`
  entries noted in Comments.
- The guard was proved to bite: with the section's flex chain temporarily removed `-check`
  exited non-zero with **24 failures** (`calendar.grid-gap` 659.1 vs 24, `calendar.grid-height`
  534.3 vs 1169.4, `calendar.week-column-height` 384 vs 1048.5, `calendar.week-gap` 730.7 vs 24,
  `calendar.week-row-height` 80 vs 185.9, and the phone/tablet `calendar.content-left` drift the
  removed `width: 100%` explains), then reverted and re-run to `192 pass, 0 fail`.
- The baseline's provenance names `c91800c` (HEAD, with this ticket's sheet in the working tree —
  `static/` is `go:embed`ed, as ticket 13 recorded).
- Scoped gate: `go build ./... && go vet ./... && go test ./internal/server/ -count=1` passed;
  `cd tools/browser-smoke && go build ./... && go vet ./... && go test ./...` passed;
  `geometry -base http://127.0.0.1:8081 -check` → `192 pass, 0 fail`.
- Not run here (the parent runs them): the full `go test ./...` and `tests/integration`.
  `cmd/smoke`'s calendar checks were not re-run either; the day-cell create click and the drag
  handler read the hour column's rect height, which still scales (`static/calendar-grid.js:89-93`,
  `:217`), but that path wants a browser run.
