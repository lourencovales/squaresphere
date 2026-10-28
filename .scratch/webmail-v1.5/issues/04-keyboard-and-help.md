# 04: keyboard additions and the help dialog

**Type:** task
**Status:** ready-for-agent
**Blocked by:** 01, 03
**Read first:** [`../spec.md`](../spec.md), `static/keyboard.js`, `templates/partials/keyboard-shortcuts.html`, `templates/partials/help.html`

## Context

`static/keyboard.js` binds `j k o/Enter r f d s ?` and activates existing controls
rather than issuing its own requests — a design that must survive. `?` currently
toggles a `<details>` block containing a `<table>`; `keyboardShortcuts` in
`internal/server/help.go` is the single source of truth for the help page and the
inline block. `/`, `x`, and `;` do not exist yet, so the new selection and quick
filter cannot be driven from the keyboard.

## Work

- Extend `keyboardShortcuts` with `Group` (`Navigation`, `Reading`, `Actions`,
  `Bulk`) and the new rows:
  - `/` — focus the quick filter;
  - `x` — select/deselect the focused row;
  - `;` — focus the selected-message action bar;
  - `Esc` — clear the selection or close the dialog;
  - `Ctrl+K` — open search (wired in ticket `09`);
  - `l` / `a` — Reply Later / Set Aside (wired in ticket `08`).
  Ticket `04` adds the rows and the first four bindings; `08` and `09` add their
  own bindings and tests.
- Group the table in `templates/partials/keyboard-shortcuts.html` by `Group`
  with a row header; keep it a real `<table>` with a caption.
- Replace the `<details>` help with a native `<dialog id="keyboard-help">` in
  `templates/partials/mail.html` (and any other page that renders the inline
  help), labelled by its heading and closable by Esc, a close button, or the
  backdrop. `?` calls `showModal()`; closing returns focus to the previously
  focused element. Do not build a custom focus trap.
- `keyboard.js`:
  - add the four bindings, respecting `isTyping` and `event.defaultPrevented`;
  - `/` calls `.focus()` on `#quick-filter` and `preventDefault()`;
  - `x` dispatches `webmail:selection-toggle` (ticket `03` handles the
    checkbox), and `;` focuses the first control in `[data-bulk-actions]`;
  - `Esc` clears selection first if any, otherwise closes the dialog;
  - `?` opens the dialog instead of toggling `<details>`.
- Keep every existing binding intact and keep the "activate a real control"
  pattern: if the current view has no control for an action, dispatch the
  observable `webmail:shortcut` event rather than pretending.
- `/help` renders the same grouped table; keep its route and heading.

## Do not

- Do not add `g` sequences or a second key grammar.
- Do not implement custom focus trapping; use `<dialog>`.
- Do not bind `Ctrl+K`, `l`, or `a` here; tickets `09` and `08` own those.
- Do not move keyboard state into `localStorage`.
- Do not let `/` fire while an input, textarea, select, or contenteditable is
  focused.

## Acceptance criteria

- `?` opens a modal dialog; Esc and the close button close it; focus returns to
  where it was; the dialog is labelled and the table is grouped.
- `/` focuses the quick filter from the list; `x` toggles the focused row's
  checkbox and updates the count; `;` focuses the action bar; Esc clears a
  selection before closing the dialog.
- Typing `/` inside an input inserts a slash and does not steal focus.
- The existing `j k o/Enter r f d s` bindings and their tests still pass.
- `/help` and the dialog show the same rows and groups.
- Full gate passes; browser-smoke the dialog and the four bindings.

## Verification notes

Handler test asserts `keyboardShortcuts` has unique keys and non-empty groups.
Render tests assert the dialog exists with a heading and the grouped table.
Browser-smoke: open/close, focus return, `/` from the list, `x` on a row, `;`,
Esc order.
