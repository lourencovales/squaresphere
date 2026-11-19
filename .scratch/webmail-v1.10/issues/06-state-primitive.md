# 06: State primitive

**Status:** resolved
**Type:** task
**Blocked by:** 01, 02

The sheet describes states but mostly does not style them. `.htmx-indicator` is
`display: none` and its request state is `display: block`, so the "Loading
messages…" line and compose's "Sending…" line each add a row's height when they
appear and take it away when they leave — feedback that moves the content it
reports on. Disabled controls are unstyled while filters renders three of them
(the `Activate` and `Delete` disabled branches and the unavailable editor).
Hover exists on exactly one idiom (`.folder-link:hover`), so anchors, boxed
controls and rows each behave differently or not at all. Empty states are four
selectors with no padding of their own: on `search-1440x900-light.png` the
message sits ~10px from the panel's left border against ~25px above and below
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md) item 6 as
refuted and corrected). None of this is in the phase-0 baseline — no hover,
focus, keyboard cursor, open menu, dialog, loading or empty-mailbox state was
captured ([`../../ui-audit/phase0-shots/MANIFEST.md`](../../ui-audit/phase0-shots/MANIFEST.md)
"No interaction states anywhere") — so this ticket is accepted on structural
assertions plus captures with the state forced, not by comparison.

## Design

- **One empty state.** `.empty-state` replaces the paint-and-padding gap around
  `.search-empty`, `.message-empty`, `.folder-empty` and `.contacts-empty`:
  `padding: var(--space-3); margin: 0; color: var(--text-muted)`, and the panel
  around it comes from 01's `.panel`. Templates carry both classes
  (`class="panel empty-state"`) so the 10px-vs-25px asymmetry cannot recur.
- **One disabled idiom.** A single rule over the four control selectors —
  `button:disabled, input:disabled, select:disabled, textarea:disabled` —
  declares `color: var(--text-muted)`, `border-color: var(--border)` and
  `cursor: not-allowed`, using existing tokens only. No new colour token: if one
  were introduced, `TestAppCSSTokenContrast`
  (`internal/server/assets_test.go:95`) measures a fixed role table with one
  documented exemption (`--border`), and a token absent from that table is
  unguarded.
- **Two hover idioms, not five.** Anchors get one rule
  (`a:hover { text-decoration-thickness: 2px }`, ink unchanged), boxed controls
  get one (`button:hover, .btn-primary:hover, .btn-secondary:hover
  { border-color: var(--accent) }`), and the list row joins the idiom the folder
  link already has (`.message-row:hover { background: var(--surface-muted) }`).
  The per-surface hover rules are deleted rather than re-tuned.
- **The indicator reserves its line instead of toggling layout.**
  `.htmx-indicator` becomes `visibility: hidden` with
  `min-height: var(--space-4)` and `margin: 0`, and the request state becomes
  `visibility: visible`; the box is present in both states, so the list and the
  compose actions do not move when a request starts. `aria-live`/`role="status"`
  on both nodes is untouched.
- **No layer, no new token.** Nothing here adds a `z-index`:
  `TestAppCSSDocumentsStackingOrder` (`internal/server/login_css_test.go:85`)
  asserts the sheet holds *exactly* four values, so a fifth needs that test and
  its documented stack updated in the same commit.

## Acceptance

- New `internal/server/state_css_test.go` (helpers `servedStylesheet`,
  `cssRule`, `phoneRule`): `TestAppCSSEmptyStateIsOneRule` asserts
  `cssRule(t, css, ".empty-state")` carries the three declarations and that the
  sheet no longer contains `.search-empty`, `.message-empty`, `.folder-empty` or
  `.contacts-empty` selectors.
- Same file: `TestAppCSSDisabledControlsHaveOneIdiom` asserts the exact grouped
  selector block declares the three declarations, and that no `opacity` appears
  in it (a token-free dim would bypass the contrast gate).
- Same file: `TestAppCSSHoverIsTwoIdioms` asserts `cssRule(t, css, "a:hover")`
  and `cssRule(t, css, ".message-row:hover")` exist with their single
  declaration each, and that no other `:hover` selector in a surface section
  duplicates them.
