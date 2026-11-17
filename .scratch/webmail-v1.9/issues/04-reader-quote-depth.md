# 04: Reader — quote-depth encoding and an interpunct meta line

**Status:** resolved
**Type:** task
**Blocked by:** 01

Port parcel's reader signals ([`../parcel-analysis.md`](../parcel-analysis.md)
§2.2–2.5): the opened message reads as a structured conversation, not a wall.

## Changes

1. **Quote depth encoding.** The message-body sanitizer already renders quoted
   blocks (check `internal/sanitize/` for the current `blockquote` treatment).
   Restyle by nesting depth: indent + a 4px left bar in the ADR-0018
   depth-ramp hue + a faint tint fill, square corners, text dimmed one tone
   per level; ≤3 levels, then repeat the deepest. This replaces whatever
   border/indent `blockquote` currently gets in `app.css`. Existing CSP and
   sandbox rules untouched (ADR-0005/0009).
2. **Meta line.** The message header's meta row (from/date/size etc.) joins
   with interpuncts (` · `) instead of stacked lines or brackets:
   `From name · Nov 3, 12:04 · 2 KB`.
3. **Action buttons.** Reply/Reply all/Forward (where present in the message
   partial) get leading stroke glyphs from `static/icons`, same family as
   ticket 02's slots.

## Acceptance

- `app.css` carries the depth ramp from ADR-0018; `blockquote` nesting 1–3
  each get bar + tint + indent; no radius on the bands.
- The meta line renders with interpunct separators in
  `templates/partials/message.html`; screen-reader/`aria` treatment unchanged
  or improved (the separators are decorative).
- Message body rendering unchanged semantically: same sanitized HTML, same
  CSP scope, same iframe; only the stylesheet and the meta-line template
  change.
- CSS-seam test pins the depth ramp classes; render test pins the meta line;
  existing message/attachment/remote-content tests pass.

## Files likely touched

`static/app.css`, `templates/partials/message.html`,
`templates/partials/message-body.html` (only if the sanitizer emits depth
classes today — if it doesn't, do it in CSS by nesting only), tests.

## Comments

- Implemented by a worker subagent (tdd, worktree). Not committed; tree left dirty.

- **The ticket's premise about where the CSS lives is wrong, and the delivery
  seam moved (supervisor-approved decision 1).** `static/app.css` cannot reach
  inside the message body at all: the frame is a `sandbox=""` srcdoc document
  with an opaque origin and its own CSP of `style-src 'unsafe-inline'` only
  (`sanitize.MessageScopeCSP`, ADR-0005/0009), so no same-origin stylesheet link
  is permitted and today the frame carries **no** stylesheet — the ticket's
  "restyle `blockquote` in `app.css`" would have been dead CSS. Depth *is*
  knowable: bluemonday preserves nested `<blockquote>` (verified: 3-deep in,
  3-deep out), so pure CSS nesting is the depth mechanism — no depth classes, no
  attribute, no change to the sanitized markup. The rules therefore live in a new
  frame-scoped sheet, `internal/sanitize/message.css`, injected by
  `sanitize.MessageDocument` as one trusted inline `<style>` element — the same
  mechanism and trust boundary as the CSP meta it already writes. Sandbox
  attributes, the sanitized body and both CSP scopes are untouched;
  `app.css`'s "no rule reaches inside the sandbox" note is still true (it now
  points at the frame sheet) and DESIGN.md records the split.

- Quote rules: per level, indent (`padding-left: 0.75rem`), a `4px` left bar in
  `var(--quote-N-bar)`, a faint tint of the same hue
  (`color-mix(in srgb, var(--quote-N-bar) 10%, transparent)`), `border-radius: 0`,
  and text one tone dimmer (`color-mix(in srgb, currentColor 85%, transparent)`).
  Levels are `blockquote`, `blockquote blockquote`, `blockquote blockquote
  blockquote`; those selectors already match every deeper blockquote, so the
  deepest band repeats, and a fourth-level rule sets `color: inherit` so the ink
  step stops compounding instead of fading out at six levels of quoting.

- **`!important` on the quote chrome (supervisor-approved decision 2).**
  `border-left`, `padding-left`, `background-color` and `border-radius` carry it
  so a sender's inline styles on its own quoted block cannot defeat the reader's
  structure cue (Gmail puts `margin`/`border-left` inline on `<blockquote>`).
  Nothing else is forced: the per-level ink step is best-effort and loses to an
  inline colour, which is the accepted degradation.

