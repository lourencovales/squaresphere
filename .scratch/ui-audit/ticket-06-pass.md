# Ticket 06 — the state primitive: pass report

Tree `719c032` + uncommitted changes (no commit, push, tag or stash). Ticket
`**Status:**` left `open` for the reviewer.

Seven defects, one line each — where it landed:

1. **`:disabled` had no rule.** Grouped `button:disabled, input:disabled,
   select:disabled, textarea:disabled` → `--text-muted` ink, `--border` edge,
   `cursor: not-allowed`, plus a `.btn-primary/.btn-secondary/.btn-danger:disabled`
   block that restates the fill (a class fill beats the element group). No
   `opacity`, no new token.
2. **No `a:hover`.** One global `a:hover { text-decoration-thickness: 2px }` beside
   `a { color: var(--accent) }`; ink unchanged, no per-surface anchor hover.
3. **Row hover inconsistent.** One rule for all four rows
   (`.folder-link:hover, .calendar-event:hover, .contact-row:hover,
   .message-row:hover { background: var(--surface-muted) }`); the two existing
   per-surface rules deleted.
4. **Indicator shifted layout.** `.htmx-indicator { visibility: hidden;
   min-height: var(--space-4); margin: 0 }`, request state `visibility: visible`.
5. **Five bare-paragraph empty states.** One `.empty-state` primitive
   (`margin: 0; padding: var(--space-3); color: var(--text-muted)`), five retired
   selectors deleted, ten template sites now `class="panel empty-state"`.
6. **Three button hover idioms.** One boxed idiom
   (`button:hover, .btn-secondary:hover, .btn-danger:hover { border-color:
   var(--accent) }`), `filter: brightness()` gone from the sheet entirely, plus
   the supervisor-approved primary exception
   (`.btn-primary:hover { border-color: var(--border-control) }`).
7. **`aria-current` scoped to `.calendar-views`.** One global
   `a[aria-current="page"] { font-weight: 600; text-decoration: underline }`;
   `.folder-link.selected` and the calendar's scoped rule deleted, the sidebar
   fill and the phone chip border moved to the attribute selector.

## Indicator slot — the mechanism

`visibility`, not layout. The element and its text stay in the box model in both
states; only paint changes between `hidden` and the `.htmx-request` state's
`visible`. `margin: 0` keeps the slot to the line itself, `min-height:
var(--space-4)` holds it even for a text-less render. htmx 4's own injected
indicator CSS already toggles `visibility`, and an adopted style sheet loses to
the document's, so this rule governs.

Measured cost of the reservation on `mail-1440x900-light.png`: the "50 messages"
count row sits at y **194** before and y **217** after — a **23px** line now always
in flow.

## The six co-edit sites — all handled in this change

| site | change |
| --- | --- |
| `search_internal_test.go:140` (presence) | `class="search-empty"` → `class="panel empty-state"` |
| `search_internal_test.go:161` (exact `class=… role="status"`) | → `class="panel empty-state" role="status"` |
| `search_internal_test.go:206` (absence) | → `class="panel empty-state"` |
| `messages_internal_test.go:228` (presence) | `class="message-empty"` → `class="panel empty-state"` |
| `messages_internal_test.go:384` (absence) | → `class="panel empty-state"` |
| `messages_filter_internal_test.go:165` (prose) | failure message now says "the empty-folder notice" |

Also co-edited: `search_internal_test.go:150` prose, `messages.go:282` doc
comment, and `mode_bar_css_test.go` (its premise — "the button hover paints a
fill" — no longer holds; it now asserts the hint declares no hover of its own and
that the label carries the ink step).

## Deviation from the ticket text (supervisor decision, recorded)

The ticket specified one grouped rule `button:hover, .btn-primary:hover,
.btn-secondary:hover { border-color: var(--accent) }`. `.btn-primary`'s rest edge
is *already* `var(--accent)` (`app.css:3196-3201`), so that grouped rule would have
made the app's most-used controls (Compose, Send, Activate) dead on hover. One
documented exception was added in the same property family:
`.btn-primary:hover { border-color: var(--border-control) }`. Token chosen by
role — `--border-control` is the documented control boundary and the one non-text
edge role in `contrastPairs` (3:1 on surface and bg). `--accent-contrast` was
refused as text-on-accent ink; `--border` was refused as decorative. Pinned by
`TestAppCSSHoverIsTwoIdioms`.

## Tests — red first, then green

New `internal/server/state_css_test.go` (reuses `servedStylesheet`/`cssRule`). All
five failed on the untouched tree, for the stated reason, before any CSS edit:

