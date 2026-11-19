# Ticket 09 — calendar desktop cells: implementation pass

**Status of the ticket:** stays `open` (the reviewer resolves it).

## What the stopped run left on disk

`git status --porcelain` + `git diff` at the start of this pass: **no source
edits at all**. The worktree was clean apart from untracked audit artefacts
(`.scratch/ui-audit/phase0-shots/`, earlier passes' `*-pass.md`, `shots/`,
`tools/browser-smoke/shots`). The stopped run had only captured evidence and
written `/tmp/t09probe`, `/tmp/t09-before.json`, `/tmp/t09-before/` (8 PNGs),
`/tmp/t09.toml` and `/tmp/t09-server.log`. So nothing was continued — this pass
implemented the ticket from the salvageable baseline and did **not** build a
second chromedp probe.

## Salvaged baseline (`/tmp/t09-before.json`, month section only — the week path
is what timed out, so it holds no week data)

Parsed from the file (it is NDJSON-ish: one `# month` header line, then the JSON
object; `json.loads` on the whole file fails, on `split("\n",1)[1]` it parses):

- `caption` November 2026, `cellH` **3850**, `scrollH` 3849.
- Six week rows, heights `[2136, 889, 80, 3850, 80, 80]` → tallest row **3850px**.
- The tall row's cells: 2026-11-16 (0 events), 17 (0), **18 (18 events)**,
  **19 (18 events)**, 20 (0), 21 (0), 22 (0) — all 3850px, i.e. two busy days
  set the height of the row and five siblings ride along.
- Every one of the 18 events: `liH` 214 (one 195), `lines` 10–11,
  `decoration: underline`, `overflowWrap: anywhere`, `textOverflow: clip`,
  `whiteSpace: normal`, `borders: 0px/0px` (no separator), `pad: 1.6px 1.6px`,
  `textW` 27, `w` 27, `truncated: false`.

Reading: in a ~135px column the time label (`flex: 0 0 auto`) takes most of the
row, leaving a ~27px title box; `overflow-wrap: anywhere` then broke the fixture
token every ~3 characters into 11 lines, each line underlined because the anchor
is inline and wraps — hence "one wall of blue", and 18 × 214px = 3850px.

## What changed

`static/app.css` only. No template change: the link's *text* is the whole title
already, so the cut is recoverable from the DOM (screen reader, copy) and the
link opens the editor; adding `title="…"` was unnecessary duplication.

1. **Separation — a 1px `--border` rule, not a gap and not a fill.**
   `.calendar-cell .calendar-event + .calendar-event { border-top: 1px solid
   var(--border) }`. This is the sheet's existing row rule (v1.9 ticket 05's
   `.message-row + .message-row` states exactly this declaration), so the month
   cell's stack reads as rows in the same language as the mail list. A gap of
   blank space left two events reading as one run-on fragment; a per-event
   background would fight the shared `.calendar-event:hover` fill that the one
   row-hover rule already owns.
2. **Truncation — one line, ellipsis.**
   `.calendar-cell .calendar-event .title` is now `min-width: 0; white-space:
   nowrap; overflow: hidden; text-overflow: ellipsis` (`overflow-wrap: anywhere`
   removed here). One event is one line, so one event is one underline instead of
   eleven. Recovery: the anchor's text is the full title and the anchor opens the
   event editor — the row link is the recovery, not the (hover-only, not
   touch-reachable) `title` attribute, which was not added.
3. **Cap the content, not the cell.** `.calendar-cell .calendar-events` gains
   `max-height: 2.5rem; overflow: hidden` — the list clips inside the cell's
   `height: 5rem` pitch (a table cell's `height` is a minimum, which is why the
   old cell could be 3850px anyway), so a busy day cannot dictate the row. The
   cell keeps its 5rem pitch; the bound is the list's content rule. What the clip
   hides is uncounted — a "+N more" affordance is new markup and a new string and
   no measurement in this phase settled it (the ticket records this as a flagged
   unknown, and it is still open).
