# 12: A return affordance at the top of a message on a narrow viewport

**Status:** resolved
**Type:** task
**Blocked by:** 07 (finding: `07-responsive-pane-degradation.md`)

Below `48rem` the message view's only way back is the last row of the page. `.message-back`
is the final child of `.message-nav` (`templates/partials/message.html:78-81`,
`static/app.css:1362-1379`), and an HTML body renders in an auto-height `<iframe>`
(`templates/partials/message-body.html`), so the link sits at the end of however long the message is.
07 established that the layout is right — list and message are one pane's two states, so no
overlay or scrim is warranted — and that browser Back works. What is missing is a return the
reader can see without scrolling; on a phone that is a real cost, and it is the one piece of
aerion's "back affordance" that does transfer.

**Measure before building.** Run the browser-smoke harness against a seeded `test1`
(`docs/dev-environment.md` "Run") and record, at 390×844, 768×900, 820 and 1024: the document
offset of `.message-back` for a long fixture message, whether `Add to contacts`/the action row
is reachable without scrolling, and where the viewport sits after the Back swap (the swap states
no `show:` while the row link states `show:top`, and `static/ui.js`'s `focusMarked` calls
`focus()` with no `preventScroll`, so the returned list may land the reader at its foot). If the
offsets show the link is already within one thumb-reach, close this ticket as not worth the
markup.

## Acceptance

- A second return affordance renders as the first control of the message view, before the
  headers, on the same `BackURL`/`BackGetURL` pair and the same label as the existing link — no
  new URL, no new handler, no new field on `MessageView`.
- It is visible only below `48rem`: above the breakpoint it is `display: none`, so only the foot
  link is painted there; below the breakpoint both the leading and the foot link are exposed, by
  design. The desktop DOM keeps its current order. CSS only — no new breakpoint, no token, no `z-index`, no `position: fixed`, no
  `transition`/`@keyframes` (`DESIGN.md:266-271`, `:278-283`, `:315-321`).
- Above `48rem` nothing changes: `TestAppCSSMessageContentHoldsTheProseMeasure` still passes and
  the message view's action row is byte-identical for a wide render.
- The link is a real link first: with JavaScript off it navigates to the mail page; with htmx it
  swaps the list fragment into `#mail-pane` and pushes the page entry, exactly as the foot link
  does today.
- Focus after the swap lands in the list once, not twice (the `focus=list` marker is already
  honoured; verify the second link does not shift the browser's scroll on activation).
- If the measurement shows the post-swap viewport at the foot of the list, the same ticket fixes
  it with one attribute on the back swap — not with script — and pins the behaviour in
  `history_urls_internal_test.go`.
- New/updated tests: a render test in `internal/server/message_internal_test.go` beside
  `TestMessageViewBackReturnsToTheOriginatingList` (`:697-716`) proving both links exist with the
  same href/hx-get and that the top one precedes the headers; a CSS test beside
  `TestAppCSSMessageContentHoldsTheProseMeasure` (`internal/server/mail_layout_css_test.go:225-263`)
  proving the top link is hidden outside the 48rem query and shown inside it.
- `DESIGN.md`'s below-48rem sentence (`:266-273`) gains the clause for it, and
  `docs/agents/` needs nothing.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`templates/partials/message.html`, `static/app.css` (the existing 48rem mail block,
`:2035-2391`), `internal/server/message_internal_test.go`, `internal/server/mail_layout_css_test.go`,
`DESIGN.md`, plus a `tools/browser-smoke/cmd/shots` or `smoke` pass for the measurement.

## Comments

- **Line numbers re-derived against 8d21edf.** The link is `templates/partials/message.html:80`,
  the last child of `.message-nav` (`:77`), inside the view's last element — so the premise holds:
  `.message-back` really is the final thing in the article. The stylesheet's `.message-nav` is at
  `static/app.css:1362` (its flex row at `:1371`, the prose measure at `:1388`) and `.message-back`
  at `:1372`, not `:1362-1379`. The 48rem mail block is `:2053` onward, not `:2035-2391`.
- **The measurement in "Measure before building" was not run here** — browser-smoke is
  deferred to the parent (chrome-headless-shell probes hang agent shells, see
  `docs/dev-environment.md`). So neither the "close as not worth the markup" branch nor the
  conditional post-swap-viewport clause was decided by measurement. What argues against the
  foot-of-list outcome without measuring it: the list fragment carries
  `data-focus-after-swap data-focus-target` (`templates/partials/message-list.html:2`), which
  `static/ui.js`'s `focusMarked` resolves to `#message-list` itself, and focusing an element at
  the top of the pane scrolls its start into view rather than the pane's foot. The back swap
  therefore still states no `show:`, deliberately, rather than gaining an attribute on a guess.
- Accessibility: the leading link is an ordinary anchor with the same accessible name as the
  closing one, so `display: none` above the breakpoint keeps exactly one in the accessibility
  tree and the tab order; the global `:focus-visible` ring reaches it like any link.
- **Review P2s (folded into the merge follow-up).** (a) The comment claim that the change keeps
  "exactly one Back link exposed at any width" is false below 48rem — two identical links are
  exposed there, by design — so the `static/app.css`, `templates/partials/message.html` and
  `mail_layout_css_test.go` comments and the acceptance line above now state the split: above
  48rem exactly one (the foot) is painted, below it both are exposed. (b) The wide CSS comment
  said "the closing one above" (it is at the foot, below) and "the top copy is not rendered at
  all" (it is rendered but not painted, `display: none`); both corrected. (c)
  `TestAppCSSMessageLeadsWithTheBackLinkOnlyBelowTheBreakpoint` now runs the banned list —
  `position:`, `z-index:`, `transition`, `animation` — against the 48rem rule as well as the wide
  one, so a sticky or animated narrow override fails the test too.

## Implementation

- `templates/partials/message.html`: `<a class="message-back-top">` as the view's first child,
  before `<header class="message-headers">`, on the same `BackURL`/`BackGetURL` pair,
  `hx-target`/`hx-swap`/`hx-push-url` and `BackLabel` as the closing link — no new URL, handler
  or `MessageView` field.
- `static/app.css`: `.message-back-top { display: none }` beside `.message-back`, and inside the
  sheet's one 48rem query the shown form (`inline-flex`, `align-self: flex-start`,
  `min-height: var(--control-height-touch)`). No new breakpoint, token, layer, position or motion.
- `DESIGN.md`: the below-48rem sentence gains the clause.
- Tests: `TestMessageViewLeadsWithTheSameBackLink` (`internal/server/message_internal_test.go`,
  beside `TestMessageViewBackReturnsToTheOriginatingList`) and
  `TestAppCSSMessageLeadsWithTheBackLinkOnlyBelowTheBreakpoint`
  (`internal/server/mail_layout_css_test.go`, beside `TestAppCSSMessageContentHoldsTheProseMeasure`).
- Scoped gate: `go build ./... && go vet ./... && go test ./internal/server/ -count=1` — passed.
- Full suite + smoke: deferred to parent.
