I have verified everything from source. Note: no write-capable tool is available in this session, so I return the complete artifact here for the runtime to persist.

```markdown
# Review — ticket 09, handler/template side (month-cell event cap and "+M more")

Reviewed against `.scratch/webmail-v1.10/issues/09-calendar-desktop-cells.md`, the
two passes (`.scratch/ui-audit/ticket-09-pass.md`, `ticket-09-followup.md`), the
working-tree delta (`watchdog_diff` for `internal/server` and `templates`; the
diff touches `calendar.go` +24 lines, `calendar.html` +2 lines, three CSS-test
files, plus untracked `calendar_cell_count_internal_test.go`), and `static/app.css`
read only to confirm which element each rule serves.

## Verdict table

| Check | Verdict |
| --- | --- |
| 1. Count is truthful (agrees with `nth-child(n+2)`; add-affordance not counted) | PASS |
| 2. `+M more` appears exactly at the boundary (0/1/2/18) | PASS |
| 3. Target is right (`view=day&date=…` parses; day view shows all events) | PASS |
| 4. A11y of the cap (display:none rows out of tree/tab order; link is the route; text is its name) | PASS |
| 5. Phone correctness (every event, no count, nothing hidden) | PASS |
| 6. Test quality (value + href asserted; real template) | PASS |
| 7. No regressions in agenda/day/week | PASS |

Evidence, per check:

1. `HiddenEvents() = max(len(d.Events)-monthCellEvents, 0)` (`calendar.go:260`,
   `monthCellEvents = 1` at :252). The CSS hides `.calendar-cell
   .calendar-event:nth-child(n+2)` (`app.css:2507-2509`) — `display: none`, not an
   overflow clip; the guard `max-height: 1.5rem` on `.calendar-events`
   (`app.css:2496`) only re-asserts the bound. The `ul.calendar-events`'s only
   element children are the `li.calendar-event` rows (template lines 126-134), so
   `nth-child` counts exactly the events; the cell's create affordance
   (`a.cell-date`, template line 124) is a sibling of the `ul`, not of the `li`s,
   so it can never be counted as an event row or shield one from `n+2`.
2. Rendered output: **0 events** — `{{if .Events}}` is false, so no list and no
   count, just the create anchor. **1 event** — one `li` (never matched by
   `n+2`), `HiddenEvents()` = 0 so `{{if .HiddenEvents}}` is false: no count.
   **2 events** — both `li`s in the document, the second `display:none`, and
   `<a class="cell-more" href="/calendar?view=day&date=…">+1 more</a>`. **18
   events** — 18 `li`s, 17 hidden, `+17 more`. No off-by-one; the same cases are
   pinned in `TestMonthCellHiddenEventCountIsTruthful`
   (`calendar_cell_count_internal_test.go:40-62`).
3. `MoreURL()` = `calendarHref(viewDay, d.key)` (`calendar.go:263`), which emits
   `"/calendar?view=" + string(view) + "&date=" + date.Format(anchorLayout)` with
   `anchorLayout = "2006-01-02"` (:2122, :2232-2234). The GET handler parses
   exactly those query names through `parseCalendarView` (which accepts `day`)
   and `parseAnchorDate` (`calendar.go:489-490`). The day view shows **all**
   events: `materializeDays(..., true)` puts every timed occurrence into
   `GridBlocks` and every all-day one into `AllDay` (:2311-2319), `layoutGrid`/
   `assignLanes` place every block with no cap (:2365-2443), and the day/week
   template branch renders the whole `range .AllDay` and `range .GridBlocks`
   (`calendar.html:65-95`). So the count never points somewhere that also hides.
4. The hidden rows are removed by `display: none` (`app.css:2507`), which takes
   them out of both the accessibility tree and tab order (their embedded
   `.title` anchors stop being tab stops); the `max-height` clip is only a
   secondary guard on the visible row. `+M more` is an ordinary `<a href>`,
   keyboard-reachable and script-free, and its visible text `+{{.HiddenEvents}}
   more` is its whole content — no icon, no `title`, no `aria-label` that could
   contradict it (`calendar.html:136`, `app.css:2517-2520` declares only size and
   nowrap; the CSS test bans `color:`/`text-decoration`/`background` on it).
5. The markup is shared and the wide rules do the cutting: within the single
   `@media (max-width: 48rem)` query (`app.css:2570`), rows come back
   (`.calendar-event:nth-child(n+2) { display: flex }`, :2637-2639) and the count
   is dropped (`.cell-more { display: none }`, :2641-2643). On phone the count
   is in the DOM but not rendered, not announced, not focusable — no leak.
   Pinned by `TestAppCSSCalendarStacksTheMonthGridOnAPhone`
   (`calendar_narrow_css_test.go:28-29`).
6. The template test renders the real embedded set:
   `renderTemplate` → `web.ParseTemplates(webmail.Templates())`
   (`history_urls_internal_test.go:22-37`), not a stub. It asserts the exact
   text `+17 more`, the exact escaped href
   `<a class="cell-more" href="/calendar?view=day&amp;date=2026-11-19">+17
   more</a>`, exactly two `cell-more` controls for the two days past the limit,
   and that all 18+1+2 event rows are still in the document
   (`calendar_cell_count_internal_test.go:82-111`). `TestMonthCellMoreLinkOpensTheDay`
   (:69-73) pins the href value; the CSS test
   `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` pins the sheet side. A
   wrong cap or count fails these.
7. `monthCellEvents` is referenced only by `HiddenEvents` (`calendar.go:252,260`
   and the new tests); `.HiddenEvents` is rendered only in the month-grid branch
   (`calendar.html:136`). The agenda branch and the day/week hour grid never
   touch it, and the CSS selectors are scoped to `.calendar-cell`, so agenda and
   hour-grid surfaces are untouched.

## Findings

- **P2 — the cap is stated twice with nothing binding the two statements.**
  `monthCellEvents = 1` (`calendar.go:252`) and the CSS's literal
  `nth-child(n+2)` (`app.css:2507`) must agree or `HiddenEvents` lies; today
  they agree, but `TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` pins the
  CSS rule only against a hard-coded selector string, so raising the constant to
  2 would compile green while the sheet still hides from row 2 and every count
  is overstated by one. Smallest fix: build the selector from the constant in
  that test (e.g. assert the rule
  `".calendar-cell .calendar-event:nth-child(n+" + (monthCellEvents+1) + ")"`
  exists), so the two statements can only move together. Report-only; nothing
  is wrong today.
- No P0/P1 findings. `No issues found.` at blocking severity.

## Verdict

**APPROVED.** The count is computed off the day's own event list, the boundary
cases are exact, the target view exists, parses the same date format, and shows
every event, the hidden rows are truly out of the tree and tab order with the
link as the sole announced route, the phone render shows everything with no
count, the tests render the real template and would catch a wrong cap or count,
and no other view is affected. The single P2 above is a hardening suggestion for
a follow-up pass, not a merge blocker.
```

