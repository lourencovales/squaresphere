# 04: keyboard additions and the help dialog

**Type:** task
**Status:** resolved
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

## Implementation notes (v1.5 ticket 04)

The ticket's context is partly stale; these are the deviations taken, each
keeping the spec (D22/D30) intact:

- There is no inline `<details>` help block left in `mail.html` — v1.2 removed
the duplicate. The dialog is added to `mail.html` as a new element; no
`<details>` was invented to replace.
- No rows for `Ctrl+K`, `l` or `a`. They are not bound until tickets `09` and
`08`, and documenting an unimplemented key is a lie in the help. Rows were added
for `/`, `x`, `;` and `Esc` only; `08`/`09` add their own rows with their own
bindings.
- The quick-filter input is `#quick-filter-q` (ticket `01`), not
`#quick-filter`.
- Groups: Navigation = `j`, `k`, `o / Enter`, `/`; Reading = `r`, `f`, `s`;
Actions = `d`, `?`; Bulk = `x`, `;`, `Esc`. `keyboardShortcuts` is ordered by
group (the table renders a heading when the group changes), and a handler test
pins that contiguity so one heading per group stays enough.
- The dialog is the native `<dialog id="keyboard-help">` labelled by its `<h2>`,
closed by its `method="dialog"` Close button, a backdrop click, or Esc; focus
returns through the native `close` event. No custom trap. **Superseded by the
review fix below:** Esc clears a selection only when the dialog is *not* open;
with it open, Esc closes the dialog and leaves the selection alone.
- `tools/browser-smoke` asserted the removed `.keyboard-help` `<details>`; its
`?` check now reads `document.getElementById('keyboard-help').open`.

## Review fix (ticket 04, after the first review)

Two findings, both in the keydown handler of `static/keyboard.js`:

1. **Page shortcuts fired behind the open help dialog.** Focus sits on the
dialog's Close button, which `isTyping` does not treat as typing, so `j k o r f
d s x ; /` still ran against the message list underneath the modal. The handler
now returns early after reading `key` and before the switch when the dialog
exists and is open, except for `Escape` and `?` — and that return does **not**
`preventDefault`, so the dialog and the browser keep their own meaning for every
other key.
2. **Esc while the modal was open mutated the background selection.** The old
order called `clearSelection()` first, so with a selection active the dialog
stayed open and `preventDefault` suppressed the native close. The `Escape` branch
now closes an open dialog and nothing else; with no dialog it keeps the old
clear-selection behaviour (ticket `03`). The acceptance wording "Esc clears a
selection before closing the dialog" is superseded for the modal-open case; the
help row now reads "Close this help, or clear the selection".

`internal/server/assets_test.go` gained
`TestKeyboardScriptYieldsToOpenHelpDialog`, which pins both as source order: the
gate string must appear before `switch (key) {`, and inside the `Escape` branch
the dialog-open guard and `closeHelp()` must precede `clearSelection()`.

`cmd/smoke`'s KEYBOARD check now drives the behaviour in a real browser: with the
dialog open it presses `j` and `x` and asserts the cursor row and the bulk bar did
not move, then makes a selection, reopens the dialog, presses Escape and asserts
the dialog closed with the selection intact, and a second Escape clears it.
Observed PASS against the ticket's build; the same probe against the pre-fix
`keyboard.js` FAILs with "page shortcuts fired behind the open help dialog:
cursor row 0 -> 1, bulk bar shown true", so the check discriminates.


## Evidence

Reviewed in two passes. The first review confirmed a major defect: page shortcuts
still fired behind the open modal, and Esc cleared a background selection instead
of dismissing the dialog. The fix pass added an open-dialog gate before the key
switch and made Esc close the modal first; a browser probe proved both with a
discriminating pre-fix run. The focused re-review returned PASS. Supervisor gate:
`gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./... -count=1` green, SQLite conformance green. The nested
`tools/browser-smoke` module still builds and vets; its KEYBOARD check now drives
the real dialog, and the probe was run against throwaway instances.
