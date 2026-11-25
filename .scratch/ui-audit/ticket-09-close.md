# Ticket 09 — close-out pass (worker)

Both review P2s applied as the reviewer prescribed, the ticket resolved, and a
checkpoint commit taken. Behaviour the reviews approved is untouched.

## P2 #1 — the redundant second cap (`static/app.css`)

Reviewer's "smallest fix": keep the `nth-child` bound as the single mechanism and
delete the `max-height`/`overflow` pair plus the matching phone reset.

- `.calendar-cell .calendar-events` (`static/app.css:2484`): dropped
  `max-height: 1.5rem; overflow: hidden`. The rule now carries `font-size:
  0.8rem` only, with a comment rewritten to name `.calendar-event:nth-child(n+2)
  { display: none }` as the whole of the bound and to record why a second bound
  on one quantity is a drift trap (a lone retune of the cap cutting a mid-glyph
  line the row hiding had already prevented).
- The `@media (max-width: 48rem)` `.calendar-cell .calendar-events` rule: dropped
  `max-height: none; overflow: visible` and the comment that justified them; it
  keeps `margin-top` and `font-size: 0.85rem`. The phone has no cap to undo.
- The wide `nth-child(n+2)` comment was left as-is: it already described the
  hiding mechanism ("One event row, then the count…") and is now the only one.

**Red first.** Before the CSS edit, two assertions failed:

- `TestAppCSSCalendarCellEventsAreSeparated` — the list rule still stated
  `max-height:` and `overflow:`.
- `TestAppCSSCalendarStacksTheMonthGridOnAPhone` — the phone rule reset a cap the
  wide grid no longer has.

## P2 #2 — the phone title override (`static/app.css`)

Reviewer's "smallest fix": add `overflow: visible` to the phone override.

- The 48rem `.calendar-cell .calendar-event .title` rule now states
  `white-space: normal; overflow-wrap: anywhere; overflow: visible`, with a
  comment saying the reset is stated rather than left inert by accident, so a
  later edit to the wide title rule cannot leak its clip onto the stacked cell.

**Red first.** `TestAppCSSCalendarCellTitlesStayInsideTheirColumn` failed on the
missing `overflow: visible` in the stacked rule.

Test-side edits: `internal/server/calendar_grammar_css_test.go` (assert one bound:
no `max-height`/`overflow` on the list; the `max-height` "guard" assertion in
`TestAppCSSCalendarCellShowsOneRowAndCountsTheRest` removed with it) and
`internal/server/calendar_narrow_css_test.go` (phone map entry and docstrings
updated; new assertion that the stacked list resets nothing).

## Gate (in the prescribed order, on the final tree)

| step | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | **0** |
| `gofmt -l .` | **0** (0 files listed) |
| `CGO_ENABLED=0 go build ./...` | **0** |
| `go vet ./...` | **0** |
| `go test -count=1 ./...` | **0** (30 packages ok, incl. `tests/integration` 48.8s) |
| `scripts/seed-mail.sh test1` | **0** — appended 50; IMAP INBOX MESSAGES = **50** |

`gofmt -l .` initially listed the two edited test files (a wrapped `if` header);
reflowed into `list := …; if …` and the final run lists nothing.

## Measure (built from this tree, served on `:8082`, `/tmp/shots-bin -pages calendar`)

8 images, 0 failed, no horizontal overflow at any viewport; `:8080` untouched;
server killed after capture. Images in `/tmp/t09close-shots/`
(`calendar-{1440x900,390x844,820x1180,3072x1728}-{light,dark}.png`).

- **Tallest week row still 80px, six rows uniform.** PIL border lines in
  `calendar-1440x900-light.png` at y **223, 303, 383, 463, 543, 623, 703** → six
  80px steps; the same seven lines at the same y in the dark capture; 4K capture
  lines at 223/303/383/463/543/623/703 → the same 80px step.
- **Busiest cell unchanged.** THU 19 reads `19 / 10:30–12:30 ● sp… / +17 more`,
  one ellipsized line per event, a `1px` rule between events; WED 18 the same
  shape; dark identical.
- **Phone unchanged.** `calendar-390x844-light.png` is **3562px** tall (identical
  to the previous pass), Wed 18 Nov lists all 18 events with full wrapped,
  underlined titles, **no ellipsis and no `+M more`**; dark the same height.

## Ticket resolved

`.scratch/webmail-v1.10/issues/09-calendar-desktop-cells.md`: `**Status:** open`
→ `**Status:** resolved`, plus a dated close-out block under `## Comments`
recording the four artifacts and verdicts, the measured outcome and the cap's
arithmetic (`N = 1`), the truthfulness and a11y mechanisms, both P2s and where
they landed, `.grid-event:hover` closing ticket 06's backlog item, what is NOT
measured (`+M more` click-through, hover/focus states), and the gate exit codes
with the post-seed IMAP count.

## Commit

- `git status --porcelain` read first; staged with an explicit pathspec.
- Excluded: every `.png`, `.scratch/ui-audit/ticket-09-{shots,followup-shots}/`,
  `shots/`, `tools/browser-smoke/shots`, and this file
  (`.scratch/ui-audit/ticket-09-close.md`).
- Verified after staging: **0** `.png` staged, **0** ELF staged (magic
  `7f454c46` checked per staged file). Secret scan of `git diff --cached`
  (password/passwd/secret/api-key/private-key/GitHub & Gitea token patterns):
  **0 hits** — the only matches were the word "token" in prose about CSS design
  tokens.
- **`f8772c1` — `v1.10: calendar desktop cells (ticket 09)`**, 12 files,
  +1085 / −20. No push, tag, amend, rebase, reset or stash.
- Still dirty after the commit (untracked, deliberately not committed): the
  pre-existing `.scratch/ui-audit/` backlog from tickets 06/07 (close/followup/
  pass/review md's and their shot directories), `shots/`,
  `tools/browser-smoke/shots`, and this artifact. No tracked file is modified.

## Left as a follow-up

The handler review's report-only P2 — binding the CSS test's literal
`nth-child(n+2)` selector to `monthCellEvents` — needs a seam rather than a
rename: the constant is unexported and the CSS tests live in `server_test`.
Recorded in the ticket's close-out.