4. **Phone gives the cap back.** Inside the one `@media (max-width: 48rem)`
   query: `.calendar-cell .calendar-events { max-height: none; overflow: visible }`
   and `.calendar-cell .calendar-event .title { white-space: normal;
   overflow-wrap: anywhere }`. The stacked cell is `height: auto`, so it lists
   every event and breaks inside a word as before.
5. **`.grid-event` hover (ticket 06 backlog).** `.grid-event:hover` joined the
   calendar's existing pointer idiom — the inset accent ring
   (`.calendar-cell .cell-date:hover, .hourgrid-day .cell-date:hover,
   .grid-event .title:hover`) — rather than a fill, because `.grid-event` already
   paints `background: var(--surface-muted)`, so the row-style fill would be a
   no-op. One declaration block, no third idiom. It is not an anchor, hence one
   clause of extra comment.

## Tests (red first, then green)

Red was observed before any CSS edit — `go test -run TestAppCSSCalendar`:
`app.css has no ".calendar-cell .calendar-event + .calendar-event" rule`, the
hover group "has no … rule", and `the month cell's title is not one truncated
line; missing "white-space: nowrap" / "overflow: hidden" / "text-overflow:
ellipsis"` plus `the 48rem query has no ".calendar-cell .calendar-event .title"
rule` — i.e. the separator, the one-line truncation and the hover all probed red.
The list cap red-probed in the same test body (`the month cell's event list is
uncapped`).

