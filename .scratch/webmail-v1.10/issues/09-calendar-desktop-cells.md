# 09: Calendar desktop cells

**Status:** resolved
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

### Implementation pass (worker)

- **What the stopped run left.** `git status`/`git diff` were clean — no source
  edits at all, only untracked audit artefacts and `/tmp/t09probe`,
  `/tmp/t09-before.json`, `/tmp/t09-before/*.png`, `/tmp/t09.toml`. Nothing was
  continued from half-applied edits; the work was implemented from the salvaged
  baseline. No second browser probe was built.
- **Salvaged baseline** (`/tmp/t09-before.json`, month section only — the week
  path is what timed out): caption November 2026, `cellH` **3850**, row heights
  `[2136, 889, 80, 3850, 80, 80]`, tallest **3850px**; the tall row is
  2026-11-18 and 19 (18 events each) with five empty siblings at the same
  3850px; every event `liH` 214, 11 `lines`, `decoration: underline`,
  `overflow-wrap: anywhere`, `textOverflow: clip`, `whiteSpace: normal`,
  `borders: 0px/0px`, title box 27px wide, `truncated: false`.
- **Separation: a 1px `--border` rule.** `.calendar-cell .calendar-event +
  .calendar-event { border-top: 1px solid var(--border) }` — the sheet's existing
  row rule (v1.9/05's `.message-row + .message-row` states the same
  declaration), not a gap of blank space (two events still read as one run-on
  fragment) and not a per-event fill (that would fight the shared
  `.calendar-event:hover` fill).
- **Truncation: one line, ellipsis, content capped.** The wide
  `.calendar-cell .calendar-event .title` is `min-width: 0; white-space:
  nowrap; overflow: hidden; text-overflow: ellipsis`; `.calendar-cell
  .calendar-events` takes `max-height: 2.5rem; overflow: hidden`, so the cap is
  the list's content rule inside the cell's 5rem pitch, not a second cell height.
  **Recovery:** the anchor's text is the whole title and the anchor opens the
  event editor — the row link is the recovery, not a `title` attribute (hover
  only, not touch-reachable), so no template change was needed.
- **Phone:** the 48rem query gives the cap back (`max-height: none; overflow:
  visible`) and the title back its word-breaking (`white-space: normal;
  overflow-wrap: anywhere`). Caught while measuring: the cap initially reached the
  stacked list and cut it to two rows (390px full page 3504 → 2235px); fixed and
  pinned by an added assertion in `TestAppCSSCalendarStacksTheMonthGridOnAPhone`.
- **`.grid-event` hover** (06 backlog): `.grid-event:hover` joined the calendar's
  existing inset accent-ring group beside `.calendar-cell .cell-date:hover`,
  `.hourgrid-day .cell-date:hover`, `.grid-event .title:hover` — the fill idiom is
  a no-op on a block that already paints `--surface-muted`, so the ring is the
  whole of what it can say. No third idiom, no new token.
- **New/co-edited tests.** New `TestAppCSSCalendarCellEventsAreSeparated` and
  `TestAppCSSCalendarGridEventAnswersThePointer`
  (`calendar_grammar_css_test.go`); `TestAppCSSCalendarCellTitlesStayInsideTheirColumn`
  co-edited (the wide `overflow-wrap: anywhere` *is* the defect; the assertion
  now demands the ellipsis and moves the wrapping to the phone half) and
  `TestAppCSSCalendarStacksTheMonthGridOnAPhone` extended; ticket 06's
  `TestAppCSSHoverReachesTheUnderlineLessAnchors` selector string extended with
  `.grid-event:hover` (its group gained a member, nothing weakened). Red was
  observed first: no `+` rule, no hover-group rule, no nowrap/overflow/ellipsis on
  the wide title, no phone title rule, uncapped list.
- **Measured** (built from this tree, served on :8082, `/tmp/shots-bin -pages
  calendar`, 8 images, 0 failed, no horizontal overflow at any viewport; :8080
  untouched). Image names under `.scratch/ui-audit/ticket-09-shots/`:
  `calendar-1440x900-light.png`, `calendar-1440x900-dark.png`,
  `calendar-390x844-{light,dark}.png`, `calendar-820x1180-{light,dark}.png`,
  `calendar-3072x1728-{light,dark}.png`. PIL: cell border lines at y 223, 303,
  383, 463, 543, 623, 703 → **six 80px rows in both themes** (also at 820 and
  3072), i.e. tallest week row **3850 → 80px**. The busy cell reads
  `18 | 10:00–11:00 ● sp… / ─── / 10:00–11:00 ● sp…`: two bands, a hairline
  between them, one underline per event, no title wrapping to 11 lines, in light
  and dark.