- Same file: `TestAppCSSIndicatorReservesItsLine` asserts
  `cssRule(t, css, ".htmx-indicator")` contains `visibility: hidden` and no
  `display: none`, and that the request-state rule sets `visibility: visible`.
- Render tests unchanged and green: `compose_internal_test.go:138` and
  `messages_internal_test.go:245` still find
  `class="compose-uploading htmx-indicator"` and
  `class="message-loading htmx-indicator"`.
- **The empty-state rename's co-edit list is six render assertions, not two:
  every occurrence of the class strings `search-empty`, `message-empty` and
  `folder-empty` in `*_internal_test.go` is co-edited in the same change.** The
  sites, verified on the current tree:
  `search_internal_test.go:140` (presence), `:161` (exact
  `class="search-empty" role="status"`), `:206` (absence);
  `messages_internal_test.go:228` (presence), `:384` (absence); and
  `messages_filter_internal_test.go:165`, which carries the old name as prose in
  a failure message ("the folder-empty notice") rather than as a class
  assertion — it does not fail the rename, but its wording is corrected so the
  test names the state it means. Each of the other five is a class-string
  assertion on the new `class="panel empty-state"` markup.
- Forced-state captures at 1440×900 and 390×844, both themes, recorded in
  `## Comments` with the file names: idle vs loading on the mail list with the
  first row's y measured in both — the difference must be 0px; one disabled
  filter control (`filters-1440x900-*-state.png`); one hovered row and one
  hovered anchor. No comparison image exists for any of these; that absence is
  stated, not papered over.
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/partials/message-list.html`,
`templates/partials/compose.html`, `templates/partials/folder-list.html`,
`templates/partials/search.html`, `templates/partials/contacts.html`,
`internal/server/state_css_test.go` (new).

## Comments

### Pass 1 — worker (tree `719c032` + uncommitted changes; `Status` left `open` for the reviewer)

**The seven defects, and where each landed**

1. **No `:disabled` rule.** New grouped rule `button:disabled, input:disabled,
   select:disabled, textarea:disabled` (`static/app.css`, in the control block):
   `color: var(--text-muted)`, `border-color: var(--border)`, `cursor:
   not-allowed`. Plus `.btn-primary:disabled, .btn-secondary:disabled,
   .btn-danger:disabled` with the fill restated (`--surface-muted`) because a
   class fill beats the element group. Not colour alone: the cursor refuses the
   click. No `opacity`, no new token. Measured on `filters-1440x900-light.png`:
   disabled Activate border `#e0dcc7` (`--border`) and ink `#5f6e5f`
   (`--text-muted`) against the enabled "Add rule" border `#7d8c7c`
   (`--border-control`) and ink `#5c6a72` (`--text`); dark palette identical by
   role (`#475258`/`#9da9a0` vs `#859289`/`#d3c6aa`).
2. **No `a:hover`.** One global rule next to `a { color: var(--accent) }`:
   `a:hover { text-decoration-thickness: 2px }` — the underline thickens and the
   ink stays the accent. Every plain link inherits it; no per-surface hover.
3. **Inconsistent row hover.** One rule now carries all four rows —
   `.folder-link:hover, .calendar-event:hover, .contact-row:hover,
   .message-row:hover { background: var(--surface-muted) }`. The two existing
   per-surface rules were deleted, not re-tuned, so the message and contact rows
   join the folder and calendar idiom instead of a fourth one appearing.
4. **`.htmx-indicator` toggled layout.** See "Indicator mechanism" below.
5. **Empty states.** One `.empty-state` primitive (`margin: 0`, `padding:
   var(--space-3)`, `color: var(--text-muted)`) in a new "shared: the empty
   state" section; `.search-empty`, `.message-empty`, `.folder-empty`,
   `.contacts-empty` and `.calendar-empty` are gone from the sheet, and every
   empty-state paragraph now renders `class="panel empty-state"` (search ×2,
   message-list ×2, folder-list, realtime OOB, contacts, calendar ×2).
   **Padding, measured** (`search-1440x900-light.png`, text ink from the box
   edge): before — left **10px**, top **29px**, bottom **27px** (the paragraph's
   1em margins against an 8px pane padding); after — left **22px**, top **17px**,
   bottom **15px** with 12px declared padding on all four sides. The 22/17/15 ink
   figure is the 12px inset plus glyph side bearing and line-height leading, not
   a second inset: the rendered box is 48px tall = 2px borders + 22.5px line box
   + 2×12px padding. `search-1440x900-dark.png` measures the same box
   (borders at x738/x1193, y94/y141).
   **Consequence, stated not hidden:** the empty state now paints a panel inside
   the container that already is one (`{{template "mail-pane"}}`, `.folder-pane`,
   `.contacts-list.panel`), so on the search page there is a box 13px inside the
   results pane. That is what the ticket's `class="panel empty-state"` asks for,
   and it matches the pre-existing idiom of `.compose.panel` inside `.mail-pane`.
   Visible in `search-1440x900-light.png`; not a defect to fix quietly, so it is
   recorded for the reviewer.