- The six ramp values are restated in `message.css` because the two CSP scopes
  cannot share a stylesheet. `TestFrameQuoteRampMatchesAppCSS` parses both files
  and holds the light and dark `--quote-N-bar` values equal, so a palette change
  cannot leave the frame behind.

- Meta line: `templates/partials/message.html` joins From and the date inside the
  existing `From` `<dd>` — `Alice <…> · 2026-03-04 05:06` — with the separator in
  an `aria-hidden` span (decorative), the date's label moved into a
  `visually-hidden` prefix beside its value, and its own `<dt>`/`<dd>` pair
  dropped. The case is unchanged; **no message-size field exists on
  `MessageView`**, so the line is From · date only — adding size would be new
  data surface, not a restyle. CSS: `.message-meta-date` loses
  `margin-left: auto` (it is no longer pushed to the row's end) and
  `.message-meta-sep` takes the muted tone. The sender links
  (`From this sender` / `Add to contacts`) still sit on that row, after the meta
  pair.

- Action glyphs: `static/icons/icon-reply.svg`, `icon-reply-all.svg`,
  `icon-forward.svg` — stroke glyphs in the same family as `icon-attachment`
  (24-unit viewBox, 2-unit round strokes, no fill), masked into a `1rem` box with
  the `.message-glyph` technique and painted in `currentColor` so Reply keeps
  `accent-contrast` ink and the others `text`. The `<span>` is `aria-hidden`; the
  label text is unchanged, so every accessible name is what it was.

- Tests added/updated: `internal/sanitize/frame_css_test.go` (frame carries the
  sheet, meta-before-style order, body untouched; depth-ramp seam; ramp drift
  against `app.css`), `internal/server/message_internal_test.go`
  (`TestMessageViewMetaLineJoinsWithInterpuncts`,
  `TestMessageViewActionGlyphsAreDecorative`, and the header-shape test updated
  for the new line), `internal/server/message_sender_internal_test.go` (actions
  trail the meta pair), `internal/server/message_view_css_test.go` (the
  `margin-left: auto` pins replaced by the interpunct/no-push assertions; the
  action-glyph mask seam), `internal/server/assets_test.go`
  (`TestActionGlyphIconsAreServed`).

- Validation: `go build ./...`, `go vet ./...`, `go test ./...` all green with
  `/home/claude/webmail-dev/dev.env` sourced (postgres on 127.0.0.1:55432).

- **Not verified in a browser.** The ramp's computed rendering (the
  `color-mix` tints and the `!important` overrides inside the sandboxed frame) is
  pinned by CSS-text tests only; a `tools/browser-smoke` run needs a live server,
  IMAP and a quoted message, which this lane did not set up.

## Comments

- Implemented by a worker subagent (tdd, use-modern-go, worktree; synced to
  main and committed as "v1.9 ticket 04: quote depth in the message frame,
  interpunct meta line, action glyphs", 14 files, +616/−30).
  **Seam decision (supervisor-approved):** app.css cannot reach the message
  frame (sandbox="" srcdoc, opaque origin, style-src 'unsafe-inline' only),
  so the quote-depth stylesheet is a new embedded
  `internal/sanitize/message.css` injected by `sanitize.MessageDocument` as
  one trusted inline `<style>` — the same mechanism as its CSP meta. Ramp
  values mirror app.css and `TestFrameQuoteRampMatchesAppCSS` keeps the two
  equal (both themes, six values). Depth is pure CSS nesting over the
  sanitizer-preserved `<blockquote>` structure: no classes, no markup change.
  `!important` on the four chrome properties only (a sender's inline styles
  cannot defeat the reader's depth cue); ink dimming is best-effort
  color-mix, deliberately not `!important`. Meta line: From · date with the
  interpunct decorative and the date label visually hidden (size dropped —
  no `Size` field on `MessageView`; review judged a new data surface out of
  scope). Action glyphs: masked SVGs in currentColor, accessible names
  unchanged.
- Independent review (reviewer subagent, fresh context): **APPROVED** — all
  six criteria PASS with evidence (the sanitizer strips any message-carried
  `<style>`, so exactly-one injection is structural); the seam decision and
  the dropped size both endorsed; sandbox/CSP untouched. Gate run by the
  supervisor after review: build/vet/test green (0 failing packages).
  Report-only: visual rendering of the tints/interpunct line is pinned by
  CSS-text and template tests, not a live browser — the browser-smoke lane is
  the natural follow-up for the whole v1.9 phase. Resolved.
