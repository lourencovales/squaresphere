# Geometry baseline tolerances: 2px, 2 points, and zero

**Status:** accepted (v1.10). Recorded here in v2.1; the mechanism it governs is
`tools/browser-smoke/cmd/geometry`; the values live in
`tools/browser-smoke/geometry-baseline.json`, per metric.

## Context

`cmd/geometry` compares rendered boxes against a committed baseline and exits
non-zero on drift. A comparison needs a tolerance, and the tolerance is a
trade-off with a failure at each end: too tight and subpixel layout flips a
green run red (fractional rems, baseline centring and font metrics put a few
tenths between two runs of the same stylesheet, and a capture does not
reproduce to the tenth of a pixel), too loose and a deliberate spacing change
passes unseen. A flaky guard gets regenerated to silence it, and a guard
regenerated to silence it has stopped guarding.

## Decision

- **2px for every edge, pitch and height.** Finer than any deliberate spacing
  change — the smallest rung above zero on the spacing ladder is 4px — and wide
  enough to absorb subpixel layout. A tolerance wide enough to hide a 4px move
  would hide the step the design system actually has.
- **2 percentage points for a content-fill proportion**, which is 51px of a 2560
  window: the same argument in the metric's own unit — finer than any deliberate
  change to a cap, wide enough to absorb subpixel layout.
- **0px for horizontal overflow.** The grammar forbids a page that scrolls
  sideways, so the only correct value is exactly zero. `scrollWidth` is an
  integer count of layout overflow, so the browser rounds it: overflow below
  half a pixel reads as 0 and passes. The tolerance is zero because the correct
  value is zero — no rounding is allowed for in this metric — not because the
  number is exact, so half a pixel of overflow is a page that scrolls and cannot
  be seen from this reading.

## Alternatives considered

- **One tolerance for every metric.** Rejected: a proportion, a px length and an
  overflow integer do not share a unit, and one number would be too loose for
  overflow or too tight for a pitch.
- **A percentage tolerance on every metric.** Rejected: 2% of a 44px row pitch
  is under a pixel, which houses subpixel layout while still admitting the 4px
  rung; on a proportion it is the same rule in its own unit; on overflow it is
  wrong, because the correct value there is zero.
- **Pixel-diff images instead of numbers.** Out of scope, not rejected: the lane
  measures boxes, and a composited-output guard is still missing (a recorded
  open debt in `tools/browser-smoke/README.md`).

## Consequences

- A `-check` failure means either a regression to fix or a change to accept on
  purpose; accepting one means saying so in the commit and running `-update`.
- A metric the baseline has no entry for is a failure, and an entry nothing
  measures is a failure, so the tolerance can never be widened by quietly
  dropping coverage.
- A Chrome upgrade that changes synthesis or metrics will show up as drift: the
  provenance block records the Chrome version, and `-update` is the deliberate
  act that absorbs a toolchain change.