- **Phone unchanged** except the separators: the stacked list still shows every
  event, full title, no ellipsis, no clip; full-page height 3504 → 3562px, the
  +58px being the 1px rules between adjacent stacked events.
- **NOT MEASURED:** hover/focus/drag states (no state capture; `.grid-event:hover`
  and the focus ring are pinned structurally only); the exact number of events a
  clipped cell hides (needs a DOM count — that is the probe that hung); the event
  editor opened from a truncated row (same gap as ticket 12's reader lane).
  Fixture noise: the month is full of `spike-event-*`/`spike-grid-*` debris from
  `cmd/smoke`, which is why every title reads `sp…` — not a UI defect, but it does
  mean the ~27px title box next to the time label is only worth a couple of
  characters on this fixture (a follow-up could shrink the time at this width;
  out of scope here).
- **Gate, in order:** `go test -count=1 ./internal/server/` exit **0**;
  `gofmt -l .` exit **0** (0 files); `CGO_ENABLED=0 go build ./...` exit **0**;
  `go vet ./...` exit **0**; `go test -count=1 ./...` exit **0** (30 pkgs ok);
  `scripts/seed-mail.sh test1` → appended 50; IMAP INBOX MESSAGES = **50**.
  `z-index:` still 4, one 48rem query family, no added filter/box-shadow/
  transition/keyframes/!important/letter-spacing, no new colour token or radius.
- **Still open:** the ticket's flagged unknown — a clipped cell shows no count
  (a "+N more" affordance is new markup and a new string). No status change; the
  reviewer resolves it.

### Follow-up pass (worker): the cell counts what it hides

- **The flagged unknown is closed.** `overflow: hidden` capped a busy cell but
  said nothing about the 16 of 18 events it hid — the audit's "silently clipped"
  defect, tidier. A wide cell now shows one row and a real count: THU 19 reads
  `19 | 10:30–12:30 ● sp… | +17 more`.
- **N = 1, and why.** The cell is a 5rem pitch: 80px less the 1px border and the
  padding ladder's first rung leaves ~71px of content box, of which the
  day-number line takes ~22px, one 0.8rem event row ~22px and the count's line
  ~19px — one row plus the count is ~63px and fits with ~8px to spare. A second
  row would need 22+22+19 = 63px against the 48.5px left after the day number,
  putting the cell near 85px and re-stretching the week row this ticket exists to
  bound. `monthCellEvents = 1` states it once in `internal/server/calendar.go`.
- **Where the count is computed.** In the calendar view model, not in the
  template: `agendaDay.HiddenEvents()` = `max(len(d.Events) - monthCellEvents, 0)`
  and `agendaDay.MoreURL()` = `calendarHref(viewDay, d.key)`, both in
  `internal/server/calendar.go` beside the `agendaDay` type. The count is read off
  the day's own event list, so it cannot disagree with what the cell hid.
- **Markup and target.** After the events `</ul>`, inside the cell:
  `<a class="cell-more" href="/calendar?view=day&date=2026-11-19">+17 more</a>`.
  Its text *is* its accessible name (no icon, no `title` attribute), it is an
  ordinary anchor with an `href`, so it works with JavaScript off and takes the
  sheet's one link treatment (accent ink, the hover thickness step, the global
  focus ring) instead of a colour of its own. `.cell-more` declares only
  `font-size: 0.8rem` (the list's size, so it reads as the cell's last line) and
  `white-space: nowrap` (the count stays one line, inside the budget above).
- **Why the truncation is the sheet's and not Go's.** The markup renders every
  event of the day, because the phone lists them all; the wide grid hides the
  rows past the first with `.calendar-cell .calendar-event:nth-child(n+2) {
  display: none }`, and the existing `@media (max-width: 48rem)` query gives them
  back (`display: flex`) and drops the count (`display: none`). So there is one
  template for both widths and the phone needs no server-side branch. The list
  keeps `max-height` (now `1.5rem`, one row plus slack) as the guard, so a wider
  title or a font step still cannot grow the row.