6. **Three button hover idioms.** One idiom for boxed controls:
   `button:hover, .btn-secondary:hover, .btn-danger:hover { border-color:
   var(--accent) }`. `button:hover { background: var(--border) }`,
   `.btn-danger:hover { background: var(--surface-muted) }` and
   `.btn-primary:hover { filter: brightness(0.92) }` are deleted (the sheet now
   contains no `filter:` declaration at all). `.mode-hint:hover { background:
   none }` went with the fill it existed to cancel; its label-ink step stays,
   since a keycap-less pair has no edge for the boxed idiom to paint.
   **Deviation from the ticket text, by supervisor decision:** one grouped rule
   would have made the primary a no-op — `.btn-primary` is `1px solid
   var(--accent)` at rest (app.css:3196-3201), the same edge the group paints —
   so one documented exception was added, `.btn-primary:hover { border-color:
   var(--border-control) }`: the same property family, the token whose documented
   role is a control's edge and the one non-text edge role the contrast table
   measures. `--accent-contrast` was explicitly refused (it is text-on-accent
   ink, not an edge step) and `--border` too (documented decorative).
   `TestAppCSSHoverIsTwoIdioms` pins the exception so the primary's hover cannot
   silently die again.
7. **`aria-current` styled only inside `.calendar-views`.** One global rule
   next to the anchor base: `a[aria-current="page"] { font-weight: 600;
   text-decoration: underline }` (two non-colour signals). The calendar's scoped
   rule and `.folder-link.selected` are deleted; the sidebar's current folder
   keeps only its surface fill, now `.folder-link[aria-current="page"]`, with the
   phone chip's accent border moved to the same attribute selector. The
   `.selected` class the Go code still emits is now only a hook (and still what
   `static/nav.js` and the render tests read), no longer the styling.

**Indicator mechanism (defect 4).** The slot is reserved with *visibility*, not
layout: `.htmx-indicator { visibility: hidden; min-height: var(--space-4);
  margin: 0 }` and `.htmx-request .htmx-indicator, .htmx-request.htmx-indicator {
  visibility: visible }`. The element and its text stay in the box model in both
states, so only paint changes; `margin: 0` keeps the slot to the line itself and
`min-height` holds it even for a text-less render. (htmx 4's own injected
indicator CSS already uses `visibility`, and adopted style sheets lose to this
one, so the app rule is what governs.) Measured on `mail-1440x900-light.png` at
1440: the reserved slot is **23px** of flow — the "50 messages" count row sits at
y **194px** before and y **217px** after (+23px), i.e. the line is now always
present instead of arriving with the text.

**Empty-state co-edit sites — all six handled in this change**

| site | change |
| --- | --- |
| `search_internal_test.go:140` (presence) | `class="search-empty"` → `class="panel empty-state"` |
| `search_internal_test.go:161` (exact match) | `class="search-empty" role="status"` → `class="panel empty-state" role="status"` |
| `search_internal_test.go:206` (absence) | `class="search-empty"` → `class="panel empty-state"` |
| `messages_internal_test.go:228` (presence) | `class="message-empty"` → `class="panel empty-state"` |
| `messages_internal_test.go:384` (absence) | `class="message-empty"` → `class="panel empty-state"` |
| `messages_filter_internal_test.go:165` (prose) | failure message now names "the empty-folder notice" |

