# 03: Accessible keyboard row navigation

**Type:** task
**Status:** resolved

## Work

Make `j`/`k` move DOM focus to each row's message link while preserving the visual current-row treatment and existing `o`/Enter, `x`, and selection behavior. Remove unsupported ARIA rather than converting the table to a grid. Keep shortcuts out of text fields and preserve modal behavior. Add browser-level keyboard/focus regression coverage in the nested smoke module where appropriate.

## Acceptance

- `j`/`k` visibly selects and focuses the current message link in both directions with bounded behavior.
- Enter opens the focused message; `x` toggles the same row; selection count remains correct.
- No unsupported `aria-selected` remains on ordinary table rows.
- Inputs, dialogs, and existing shortcuts do not regress.
- Focused tests and full Go gate pass.

## Evidence

Reviewed against commit `fdfadc8`; the independent reviewer returned PASS with
no blocking findings. `j`/`k` move DOM focus to the row's `.message-link` while
the row keeps the visual `.selected` treatment, and the unsupported
`aria-selected` attribute is removed from ordinary table rows. Focused tests
(`TestAppCSSMarksTheKeyboardCursorWithTheSelectedClass`,
`TestKeyboardScriptMovesFocusToTheRowLink`,
`TestKeyboardScriptSuppressesWhileTyping`,
`TestKeyboardScriptYieldsToOpenHelpDialog`) are green; the nested browser-smoke
`KEYBOARD` check drives the cursor, selection, modal and input gates in Chrome
and absorbs realtime out-of-band list refreshes.
