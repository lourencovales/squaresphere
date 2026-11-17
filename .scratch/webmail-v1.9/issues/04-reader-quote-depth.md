# 04: Reader — quote-depth encoding and an interpunct meta line

**Status:** open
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