Also co-edited: `search_internal_test.go:150` prose (`search-empty` → "empty-state
status line") and `internal/server/messages.go:282` (`folder-empty state` →
"empty-state notice"). `internal/server/mode_bar_css_test.go` was co-edited
because its premise ("the sheet's button hover paints a fill") no longer holds: it
now asserts the hint declares no hover of its own and that the label carries the
ink step. `TestAppCSSEmptyStateIsOneRule` asserts the four … five retired class
strings appear nowhere in the sheet, so the rename cannot half-land.

**Tests (red first, then green)** — new `internal/server/state_css_test.go` uses
the existing `servedStylesheet`/`cssRule` helpers. All five were probed RED on
this tree before any CSS edit and failed for the stated reason:
`TestAppCSSEmptyStateIsOneRule` ("app.css has no `.empty-state` rule"),
`TestAppCSSDisabledControlsHaveOneIdiom` (no such grouped rule),
`TestAppCSSHoverIsTwoIdioms` ("app.css has no `a:hover` rule"),
`TestAppCSSIndicatorReservesItsLine` (`display: none`, no `visibility: hidden`,
request state `display: block`), `TestAppCSSStylesAriaCurrentOnce` (no
`a[aria-current="page"]` rule).

**NOT MEASURED**

- Hover and focus: the capture harness neither moves a pointer nor sends key
  events and is off-limits, so every hover rule above is verified structurally
  only. No hovered-row or hovered-anchor screenshot exists; none was produced.
  For the same reason the ticket's "idle vs loading, first row's y, difference
  0px" capture is **NOT MEASURED as an idle/loading pair** — the request state
  cannot be forced. What is measured is the reserved slot itself (23px of flow on
  the idle page, above), which is the mechanism the 0px delta depends on.
- `aria-current` weight/underline on the sidebar: structural only (no pointer,
  and the captured folder is the current one but I did not measure its stem
  weight against a sibling in pixels).
- The pager/Cancel/attachment anchor hover: structural only.
- The message-row and contact-row hover: structural only (no pointer events).
- Empty state in a folder pane, contacts list and calendar: I captured the
  search empty state (the one the audit measured) at both themes and both
  widths; the contacts/calendar empty states need fixtures I could not produce
  legitimately in this environment, so they are NOT MEASURED.

**Gate** (order as instructed; `go test ./...` expunges test1's INBOX)

| command | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no files) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (incl. `tests/integration`) | 0 |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` (readonly, port 993) → **MESSAGES 50**.

**Captures** (build of this tree on `:8082`, `/tmp/shots-bin`):
`/tmp/shots-06/{search,filters,mail}-{1440x900,390x844}-{light,dark}.png`, plus the
same three pages at 3072 and 820; before-baseline captures of `search` and `mail`
from a `git archive 719c032` build on `:8083` are in `/tmp/shots-06-before/`. No
PNG was added to the repo.

### Pass 2 — worker (fix-up of the two reviews; `Status` left `open` for the reviewer)

Both reviewers failed the same check: `a:hover { text-decoration-thickness: 2px }`
is a no-op on every anchor that sets `text-decoration: none`, so four selector
families (five template instances) answered nothing to the pointer — the defect
class that forced the primary-button exception. Fixed at both ends, pinned, and
the primary's hover token re-measured.

**Finding 1 (P1, Angle A #1 / Angle B #1) — boxed reader actions.** Reply all and
Forward wear the shared box (`app.css`, `.message-reply, .message-reply-all, …`,
`border: 1px solid var(--border-control)`, `text-decoration: none`) but carry no
`btn-` class, so no hover matched them. They now join the boxed group itself
(`button:hover, .btn-secondary:hover, .btn-danger:hover, .message-reply-all:hover,
.message-forward:hover { border-color: var(--accent) }`) rather than getting a rule
of their own: same declaration, one idiom, and the rest edge is `--border-control`
so the accent edge is a real step.
**Finding 2 (P2, Angle A #1 / Angle B #2) — calendar anchors.** `.calendar-cell
.cell-date`, `.hourgrid-day .cell-date` (the per-day "+" create link) and
`.grid-event .title` (the event-edit link) each now take the calendar's own idiom:
`outline: 2px solid var(--accent); outline-offset: -2px` — one declaration on the
three selectors, one property family, no `filter`, no `box-shadow`, no
`transition`, no new token. **Chosen step: an outline.** Ink was refused because
`.grid-event .title` is `color: inherit` (already `--text`), so the step would be a
no-op there, and `--accent` → `--text` measures only 1.12:1 light / 1.29:1 dark;
a border was refused because it would enter the box model of cells and of the
absolutely positioned hour-grid link. The ring is inset (`-2px`) for two reasons:
it matches `.calendar-cell.today` exactly, and an outset ring would be clipped by
`.grid-event`'s `overflow: hidden`. The step is the ring's *presence*, not a
colour, so it does not rest on hue.

**Finding 3 (P2, Angle B #3) — the primary's hover step, re-measured.** Candidates
from the existing palette, each against `.btn-primary`'s `--accent` fill:

| token | light value on `#1177a6` | light ratio | dark value on `#7fbbb3` | dark ratio |
| --- | --- | --- | --- | --- |
| `--border-control` (was) | `#7d8c7c` | 1.40:1 | `#859289` | 1.49:1 |
| `--text` | `#5c6a72` | 1.12:1 | `#d3c6aa` | 1.29:1 |
| `--bg` (now) | `#f4f0d9` | **4.35:1** | `#232a2e` | **6.70:1** |
| `--border` (refused: documented decorative) | `#e0dcc7` | 3.62:1 | `#475258` | 3.69:1 |
| `--surface` (refused: the panel the control sits on) | `#fdf6e3` | 4.62:1 | `#2d353b` | 5.74:1 |

