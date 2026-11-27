# 13: Workspace measures on large displays

**Status:** resolved
**Type:** task
**Blocked by:** (none)

The shell's page cap (`--shell-measure: 84rem` on `#main`) is applied to the two *workspace*
surfaces as well as to the account pages, and the standalone calendar stacks a second,
narrower page cap on top of it. At 2560×1440 that leaves the mail list, and especially the
calendar, reading as gutters with content in the middle, and the composer as a strip.

Evidence: [`../large-display-diagnosis.md`](../large-display-diagnosis.md) — measured in real
Chrome (Chrome for Testing 155.0.8059.39, `chrome-headless-shell`), 2560×1440, light theme,
`test1`, 50-message INBOX. The numbers this ticket closes:

| page | element | width at 2560 | share | empty |
| --- | --- | --- | --- | --- |
| `/mail` | `#main` / `section.mail` | 1344 (x 608) | 52.5% | 608px gutter each side |
| `/calendar` | `#main` | 1344 | 52.5% | — |
| `/calendar` | `#main > section.calendar` | **972** (x 794) | **38.0%** | 794px each side = 62% |
| `/compose` | `section.compose` | **480** (x 1040) | **18.75%** | 454px fields |
| `/mail` → Compose | `section.compose` in `#mail-pane` | 480 in a 1052px pane | 18.75% | — |

`document.scrollWidth == innerWidth` on all three pages: the waste is gutters, not overflow.

## The fix (approved, with two amendments recorded under Comments)

(a) **`#main` releases its page cap for a workspace.** The cap is a *page* measure applied to
a *workspace*: 1344px is reasonable at 1440 (48px gutters) and two-thirds margin at 2560–3840.
`#main` keeps `max-width: var(--shell-measure)` for pages and releases it when it holds a
workspace:

```css
#main:has(> .mail),
#main:has(> .calendar:not(.confirm-delete)) {
  max-width: none;
}
```

The calendar page is included in the exception, not just the mailbox: see the first Comment.
Declared directly after the `#main` rule it excepts. `:has()` is already used by this sheet
(`static/app.css:2311`, `:2317`, both test-guarded), so the served context supports it.

(b) **The calendar's second cap is deleted.** `#main > .calendar:not(.confirm-delete)` drops
`max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` and keeps `margin-inline: auto`
and its `padding: var(--space-3)`. With (a) the month grid's seven columns then take the
window instead of 38% of it.

(c) **The opened message's prose column centres.** Un-capping the pane would otherwise move
the whitespace *inside* the pane: `.message-view` deliberately has no `max-width`
(`mail_layout_css_test.go:248` asserts it, and keeps asserting it), while the prose-capped
children — `.message-body`, `.message-notice`, `.message-invite`, `.message-attachments`,
`.message-nav` — hold `--measure-prose`. They gain `margin-inline: auto` so the reading column
sits in the middle of the pane instead of hugging its left edge.

(d) **Compose fills the work area, on two measures.** `.compose`'s cap is a *field* measure
(`--measure-form`) doing a *surface's* job; the same file already releases that measure for the
rows that are the content (`.field--wide { max-width: none }`), so the two rules cancelled out
and no control on the surface was wider than 480px. Now:

- the whole-page `/compose` route takes the page column,
  `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` (972px), still centred by the
  existing `#main > .compose { margin: var(--space-4) auto }`;
- the in-pane compose (Compose button, reply, forward → `#mail-pane`) takes the pane:
  `.mail-pane > .compose { max-width: none }`;
- the address rows keep `--measure-form` (the `.field` primitive, unchanged) and the editor
  rows (`.field--wide`: subject, message, attachments) take the surface's column, so
  `.field--wide` finally means what it says.

(e) **`DESIGN.md` records the corrected rules.** The shell paragraph's "A 1440- or
3072-pixel-wide window therefore shows a balanced page with even gutters instead of a
workspace pinned to its left edge" sentence (`DESIGN.md:200-206`) is retired to the account
pages, and the Measures sentence "Compose has no label column: its column is `--measure-form`"
(`DESIGN.md:216-224`) is amended to the two-measure truth.

No new token, no new breakpoint (`DESIGN.md:264-266` — the one width query stays
`max-width: 48rem`), no literal length (`TestAppCSSRawLengthsAreAllowlisted`), one stylesheet,
no palette or motion change.

## Acceptance