---

Reply (≤16 lines):

- **Verdict: APPROVED.** Checks: 7 PASS, 0 FAIL, 0 NOT VERIFIED. No P0/P1; one P2.
- Boundary cases: **0 events** → no list, no count (just the create anchor). **1** → one row, no count. **2** → `+1 more`, second row in DOM but `display:none`. **18** → `+17 more`, 17 hidden.
- Day view shows **all** events: every timed occurrence becomes a `GridBlock`, every all-day one an `AllDay` entry; `layoutGrid`/`assignLanes` have no cap, and the template ranges over both fully.
- Hidden rows are removed by `display: none` (`app.css:2507`), not an overflow clip — so yes, truly out of the a11y tree and tab order; `+M more` (plain anchor, visible text = accessible name, no aria-label/title) is the sole keyboard route. The `max-height` clip is only a secondary guard.
- Count **cannot leak to phone**: inside the one 48rem query the rows return (`display: flex`) and `.cell-more { display: none }` drops it from render, announcement, and tab order; pinned by `TestAppCSSCalendarStacksTheMonthGridOnAPhone`.
- Top findings (all P2, only one worth recording): (1) `monthCellEvents = 1` and the CSS's literal `nth-child(n+2)` are stated twice with no test binding them — raising the constant would desync the count silently; build the CSS test's selector from the constant. No other findings.
- Tests verified real: `renderTemplate` executes `web.ParseTemplates(webmail.Templates())`, and the count/href/row assertions would fail on a wrong cap or count.
- Note: no write-capable tool in this session — the artifact above is returned complete for the runtime to persist.
- Artifact path: `/home/claude/webmail/.scratch/ui-audit/review-ticket-09-handler.md`