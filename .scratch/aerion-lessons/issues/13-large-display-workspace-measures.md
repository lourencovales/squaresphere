# 13: Workspace measures on large displays

**Status:** open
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
  `TestAppCSSComposeSitsOnTheFormMeasure` (`compose_login_grammar_css_test.go:17`) asserts the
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