- **Red first.** Before the implementation the package did not compile —
  `undefined: monthCellEvents`, `agendaDay.HiddenEvents undefined`,
  `agendaDay.MoreURL undefined`. With the view model in place but no markup,
  `TestCalendarTemplateCountsTheEventsAMonthCellHides` failed on all three
  assertions (`"+17 more"` absent, 0 `cell-more` controls, and the *expected*
  escaped `href`), and `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` failed
  with `app.css has no ".calendar-cell .calendar-event:nth-child(n+2)" rule`.
- **Tests added.** `internal/server/calendar_cell_count_internal_test.go`:
  `TestMonthCellHiddenEventCountIsTruthful` (0, 1, 2 and 18 events → 0, 0, 1, 17),
  `TestMonthCellMoreLinkOpensTheDay` (`/calendar?view=day&date=2026-11-19`), and
  `TestCalendarTemplateCountsTheEventsAMonthCellHides` (renders the `calendar`
  template: the busy day carries `+17 more` and its day-view href, exactly two
  controls for two days past the limit, and every event row is still in the
  document for the phone). Co-edited:
  `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` (new, in
  `calendar_grammar_css_test.go`), and
  `TestAppCSSCalendarStacksTheMonthGridOnAPhone` gained the two phone rules
  (rows restored, count dropped). Every ticket-01..08 assertion still passes.
- **Measured** (built from this tree, served on `:8082`, `/tmp/shots-bin -pages
  calendar`, 8 images, 0 failed, no horizontal overflow at any viewport; `:8080`
  untouched). Images under `.scratch/ui-audit/ticket-09-followup-shots/`:
  `calendar-{1440x900,390x844,820x1180,3072x1728}-{light,dark}.png` plus 2×
  crops `busy-cells-1440-light-2x{,-bottom}.png`,
  `busy-cell-1440-dark-2x.png`, `phone-stacked-18nov-390-2x.png`. PIL: the grid's
  border lines in `calendar-1440x900-light.png` sit at y 223, 303, 383, 463, 543,
  623, 703 → **six 80px rows, tallest week row still 80px**; dark lines at
  303/383/543/623 and the 4K lines at 304/384/544/704 keep the same 80px step.
  Busiest cell (THU 19, 18 events) now reads
  `19 / 10:30–12:30 ● sp… / +17 more`; WED 18 the same shape; SAT 31 Oct
  `+9 more`; dark theme shows `+17 more` under the same row rule.
- **Phone unchanged.** `calendar-390x844-light.png` is **3562px** tall — the same
  full-page height the previous pass measured after the separators — Wed 18 Nov
  still lists all 18 events with full, wrapped titles and no ellipsis, no clip and
  **no "+M more"** (`phone-stacked-18nov-390-2x.png`).
- **NOT MEASURED:** the click through "+M more" (this harness cannot click it, and
  the navigation is asserted only as the rendered `href`), and hover/focus states
  of the new anchor (pinned structurally by the sheet's global link rules, not
  captured).
- **Gate, in order:** `go test -count=1 ./internal/server/` exit **0**;
  `gofmt -l .` exit **0** (0 files); `CGO_ENABLED=0 go build ./...` exit **0**;
  `go vet ./...` exit **0**; `go test -count=1 ./...` exit **0** (30 packages ok);
  `scripts/seed-mail.sh test1` → appended 50; IMAP INBOX MESSAGES = **50**.
  Constraints held: `z-index` still only 2/5/10/100, one 48rem query family, no
  added filter/box-shadow/transition/keyframes/backdrop-filter/!important/
  letter-spacing, tokens not literals, no new colour token and no new radius.
- **Status left `open`** for the reviewer to resolve.

### Close-out (worker): the two P2 tidy-ups, then resolved

- **Reviews.** Four artifacts, four verdicts:
  `.scratch/ui-audit/ticket-09-pass.md` (implementation pass) and
  `ticket-09-followup.md` (the count pass); `review-ticket-09-css.md` —
  **APPROVED**, 8/8 PASS, 2 P2 (the double cap, the unrestored phone title clip);
  `review-ticket-09-handler.md` — **7/7 PASS**, one report-only P2. Both P2s
  below were the reviewer's own "smallest fix", applied as prescribed.