`--bg` reaches ≥3:1 against the accent fill in both palettes, so it is used:
`.btn-primary:hover { border-color: var(--bg) }`. No new token was invented.
`--text` is *fainter* than what it replaces (1.12 / 1.29), so "large step" ruled it
out despite being the most edge-like role. The limitation, stated rather than
hidden: `--bg` against the surface the control sits on is 1.06:1 light / 1.17:1
dark, so the rim reads against the **fill** (a pale ring on the accent block), not
against the container; the control's boundary against the container is still
carried by the accent fill itself (4.62:1 light, 5.74:1 dark). The hover no longer
depends on hue discrimination — it is a luminance step of 4.35:1 / 6.70:1 — so the
colour-blind failure Angle B raised is closed, not recorded as accepted.
`--accent-contrast` was refused again: same hexes as `--surface`, and it is
text-on-accent ink, not an edge step.

**Backlog, not fixed (Angle B #4):** `.grid-event` — the `div` with
`tabindex="0"` and `cursor: grab` — still has no hover rule while its list sibling
`.calendar-event` does (the shared row group names `.calendar-event`). Pre-existing
and untouched by this diff; carry it into a future ticket (calendar interaction
states) rather than widening this one.

**Red probes (all three pinned in `internal/server/state_css_test.go`).** The two
test changes were written first and run on the unmodified sheet, where both failed
for the stated reason: `TestAppCSSHoverIsTwoIdioms` — `app.css has no
"button:hover,\n.btn-secondary:hover,\n.btn-danger:hover,\n.message-reply-all:hover,\n.message-forward:hover"
rule`; `TestAppCSSHoverReachesTheUnderlineLessAnchors` — `app.css has no
".calendar-cell .cell-date:hover,\n.hourgrid-day .cell-date:hover,\n.grid-event
.title:hover" rule`. Then, after the sheet was green, each pin was re-probed by
reverting only its own change: (1) dropping the two reader actions from the group
→ the group lookup fails; (2) deleting the calendar hover rule → its lookup fails;
(3) putting `.btn-primary:hover` back to `--border-control` → "the primary's hover
is a no-op against its own accent edge". Each revert was restored and the tests
are green again. `TestAppCSSHoverReachesTheUnderlineLessAnchors` also asserts the
three rest rules still declare `text-decoration: none`, so it cannot go stale in
the other direction.

**Co-edit list and retired class strings — still clean.** The five class-string
assertions still name `class="panel empty-state"` (`search_internal_test.go` ×3,
`messages_internal_test.go` ×2) and the sixth site is the prose one
(`messages_filter_internal_test.go:165`, "the empty-folder notice"). Eight
templates render `class="panel empty-state"`. A grep over `static/app.css`,
`templates/` and `internal/server/` finds the retired names
(`search-empty`/`message-empty`/`folder-empty`/`contacts-empty`/`calendar-empty`)
in exactly one place: the deliberate absence list in
`state_css_test.go:30`. No rule, template or render assertion still refers to them.

**NOT MEASURED — hover is structural only.** The capture harness sends no pointer
events (and is off-limits), so none of the rules above was seen painted: not the
Reply all / Forward edge step, not the calendar ring, not the primary's `--bg` rim.
Every hover claim here is a rule-presence assertion plus a computed contrast ratio,
which is what the gate can prove; no hovered-state screenshot exists and none was
produced.

**Gate** (order as instructed; `go test ./...` expunges test1's INBOX)

| command | exit |
| --- | --- |
| `go test -count=1 ./internal/server/` | 0 |
| `gofmt -l .` | 0 (no files listed) |
| `CGO_ENABLED=0 go build ./...` | 0 |
| `go vet ./...` | 0 |
| `go test -count=1 ./...` (incl. `tests/integration`) | 0 — 30 packages ok, 0 FAIL |

Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture messages";
IMAP `SELECT INBOX` (readonly, implicit TLS 993) → **MESSAGES 50**.

### Pass 3 — close-out (2026-11-19)

Status set to **resolved** after the review chain closed. No code, test, template,
styles, docs, script or other issue was touched in this pass; this section is the
record. Checkpoint commit: `v1.10: state primitive (ticket 06)`.

**Artifacts and verdicts.**

1. `.scratch/ui-audit/review-ticket-06-templates.md` — Angle A (templates, tests,
   accessibility): **CHANGES REQUESTED**, 1 P1 + 2 P2 (7 of 8 checks PASS). The P1
   was four anchor instances left with no hover by the new `a:hover` idiom.
2. `.scratch/ui-audit/review-ticket-06-css.md` — Angle B (`static/app.css` only):
   **CHANGES REQUESTED**, the same P1 + 3 P2 (8 of 9 checks PASS). The P1 was the
   two boxed reader actions; the P2s were the calendar `cell-date` anchors, the
   primary's hover token (`--border-control` at ≈1.40:1 light / 1.49:1 dark), and
   the `.grid-event` no-hover backlog line.
3. `.scratch/ui-audit/ticket-06-followup.md` — the fix pass: the two hover gaps
   closed at the sheet's root (group membership, not per-surface rules), the
   primary's hover token re-measured and replaced, three red-probe pins added.
4. `.scratch/ui-audit/review-ticket-06-followup.md` — closure review: **APPROVE**,
   all six closure items **CLOSED**, no regressions; its three "new concerns"
   analyses (focus/hover collision, inset-outline clipping, structural-only hover)
   resolved to distinct / no-problem / later-confirmation.

**The seven defects, and where each landed.**

1. **No `:disabled` rule.** One grouped rule over the four control selectors —
   `button:disabled, input:disabled, select:disabled, textarea:disabled` — with
   `color: var(--text-muted)`, `border-color: var(--border)`,
   `cursor: not-allowed`; plus the class restatement
   `.btn-primary:disabled, .btn-secondary:disabled, .btn-danger:disabled`
   (`background: var(--surface-muted)`) because a class fill beats the element
   group. No `opacity`, no new token.
2. **No `a:hover`.** One global anchor hover beside the anchor base —
   `a:hover { text-decoration-thickness: 2px }`, ink unchanged.
3. **Inconsistent row hover.** One rule for all four row types —
   `.folder-link:hover, .calendar-event:hover, .contact-row:hover,
   .message-row:hover { background: var(--surface-muted) }`; the two pre-existing
   per-surface rules were deleted, not re-tuned.
4. **`.htmx-indicator` toggled layout.** The slot is reserved with `visibility:
   hidden` + `min-height: var(--space-4)` + `margin: 0` (request state
   `visibility: visible`) instead of `display: none` → `display: block`, so only
   paint changes and the list/compose actions do not move. Measured: **23px** of
   flow on the idle mail page.
5. **Empty states.** One `.empty-state` primitive (`padding: var(--space-3)`,
   `margin: 0`, `color: var(--text-muted)`) across **nine template sites** in six
   partials — `search.html` ×2, `message-list.html` ×2, `folder-list.html`,
   `realtime.html` (the OOB folder-list swap), `contacts.html`, `calendar.html` ×2
   — all six co-edit sites handled (`search_internal_test.go` ×3,
   `messages_internal_test.go` ×2, and the prose site
   `messages_filter_internal_test.go:165`); the five retired paragraph classes are
   gone from the sheet and pinned absent. (Count re-verified on this tree with
   `grep -ro 'panel empty-state' templates/ | wc -l` → 9; the close-out brief said
   ten, the tree renders nine.)
6. **Three button hover idioms.** One boxed-button hover idiom —
   `border-color: var(--accent)` — and `filter: brightness(0.92)` is gone from the
   sheet entirely (the sheet contains no `filter:` declaration).
7. **`aria-current` styled only in `.calendar-views`.** One global
   `a[aria-current="page"] { font-weight: 600; text-decoration: underline }`
   replacing `.folder-link.selected` and the calendar-scoped rule; two
   non-colour signals.

**The two P1-class hover gaps the reviews caught, and how they closed.**

- **Boxed reader actions** (`a.message-reply-all`, `a.message-forward`) joined the
  **boxed hover group itself** —
  `button:hover, .btn-secondary:hover, .btn-danger:hover, .message-reply-all:hover,
  .message-forward:hover { border-color: var(--accent) }` — not a per-surface
  rule: same declaration, one idiom, and their rest edge is `--border-control`, so
  the accent edge is a real step.
- **Three calendar anchors** (`.calendar-cell .cell-date`, `.hourgrid-day
  .cell-date`, `.grid-event .title`) got
  `outline: 2px solid var(--accent); outline-offset: -2px` — inset to match
  `.calendar-cell.today` and to escape `.grid-event`'s `overflow: hidden`. The
  step is the ring's presence, so it does not rest on hue; an ink step was refused
  as a no-op on the `color: inherit` title link.

**Measured contrast work (the primary's hover).** `--border-control` against the
accent fill was **≈1.40:1 light / 1.49:1 dark** — a hue-only step, not colour-blind
safe — and is replaced by `.btn-primary:hover { border-color: var(--bg) }` at
**4.35:1 light / 6.70:1 dark**. Reviewer's design verdict: it reads as an **inset
ring** on the fill rather than a darkening, which is this sheet's established
state idiom (`.calendar-cell.today`, `.grid-event:focus-visible`), and the button's
outer boundary is still carried by the accent fill itself (**4.62:1 / 5.74:1**),
so it does not read as a lost edge. No new token.

**Outline-vs-focus check.** Hover and keyboard focus are distinguishable by
**both** colour (light `--focus #c07800` vs `--accent #1177a6`; dark `#dbbc7f` vs
`#7fbbb3`) and geometry (focus `outline-offset: 2px` outset, hover `-2px` inset).

**Honesty item — hover and focus are NOT MEASURED visually.** The capture harness
sends no pointer and no key events, so every hover claim in this ticket is
rule-presence plus a computed contrast ratio; no hovered-state screenshot exists
and none was produced. A pointer-capable browser-smoke pass is a later
confirmation, **not a merge blocker**.

**Backlog line for a future ticket (not this one):**
> `.grid-event` — the `div` with `tabindex="0"` and `cursor: grab` — has no hover
> rule while its list sibling `.calendar-event` does (the shared row group names
> `.calendar-event`). Pre-existing and untouched by this diff; carry it into a
> calendar-interaction-states ticket rather than widening this one.

**Gate** (final, in order; `go test ./...` expunges test1's INBOX):
`go test -count=1 ./internal/server/` exit **0**; `gofmt -l .` exit **0** (no
files); `CGO_ENABLED=0 go build ./...` exit **0**; `go vet ./...` exit **0**;
`go test -count=1 ./...` exit **0** (incl. `tests/integration`, 30 packages ok,
0 FAIL). Immediately after: `scripts/seed-mail.sh test1` → "appended 50 fixture
messages"; IMAP `SELECT INBOX` (readonly, implicit TLS 993) → **MESSAGES 50**.