- CSS tests updated: `TestAppCSSShellIsCappedAndCentred` (`layout_grammar_css_test.go:51`)
  gains the workspace exception and proves the account pages still get the capped shell;
  `calendar_grammar_css_test.go`'s page-column assertion (`:182-192`, with its retired
  rationale comment) is rewritten to assert the calendar is *not* capped and still centres;
  `TestAppCSSComposeTakesTheSurfaceColumn` (`compose_login_grammar_css_test.go:17`, renamed
  from `TestAppCSSComposeSitsOnTheFormMeasure`: its premise was the 480px strip) asserts the
  page column for the whole-page route, the pane for the in-pane one, and keeps its measure
  count honest; `TestAppCSSMessageContentHoldsTheProseMeasure`
  (`mail_layout_css_test.go:238`) keeps `.message-view` uncapped and adds the centring.
- `go build ./... && go vet ./... && go test ./...` pass.
- Geometry: `tools/browser-smoke/cmd/geometry` gains a 2560×1440 viewport and content-fill
  proportion metrics (`mail.content-fill`, `calendar.content-fill`, `compose.content-fill`),
  captured into the committed `geometry-baseline.json`; the 1440 numbers that move are
  reviewed in the diff. The account pages' `page.content-left` is unchanged at every viewport.
- Rendered check at 2560×1440: mail list fills the window, calendar fills it, the message
  prose column is centred in the pane, an in-pane compose fills the pane, and
  `/settings`/`/contacts` are unchanged (still the centred 60.75rem column).

## Files likely touched

`static/app.css`, `DESIGN.md`, `internal/server/layout_grammar_css_test.go`,
`internal/server/calendar_grammar_css_test.go`,
`internal/server/compose_login_grammar_css_test.go`,
`internal/server/mail_layout_css_test.go`, `tools/browser-smoke/cmd/geometry/main.go`,
`tools/browser-smoke/geometry-baseline.json`, `tools/browser-smoke/README.md`.

## Comments

- **Two deviations from the approved fixed list, both approved before coding.** (1) The
  shell exception covers **both** workspace surfaces, not the mailbox alone. Approved (a) said
  `#main` releases its cap "only when it holds the mail surface", which would have left the
  calendar at 1344 of 2560 — 52.5%, still half the window — while this ticket's own acceptance
  asks that the calendar fill. The parent chose the wider reading: "the maintainer's original
  complaint named the calendar as the worst surface — a 52.5% calendar would still be a failure
  of the whole point of this ticket", so the exception is
  `#main:has(> .mail), #main:has(> .calendar:not(.confirm-delete))` and `DESIGN.md`'s retirement
  says *workspace surfaces* rather than *mail*.
- **The shared-ink-edges rule could not survive verbatim, and that was the second approved
  deviation.** `DESIGN.md:220-224` said "the field rows and the message box share both ink
  edges", which was literally true only because the surface's cap *was* the field measure:
  every row measured 480px. Widening the surface while the address rows keep `--measure-form`
  (as (d) requires) leaves the address rows at 480 and the editor rows at 972 (or the pane), so
  the left ink edges coincide and the right ones cannot. Approved resolution: keep (d) exactly,
  and amend the sentence to `TestAppCSSComposeHasNoLabelColumn`'s real content — the address
  rows keep the form measure *because an address is a short token input*, and the editor rows
  whose control is the form's own content (subject, message, attachments) take the surface's
  column, so **the subject and the message box** share both ink edges. Measured: `#compose-to`
  480px at x=302 and `#compose-body` 2224px at x=302 in the 2250px in-pane compose — shared
  left edge, documented split on the right.
- **`:has()` is not a risk here.** The sheet has shipped `:has()` since the bulk-action clearance
  (`static/app.css:2311`, `:2317`, guarded by `bulk_css_test.go`), and Chrome for Testing
  155.0.8059.39 — the engine the harness pins — supports it. The new rule also outranks the cap
  on specificity (`#main` plus a `:has()` argument beats the bare id), which is the opposite of
  the diagnosis's "equal specificity" note; the comment in `app.css` and the test record the
  honest reason and still pin the declaration order.
- **Observation for the maintainer, not a change made here:** at 2560 the calendar's cells are
  362×80 (from 135×80). At 3072–3840 they reach ~440–540px wide against the same 5rem cell
  height, and a *month grid* cell that wide starts reading as a mostly-empty tile — the
  proportion is right for a workspace but the cell's aspect ratio is now the thing that might
  want a number. No cap was added back; per the approval this is recorded, not fixed.

## Implementation

Measured with a throwaway probe (`cmd/measure` in a `/tmp` copy of the nested
`tools/browser-smoke` module, as the diagnosis did — no committed tool opens a message) at
**2560×1440**, light theme, `test1`, 50-message INBOX, Chrome for Testing 155.0.8059.39, against
an app built from this tree and served on `:8081`.

