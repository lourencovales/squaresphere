# 01: No check has ever rendered a hover or focus state

**Status:** open
**Type:** task
**Blocked by:** none

## Symptom

Hover and keyboard-focus styling is unverified by construction. Nothing in
`tools/browser-smoke` asserts what a `:hover` or `:focus-visible` state paints, so
a row that loses its hover cue, a focus ring that a later rule cancels, or a
tab order that skips a control all leave every lane green.

## Evidence

Read against the tree at `3dfdb1b`:

- `cmd/geometry` sends no input beyond the sign-in form fill: `chromedp.Navigate`,
  `WaitVisible`, the two `SendKeys` calls that log in, and one `Evaluate` of
  `metricsJS`. It reads boxes, so it cannot see a state that a pointer or a key
  produces.
- `cmd/smoke` does send real keys and asserts what they produce — the keyboard
  cursor's current row, `aria-selected`, focus landing on the message link,
  caret and value surviving the compose autosave — and `cmd/diag` has a click
  helper (`DispatchMouseEventTypeMouseMoved` / `Pressed` / `Released`, used to
  reach the leave-link warning). Those assertions are about **DOM state and
  focus targets**, not about computed paint: no lane reads
  `getComputedStyle` for a hover or focus rule, and no lane measures a focus
  ring's width, offset or contrast at the moment it is shown.
- `tools/browser-smoke/README.md` records the gap in its own words ("Hover and
  focus states are never rendered here. The harness sends no pointer or key
  events"). That sentence is stale for the module as a whole — `cmd/smoke` does
  send key events — and true for `cmd/geometry`, which is the lane that measures
  style rather than behaviour.

## Done means

A check that moves the pointer and tabs focus, and asserts the rendered state:

1. Hover a message row, a folder, a toolbar button and a field, and assert the
   changed computed property (background, border colour, cursor) differs from
   the resting state by a stated amount — not merely that a class is present.
2. `Tab` through the page and assert every interactive control in the declared
   order receives `:focus-visible` with the focus ring's measured width and
   offset, and that the ring's contrast against its surface clears the design
   rule `DESIGN.md` states.
3. The check fails when the hover rule is deleted and when the ring's
   `outline` is set to `none`, both seen failing before it counts.

## Comments

Filed from the documentation sweep. The claim arrived as one line in a
"still open" list; the code narrows it (state is checked, paint is not), which is
why the done-criterion is about computed style rather than about input events.