- New `TestAppCSSCalendarCellEventsAreSeparated` (`calendar_grammar_css_test.go`):
  the `+` rule states `border-top: 1px solid var(--border)`; the cell's
  `.calendar-events` states a `max-height` and `overflow: hidden`; the cell still
  states `height: 5rem` (so the cap is the list's, not a second cell height).
- Co-edited `TestAppCSSCalendarCellTitlesStayInsideTheirColumn`
  (`calendar_narrow_css_test.go`): wide title must state `min-width: 0`,
  `white-space: nowrap`, `overflow: hidden`, `text-overflow: ellipsis` and **must
  not** state `overflow-wrap: anywhere`; the phone rule for the same selector must
  state `white-space: normal` and `overflow-wrap: anywhere`. This supersedes the
  old wide-grid assertion because `overflow-wrap: anywhere` on the wide title *is*
  the defect.
- Extended `TestAppCSSCalendarStacksTheMonthGridOnAPhone` with
  `.calendar-cell .calendar-events` → `max-height: none`, `overflow: visible` (the
  candidate regression found while measuring: the cap applied at phone width too
  and cut the stacked list to two rows; the 390px full-page capture went
  3504 → 2235px tall. Caught from the pixels, then fixed and pinned).
- Co-edited `TestAppCSSHoverReachesTheUnderlineLessAnchors`
  (`state_css_test.go`) — its exact-selector lookup names the hover group, which
  gained `.grid-event:hover`, and its doc comment now says the group's one
  non-anchor member is the hour grid's `div[tabindex="0"]`. Extension of ticket
  06's group, not a relaxation of it; the rest/focus assertions are untouched.
- New `TestAppCSSCalendarGridEventAnswersThePointer`
  (`calendar_grammar_css_test.go`): the hover group states `outline: 2px solid
  var(--accent)` and `outline-offset: -2px`.

`TestAppCSSCalendarStacksTheMonthGridOnAPhone`,
`TestAppCSSCalendarStackedCellShowsItsDayAndKeepsCreate` and the phone half of the
title test pass unchanged apart from the added list assertion: the stacked cell is
still `display: block; height: auto; overflow: visible`.

## Measured, before → after (PIL over PNGs; no custom browser probe)

Built from this tree, served on **:8082** (a fresh binary, `CGO_ENABLED=0 go
build -o /tmp/t09-server-new ./cmd/webmail`, `WEBMAIL_CONFIG=/tmp/t09.toml`, key
from `openssl rand -base64 32`), captured with `/tmp/shots-bin -base
http://127.0.0.1:8082 -pages calendar -out .scratch/ui-audit/ticket-09-shots`
→ "captured 8 images, 0 failed", "no horizontal overflow" at every viewport,
~10s. **:8080 was never touched.**

Horizontal border lines detected in `calendar-1440x900-light.png` at y = 223,
303, 383, 463, 543, 623, 703 → six rows of exactly **80px (5rem)**; same seven
lines in `calendar-1440x900-dark.png`, in `calendar-820x1180-*.png`, and in
`calendar-3072x1728-light.png`. So:

| | before (`/tmp/t09-before.json` + phase 0) | after (PNGs above) |
|---|---|---|
| tallest week row | **3850px** | **80px** (all six rows 80px, ±0) |
| busiest cell | 2026-11-18, 18 events, 3850px | 2026-11-18, capped: 2 rows, 80px |
| per event | 11 wrapped lines, each underlined, `textOverflow: clip` | 1 line, `sp…`, one underline |
| separation | none (`borders: 0px/0px`) | 1px `--border` rule, visible in both themes |

The busy cells (`calendar-1440x900-light.png` / `-dark.png`, x 517–790, y
463–543, inspected at 3× as `/tmp/t09-busycell-light-3x.png` /
`-dark-3x.png`) read: `18 | 10:00–11:00 ● sp… / ─── / 10:00–11:00 ● sp…` — two
distinct bands with a hairline between them, no 11-line fragment, no per-line
underline, in both themes.

Fixture noise, not a UI defect: the reference month is populated with
`spike-event-*` / `spike-grid-*` debris from `cmd/smoke`, which is why every cell
label reads `sp…`. That debris is also the reason the title box (~27px at a
~135px column, after the time label) shows so few characters — see the residual
risk below.

## Phone: unchanged, with one recorded delta

`calendar-390x844-light.png` / `-dark.png` are the unchanged stacked list: each
cell names its own day, lists **every** event, full title, no ellipsis, no clip
(crop compared against `/tmp/t09-before/calendar-390x844-*.png`).
`calendar-390x844-light.png`, full page: 3504px before → **3562px** after. The
+58px is exactly the 1px separators between adjacent stacked events (58 such
pairs in the month); nothing else moved, and the mid-measurement regression (the
desktop cap reaching the phone list, 2235px) was fixed before the final capture.
`.grid-event:hover` has no phone consequence (hover is not a touch state).

## NOT MEASURED

- Hover, focus and drag states: no state capture exists (the shots tool drives no
  pointer), so `.grid-event:hover` and the focus ring are pinned structurally
  only. **Not measured.**
- How many events each clipped desktop cell hides: that needs a DOM count, i.e.
  the probe that hung, so it is not re-derived. It is 2 visible rows of the 18 for
  the fixture's busy days at 1440, read off the PNG.
- The event editor opened from a truncated row link (recovery path) — no
  screenshot of that state (ticket 12's compose-reply lane has the same gap).

## Gate (this order; the full suite expunges test1's INBOX)

1. `go test -count=1 ./internal/server/` → **exit 0** (`ok … 4.733s`).
2. `gofmt -l .` → **exit 0**, 0 files listed.
   `CGO_ENABLED=0 go build ./...` → **exit 0**.
   `go vet ./...` → **exit 0**.
   `go test -count=1 ./...` → **exit 0**, 30 packages `ok`, no failures.
3. `scripts/seed-mail.sh test1` → `test1: appended 50 fixture messages`; IMAP
   `INBOX` MESSAGES = **50**.

`z-index:` count still 4, one `@media (max-width: 48rem)` family (8 occurrences,
none added), no added `filter:`, `box-shadow`, `transition`, `@keyframes`,
`backdrop-filter`, `!important` or `letter-spacing`. No new colour token, no new
radius, no new media query.

## Co-edited assertions and why

- `TestAppCSSCalendarCellTitlesStayInsideTheirColumn` — the wide-grid assertion
  `overflow-wrap: anywhere` *is* the defect; superseded by the one-line ellipsis,
  with the wrapping moved to the phone half.
- `TestAppCSSHoverReachesTheUnderlineLessAnchors` — its selector string names the
  hover group, which gained `.grid-event:hover`; extended, not weakened.
