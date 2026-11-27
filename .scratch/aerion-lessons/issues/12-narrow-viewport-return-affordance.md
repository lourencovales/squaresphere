# 12: A return affordance at the top of a message on a narrow viewport

**Status:** open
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
- It is visible only below `48rem`: above the breakpoint it is `display: none`, so exactly one
  "Back to list"/"Back to results" link is exposed at any width and the desktop DOM keeps its
  current order. CSS only — no new breakpoint, no token, no `z-index`, no `position: fixed`, no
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