| test | red evidence |
| --- | --- |
| `TestAppCSSEmptyStateIsOneRule` | `app.css has no ".empty-state" rule` |
| `TestAppCSSDisabledControlsHaveOneIdiom` | `app.css has no "button:disabled,\ninput:disabled,…" rule` |
| `TestAppCSSHoverIsTwoIdioms` | `app.css has no "a:hover" rule` |
| `TestAppCSSIndicatorReservesItsLine` | `.htmx-indicator` was `display: none`; request state `display: block` |
| `TestAppCSSStylesAriaCurrentOnce` | `app.css has no a[aria-current="page"] rule` |

Then green. The empty-state test also asserts none of the five retired class
strings appears anywhere in the served sheet.

## Measurements (pixel, PIL)

Empty state, `search-1440x900-light.png`, text ink inset from the box edge:

| | left | top | bottom |
| --- | --- | --- | --- |
| before (`git archive 719c032`, `:8083`) | **10px** | 29px | 27px |
| after (this tree, `:8082`) | **22px** | 17px | 15px |

The 12px padding is now identical on all four sides; the residual 22/17/15 is
glyph side bearing plus line-height leading, and the rendered box arithmetic
confirms it — 48px tall = 2px borders + a 22.5px line box + 2×12px padding. The
dark capture (`search-1440x900-dark.png`) measures the same box
(borders x738/x1193, y94/y141). Before, the paragraph's 1em margins were the only
vertical inset, which is where the audit's 10px-vs-25px figure came from.

Disabled, `filters-1440x900-light.png` (left border at x259, mid-height):

| control | edge | ink |
| --- | --- | --- |
| Activate / Delete (disabled) | `#e0dcc7` `--border` | `#5f6e5f` `--text-muted` |
| Add rule (enabled) | `#7d8c7c` `--border-control` | `#5c6a72` `--text` |

Same by role in dark: `#475258`/`#9da9a0` versus `#859289`/`#d3c6aa`.

## Visible consequence, stated not hidden

`class="panel empty-state"` (what the ticket specifies) puts a panel inside a
container that already is one on the search page, the mail pane and the contacts
list — on `search-1440x900-light.png` there is a bordered box 13px inside the
results pane. It matches the pre-existing `.compose.panel` inside `.mail-pane`
idiom and it is what the ticket asks for, so it was not silently changed; it is
recorded here and in the ticket for the reviewer.

## NOT MEASURED

- **Every hover and focus state.** The capture harness moves no pointer and sends
  no key events, and `tools/browser-smoke` is off-limits, so defects 2, 3 and the
  hover half of 6 are verified **structurally only**. No hovered-row or
  hovered-anchor image exists; none was produced.
- **Idle vs loading, first row's y, difference 0px.** The request state cannot be
  forced, so the *pair* is NOT MEASURED. What is measured is the reserved slot
  (23px of flow on the idle page) — the mechanism the 0px delta rests on.
- `aria-current` stem weight/underline on the sidebar: structural only.
- Contacts, calendar and folder-pane empty states: their fixtures could not be
  produced legitimately here, so their rendering is NOT MEASURED; the search
  empty state is captured in both themes and both widths.
- `cursor: not-allowed` is not observable in a screenshot; it is asserted
  structurally.

## Gate (order as instructed — `go test ./...` expunges test1's INBOX)

| command | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no output) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (incl. `tests/integration`) | 0 |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` readonly on 993 → **MESSAGES 50**.

## Captures and artefacts

- After: `/tmp/shots-06/{search,filters,mail}-{1440x900,390x844,820x1180,3072x1728}-{light,dark}.png`
  (24 images, 0 failed, no horizontal overflow), taken against a build of this
  tree served on `:8082`.
- Before baseline: `/tmp/shots-06-before/{search,mail}-*.png`, from a
  `git archive 719c032` build served on `:8083`.
- No PNG added to the repo, nothing staged, no commit.

## Residual risks

1. The nested panel on the search page / mail pane / contacts list (above) — a
   visible cost of the ticket's `panel empty-state` markup that a reviewer may
   want resolved in the other direction (drop `panel` where the container already
   paints one).
2. `tools/browser-smoke/cmd/smoke/main.go:1170,1190` still reads
   `document.querySelector('.search-empty')`. That module is out of bounds for
   this ticket and is not wired into CI, so nothing fails — but the smoke probe's
   empty-search check will read an empty string until its selector moves to
   `.empty-state`.
3. `.folder-link.selected` remains a class the Go code emits and the render tests
   assert; it is now only a hook, not styling. Removing it is a wider change than
   this ticket.
