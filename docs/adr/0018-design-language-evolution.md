# Design language evolution: glyphs, attention, chips, depth, and the mode bar

## Context

The v1.9 port of parcel's UI lessons
([`.scratch/webmail-v1.9/record.md#01-adr-design-language`](../../.scratch/webmail-v1.9/record.md#01-adr-design-language);
the evidence was a pixel-measured analysis of parcel's four marketing screenshots plus a
source read of parcel and of this repo, and it is in git history under
`.scratch/webmail-v1.9/`)
found that the direction ADR-0016 set — everforest, flat, borders not shadows,
one accent — forbids the exact mechanisms parcel uses for quiet hierarchy:
state glyphs, a second chroma for starring, chips, and colour-encoded reply
depth. ADR-0016's own review said the interface's problem "is not its colours";
the parcel analysis is the evidence that the *system*, not the palette, is the
remaining ceiling. The user decision for v1.9: evolve the language, keep the
stack (one stylesheet, no build, no shadows, WCAG discipline).

## Decision

The design language keeps everything ADR-0016/0017 set — everforest surfaces in
both themes, one-stylesheet no-build stack, depth by tone and border (never
shadow), the measured-contrast contract — and adds five mechanisms, each with
its measured constraints:

1. **Glyph slots.** Message-list state (flagged, has-attachment, and starred
   when it arrives) renders as an inline SVG glyph from `static/icons` in a
   reserved fixed-width slot — not a word. Each glyph carries the word it
   replaced as its accessible name (`aria-label`/`title`), so nothing is lost
   to assistive tech. Slot width is one size (`1.25rem`), reserved when empty
   so text never shifts.
2. **`--attention`, the second chroma role.** Ink of state, never of action:
   starred/flagged glyphs. Parcel's amber `#D9A400`, fitted — dark takes it
   as-is (5.50:1 on `--surface`), light darkens to `#A35B00` (4.80:1 on
   `--surface`, 4.52:1 on `--bg`). Distinct in hue from `--focus`'s everforest
   yellow so a starred glyph is never mistaken for focus. `--accent` remains
   the only action colour; the "one accent-bearing element per view" rule is
   restated to exempt the attention glyph (state, not action).
3. **Monochrome chips.** Label and filter chips are pills: `--surface-muted`
   fill, 1px `--border`, `--text` ink, medium weight, pill radius. No per-label
   hue, ever: parcel's chips are monochrome because hue-coded chips read as
   confetti while monochrome pills read as filing (analysis §1.2.5, §6.2).
4. **Quote-depth ramp.** In message rendering, reply nesting encodes as
   indent + a 4px bar + a faint tint, one hue per level, square corners, at
   most three levels: `--quote-1-bar` everforest blue, `--quote-2-bar` green,
   `--quote-3-bar` red. Dark takes everforest literals (5.74, 6.23, 4.55:1 on
   `--surface`); light takes the fitted accents (`#1177a6`, `#668c3a`,
   `#d22e33`; 4.62, 3.62, 4.66:1). The bars are meaningful graphics under
   WCAG 1.4.11, so all six values are held to 3:1 by the contrast gate.
   **Corrected 2026-12-01:** this paragraph first named `aqua`, a different
   everforest ink (`#83c092`, 5.89:1); the shipped value has always been blue
   `#7fbbb3` at the 5.74:1 quoted here, so only the label moved — see
   [`../research/everforest-palette-audit.md`](../research/everforest-palette-audit.md).
5. **The mode bar.** A persistent bar in the footer chrome may carry a mode
   badge (solid `--accent`, uppercase, square outer corners) and clickable key
   hints (monospace glyph in `--accent`, label in `--text-muted`, no keycap
   boxes). A hint button must press the same key the keyboard handler would —
   the parity rule from parcel's `kit.zig`.

The contrast gate (`TestAppCSSTokenContrast`) gains the pairs for `--attention`
and the three quote bars on `--surface` at 3:1; `DESIGN.md` documents all six
new tokens in both palettes (enforced by `TestDesignMDMatchesAppCSS`).

## Consequences

- The palette grows from 13 to 19 tokens, all theme-paired; no consumer rule
  ships with this ADR — the following tickets (list rows, reader, mode bar)
  add them one surface at a time, each with its own tests.
- `attention` is the second fitted ink family parcel contributes (after the
  ADR-0016 fits); its hue is not everforest's, and the ADR says so out loud
  rather than leaving it to look like drift.
- Glyphs make the list quieter for sighted readers and *louder* for screen
  readers only in the sense that a glyph's accessible name replaces a word that
  was already there — no information is added or lost.
- Quote tints are computed at use (`color-mix`), not stored, so the ramp stays
  three tokens per theme.

## Alternatives considered

- **Full restyle to parcel's neutral palette.** Rejected by the user: everforest
  is the identity; parcel's lessons are the information design, not its pixels.
- **Stay strict (ADR-0016 as written).** Rejected: the port's highest-impact
  items (glyph slots, depth encoding) are impossible under the words-not-glyphs
  and one-chroma readings, and the analysis shows those are exactly what
  carries parcel's perceived quality.
- **Hue-coded label chips (parcel's Gmail semantics).** Rejected even though
  parcel maps label colours to theme hues: our labels are user folders, and
  the analysis's own finding (§6.2) is that monochrome chips read as filing.

## Reversal

Reverse any of the five mechanisms if the evidence that justified it goes:
the attention role if a user test shows the two-role split still reads as two
competing accents (the original one-accent rule returns); the quote-depth ramp
if the reader drops depth bars for a text cue or the bars test as noise
rather than structure; glyph slots and the mode bar if a11y testing shows the
accessible names or clickable hints harm more than the visuals help. The
monochrome-chip rule reverses only with a label model that gives hues meaning
per-user — with folder labels it has none.

## Follow-ups

| Item | Position |
| --- | --- |
| Consumers: list rows, reader depth, mode bar | v1.9 tickets 02–05 |
| Regenerate DESIGN.md prose from app.css | each consuming ticket |
