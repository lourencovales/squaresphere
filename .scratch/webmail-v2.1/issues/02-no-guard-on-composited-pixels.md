# 02: Composited pixels have no automated guard

**Status:** open
**Type:** task
**Blocked by:** none

## Symptom

A visual regression that preserves box geometry is invisible to every automated
check. `tools/browser-smoke/cmd/geometry` compares numbers — edges, pitches,
widths, a content-fill proportion and horizontal overflow — and `cmd/shots`
captures PNGs for a human to look at. Nothing compares the pixels, so the defects
a reader notices first are the ones no lane can fail on.

## Evidence

- `cmd/geometry` measures `getBoundingClientRect` output and one computed
  `padding`/`border` read for the content edge; the metric list is names like
  `mail.row-pitch`, `search.subject-lane`, `overflow.horizontal`. Every one of
  them is a box dimension, so colour, compositing and paint order are outside
  what the number can express.
- The lane is deliberately outside CI: `tools/browser-smoke` is a nested module
  (`git.assilvestrar.club/lourenco/webmail/tools/browser-smoke`) that the root
  `go.mod` must not depend on, and the runners have no Chrome. It runs when an
  agent or a human runs it.
- `tools/browser-smoke/README.md` states the limit directly: the capture tool
  compares numbers, not images.

## What is uncovered

- **Colour.** A token that resolves to the wrong ink, a state painted in the
  wrong polarity, a contrast regression against the surface, a theme where one
  rule kept a literal hex.
- **Overlap and clipping.** Content drawn over content — a chip over a subject, a
  banner over the list header — where both boxes keep their geometry.
- **Stacking and z-order.** A dropdown behind a pane, a dialog under the sticky
  footer, a toast behind the mode bar: every box is where it should be and the
  wrong one is on top.
- **Composited-only effects.** Opacity, blend modes, shadows, `position: fixed`
  under a transform, and anything a GPU composite decides rather than layout.

## What a guard would cost

A pixel diff needs a committed image baseline (the tracker's evidence policy
gitignores bulk PNG dumps, so a baseline would have to be an explicit, narrow
exception or a hash list), a fixed Chrome version and font stack to be stable at
all, and a tolerance on the diff so antialiasing and subpixel synthesis do not
flap it. It runs only where Chrome exists, which is why it cannot live in CI
today. The cheap half is affordable now: a per-element **computed colour**
assertion beside the geometry metrics (cheap, deterministic, no images), which
covers the colour case and none of the others. That is the shape to try first.

## Done means

Either a computed-paint check that fails when a token's resolved colour changes
for a pinned surface (accepted as the partial guard it is, with the overlap and
z-order cases named as still uncovered), or a recorded decision that pixel
comparison is out of scope with the reasons above — not silence.

## Comments

Filed from the documentation sweep. Kept separate from ticket 01 because a hover
state and a composited pixel are two different denials: one is about input, one
is about output, and the guard that fixes one does not fix the other.