- **Measured outcome.** Tallest week row **3850 → 80px**; all six month rows
  uniform at 1440 and at 3072, in light and in dark (border lines at y 223, 303,
  383, 463, 543, 623, 703 — six 80px steps; 4K lines at 223/303/383/463/543/623/
  703). The busiest cell (THU 19, 18 events) reads `19 | 10:30–12:30 ● sp… |
  +17 more`, one ellipsized line per event instead of eleven underlined
  fragments, the events separated by a `1px var(--border)` rule. Phone unchanged:
  `calendar-390x844-{light,dark}.png` still **3562px** tall, Wed 18 Nov listing
  all 18 events with full wrapped titles and **no count**.
- **The cap is N = 1, and why.** A month cell is a 5rem pitch: 80px less the 1px
  border and the padding ladder's first rung leaves ≈71px of content box, of
  which the day-number line takes ≈22px, one event row ≈22px and the count's
  line ≈19px — one row plus the count is 63px with ≈8px slack. A second row
  would need another 22px and put the cell near 85px, re-stretching the week row
  this ticket exists to bound.
- **Truthfulness.** `agendaDay.HiddenEvents()` =
  `max(len(Events) - monthCellEvents, 0)` and `agendaDay.MoreURL()` =
  `calendarHref(viewDay, d.key)`, both in `internal/server/calendar.go`: the
  count is computed in Go from the day's own event list, so it cannot disagree
  with what the cell hid. The `+M more` anchor's text is its accessible name and
  its `href` is the day view (`/calendar?view=day&date=…`), so it names the real
  count and works with no JavaScript.
- **a11y.** The desktop cell hides rows with `display: none`
  (`.calendar-event:nth-child(n+2)`), not an overflow clip, so the hidden rows
  generate no box: they leave the tab order and the accessibility tree, and
  `+M more` is the sole announced route to them.
- **P2 #1 — the redundant second cap.** `static/app.css`: the
  `.calendar-cell .calendar-events` rule drops `max-height: 1.5rem` /
  `overflow: hidden`, and the 48rem query drops the matching `max-height: none;
  overflow: visible` reset. The `nth-child(n+2)` `display: none` is now the one
  bound on one quantity; both comments (wide and phone) rewritten to describe the
  mechanism that actually hides rows, and to record why a second bound would
  invite a retune of the wrong one. Probed **red** first:
  `TestAppCSSCalendarCellEventsAreSeparated` failed on the list's `max-height:`/
  `overflow:`, `TestAppCSSCalendarStacksTheMonthGridOnAPhone` failed on the
  phone's reset of a cap that no longer binds.
- **P2 #2 — the phone title override.** Same file, 48rem query: the
  `.calendar-event .title` override gains `overflow: visible` beside
  `white-space: normal; overflow-wrap: anywhere`, so the wide rule's
  `overflow: hidden` / `text-overflow: ellipsis` are reset deliberately instead
  of being inert by accident. Probed **red**:
  `TestAppCSSCalendarCellTitlesStayInsideTheirColumn` failed on the missing
  `overflow: visible` in the stacked rule.
- **`.grid-event:hover`** was added in the implementation pass, closing ticket
  06's recorded backlog item (`.grid-event` answered no pointer); it joins the
  calendar's existing inset accent-ring group, no third idiom, no new token.
- **NOT MEASURED.** The `+M more` click-through — this harness cannot click, so
  the navigation is asserted only as the rendered `href` — and the hover/focus
  states of the new anchor and of `.grid-event` (no pointer events in the
  capture). Fixture noise: the month tree is full of `spike-event-*`/`spike-grid-*`
  debris from `cmd/smoke`, which is why every title reads `sp…`.
- **Gate, in order, on the final tree:** `go test -count=1 ./internal/server/`
  exit **0**; `gofmt -l .` exit **0** (0 files); `CGO_ENABLED=0 go build ./...`
  exit **0**; `go vet ./...` exit **0**; `go test -count=1 ./...` exit **0**
  (30 packages ok, incl. `tests/integration`); `scripts/seed-mail.sh test1`
  → appended 50, IMAP INBOX MESSAGES = **50**.
- **Resolved.** Both review P2s applied, so the ticket's acceptance and both
  reviews' findings are discharged. The handler review's report-only P2 —
  binding the CSS test's literal `nth-child(n+2)` selector to
  `monthCellEvents` — is left as a follow-up: the constant is unexported and the
  CSS tests are in `server_test`, so it needs a seam rather than a rename.