| surface | before | after |
| --- | --- | --- |
| `/mail` `#main` / `.mail-body` | 1344 @ x=608 / 1320 | **2560 @ x=0 / 2536 @ x=12** (fill 99.1%) |
| `/mail` `.mail-pane` / `.message-list` | 1052 / 1030 | **2268 / 2250** |
| `/mail` `mail.subject-lane` | 590 (at 1440) | **1806** |
| `/calendar` `section.calendar` / `.calendar-grid` | 972 @ x=794 (fill 38%) | **2560 @ x=0 / 2536 @ x=12** (fill 100%) |
| `/calendar` `.calendar-cell` | 135×80 | **362.1×80** |
| reader in the pane: `.message-view` / `.message-body` / `.message-nav` | 1052 / 620 @ x=620 / 620 @ x=620 | **2250 @ x=289** (the pane, chrome spans it) / **648 @ x=1090** / **681.3 @ x=1073.3** — both prose boxes centred on x=1414, the pane's centre |
| in-pane compose: `#mail-pane .compose` / textarea / `#compose-to` | 480 in a 1052 pane | **2250 @ x=289 / 2224 / 480** (address row keeps `--measure-form`) |
| `/compose` whole page | 480 @ x=1040 (fill 18.75%) | **972 @ x=794** (page column; fill 38% at 2560, 67.5% at 1440) |
| `/settings`, `/contacts` `.page` inside `#main` | 972 @ x=794 inside 1344 @ x=608 | **unchanged** — 972 @ x=794 inside 1344 @ x=608 |

`scrollWidth − innerWidth == 0` on every route at every viewport, including 2560.

- `static/app.css`: the workspace exception after the `#main` cap; the calendar page's second
  cap deleted (placement kept); `.message-body` and the reader's prose column
  (`width: 100%`, `margin-inline: auto`) centred in the pane — `width: 100%` is load-bearing,
  because an auto inline margin on a flex item makes it shrink-wrap, which measured as a 288px
  body and a shrink-wrapped pager on the first attempt; `.compose` on the page column and
  `.mail-pane > .compose` on the pane.
- `DESIGN.md`: the shell paragraph now distinguishes page from workspace (and states the
  exception); the Measures paragraph carries the compose surface/row split, the centred reading
  column and the calendar's uncapped placement; the Do's and Don'ts line says a *page column or
  a line of prose* does not run the full width of a wide viewport, while a workspace takes it.
- Tests: `TestAppCSSShellIsCappedAndCentred` (workspace exception + declaration order),
  `TestAppCSSCalendarIsInsetWithoutDoublePadding` (no second cap, still centred),
  `TestAppCSSComposeTakesTheSurfaceColumn` (renamed from `…SitsOnTheFormMeasure`, whose premise
  was the 480px strip: page column, pane, two measure declarations and no row width),
  `TestAppCSSMessageContentHoldsTheProseMeasure` (`.message-view` still uncapped; the prose
  column and the body centred with `width: 100%`).
- `tools/browser-smoke/cmd/geometry`: a fourth viewport, 2560×1440, and three content-fill
  proportions (unit `%`, tolerance 2 percentage points) measured above the 48rem query;
  `sample.unit` is now printed by the guard instead of a hardcoded `px`.
- `tools/browser-smoke/geometry-baseline.json`: 160 entries (was 110). Five existing numbers
  moved, all on this ticket's surfaces, reviewed per pair: `mail.content-left` 60→12 and
  `mail.subject-lane` 590→686 at 1440, `calendar.content-left` 246→12 at 1440,
  `compose.content-left` 493→247 at 1440 and 153→9 at 768. Every `page.content-left`
  (contacts, settings) is unchanged at every viewport, which is the account-pages-untouched
  check. The baseline's provenance names `30b19ee` because static/ is `go:embed`ed and the
  capture ran on that commit's binary plus this working tree; `-check` reproduces at this commit.
- Proven the guard still fails: with the exception temporarily mutated to
  `max-width: 60rem`, `-check` exited 1 with 28 failures — `calendar.content-fill` 37.5% vs
  100%, `calendar.content-left` 812 vs 12, `mail.chrome-above` 245 vs 201, both themes — then
  reverted and re-ran to `160 pass, 0 fail`.
- Scoped gate: `go build ./... && go vet ./... && go test ./internal/server/ -count=1` passed;
  `cd tools/browser-smoke && go build ./... && go vet ./... && go test ./...` passed;
  `/tmp/geometry -base http://127.0.0.1:8081 -check` → `160 pass, 0 fail`.
