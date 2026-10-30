# 03: Accessible keyboard row navigation

**Type:** task
**Status:** claimed

## Work

Make `j`/`k` move DOM focus to each row's message link while preserving the visual current-row treatment and existing `o`/Enter, `x`, and selection behavior. Remove unsupported ARIA rather than converting the table to a grid. Keep shortcuts out of text fields and preserve modal behavior. Add browser-level keyboard/focus regression coverage in the nested smoke module where appropriate.

## Acceptance

- `j`/`k` visibly selects and focuses the current message link in both directions with bounded behavior.
- Enter opens the focused message; `x` toggles the same row; selection count remains correct.
- No unsupported `aria-selected` remains on ordinary table rows.
- Inputs, dialogs, and existing shortcuts do not regress.
- Focused tests and full Go gate pass.
