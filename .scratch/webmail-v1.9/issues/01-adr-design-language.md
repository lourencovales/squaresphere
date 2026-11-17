# 01: ADR-0018 — evolve the design language

**Status:** open
**Type:** task
**Blocked by:** (none)

ADR-0016 made everforest dark the design language; ADR-0017 fixed the v1.5
interaction model. Neither anticipated the parcel analysis
([`../parcel-analysis.md`](../parcel-analysis.md), §1, §3, §7): the current
rules forbid the exact mechanisms parcel uses for quiet hierarchy (glyph slots,
a second accent, chips, coloured depth). This ticket changes the rules; the
following tickets implement inside them.

## Decision to record (ADR-0018)

The design language keeps: everforest surfaces in both themes, one-stylesheet
no-build stack, depth by tone and border (never shadow), WCAG contrast
discipline, one primary action accent per view for **actions**.

It adds:

1. **Glyph slots.** Flagged, attachment (and the future star) render as inline
   SVG glyphs from `static/icons` in a reserved fixed-width slot, not words.
   Each glyph carries an accessible name (the words they replace) via
   `aria-label`/`title`.
2. **A second chroma role: `attention`.** Starred/flagged state may use a
   fitted amber (`#D9A400`-hue adjusted for everforest contrast) that never
   carries actions. `accent` remains the state currency for unread, selection,
   focus, matches (parcel-analysis §1.3).
3. **Monochrome chips.** Label chips (search scope, quick-filter chips) are
   pills: `surface-muted` fill, 1px `border`, `text` ink, medium weight; no
   per-label hue ever.
4. **Quote depth encoding.** In message rendering, nesting depth may encode as
   indent + a 4px saturated bar + ~10% tint, one hue per depth level (≤3
   levels), square corners; hues come from a fixed depth ramp recorded in
   DESIGN.md.
5. **The mode bar.** A persistent bar is part of the interface chrome and may
   carry a mode badge and clickable key hints (monospace glyph + muted label).

## Acceptance

- `docs/adr/0018-design-language-evolution.md` exists, records the decision,
  the requirement it serves (quiet hierarchy, per the parcel analysis), the
  alternatives considered (full restyle; staying strict), and what would
  reverse it.
- `DESIGN.md` is regenerated/updated: new `attention` token in both palettes
  (fitted for 3:1 on `surface`), the glyph-slot rule, the chip rule, the
  quote-depth ramp, the mode bar. The "one accent-bearing element" rule is
  restated to cover the two-role split (action accent vs attention chroma).
- `static/app.css` declares the new tokens (`--attention`, quote-depth ramp,
  glyph-slot sizing) — declaration only; consumers land with tickets 02–04.
- Both palettes' new tokens pass the measured contrast rules DESIGN.md already
  states (attention: ≥3:1 on `surface` as text/glyph ink; the tint fills are
  non-text).
- No template consumes the new tokens yet (that is ticket 02+).

## Files likely touched

`docs/adr/0018-*.md`, `DESIGN.md`, `static/app.css`, tests in
`internal/server/` (CSS-seam pattern: a `*_css_test.go` asserting the new
tokens exist and are theme-paired).
