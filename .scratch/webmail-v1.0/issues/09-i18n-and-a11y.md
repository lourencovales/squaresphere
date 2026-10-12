# 09: Decide and declare localization and accessibility scope

**Type:** task
**Blocked by:** —
**Status:** open

## Context

Two "second-class user" surfaces are ambiguous, which is worse than either
extreme:

- **Localization.** The app is English-only with no locale layer (a `grep` finds
  no i18n/gettext scaffolding in `internal/`). The blueprint's objective never
  required translations, but the app is described as **Roundcube-class**, and
  Roundcube is heavily translated. A user reasonably cannot tell whether a
  missing translation is a bug or a choice.
- **Accessibility.** Milestone 7.4 shipped an a11y baseline — landmarks,
  `aria-label`s, keyboard navigation (`static/keyboard.js`), focus management,
  a shortcuts reference (`templates/partials/keyboard-shortcuts.html`) — but there
  is no conformance statement and no automated check. "We did some a11y" is not a
  promise an operator can rely on.

## Work

- Take decision **D1** from [`spec.md`](../spec.md) and record it. The recommended
  position is to **declare** rather than scaffold:
  - **English-only in 1.0**, stated in the compatibility policy, with a note on
    whether a 1.x is expected to add i18n and what that would touch (every
    template).
  - **"Keyboard-operable baseline, not WCAG 2.1 AA conformant"** — and then make
    the baseline *checkable*: pick the handful of concrete properties that are
    true today (every interactive control reachable and labelled, focus visible
    and moving predictably across the htmx swaps the app relies on, the chatty
    parts — calendar grid, invitation prompts, the hour grid — usable without a
    pointer) and assert them where a test can.
- If the decision goes the other way and 1.0 must ship i18n, that is a much
  larger change: say so in the resolution and re-scope this ticket explicitly
  rather than half-doing it.
- Either way, remove the ambiguity: a reader should be able to find the decision
  from `README.md` and from the compatibility policy.

## Acceptance criteria

- Both scopes are **declared in writing** with a rationale, linked from the
  compatibility policy.
- Whatever baseline is claimed is defined as concrete, testable properties, and at
  least the focus/keyboard-through-swap property is pinned by a test (the browser
  smoke harness already drives keyboard moves on the calendar grid).
- If i18n is in scope, the re-scoped work is written down with its size.

## Verification

- Any claimed a11y property is checked against the rendered markup or driven in
  the smoke harness — not asserted from intent.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
