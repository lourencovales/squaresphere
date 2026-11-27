# 01: Escape-ladder completion and destructive-key guard

**Status:** resolved
**Type:** task
**Blocked by:** (none)

`static/keyboard.js` has half an Escape ladder and a key guard that is narrower than
the keys it protects.

**The ladder today** (`static/keyboard.js:286-299`): Esc closes the help dialog if one
is open, else clears the multi-selection, else falls through to the browser. There is
no rung that closes an **open message**. So with a message open and nothing selected —
the common state while reading — Esc does nothing, and the user has to reach for a
click target. Aerion's ladder has five rungs, ordered
`focus mode off → responsive viewer overlay → responsive sidebar overlay → clear
checkboxes → close conversation` (`aerion` `App.svelte:1268-1296`, verified in
`../../aerion-ui-verification.md` §B4). We need the rungs we can have:
**help dialog → close the open message → clear the selection → browser default**.
Order matters: closing what is *on top* first is the invariant that made their ladder
work, and the selection must survive a message close (the user's checked rows are a
different intention from the message being open).

**The guard today**: keys are suppressed only inside an open `dialog` element
(`keyboard.js:244-250`) and while focus is in a text field (`isTyping`,
`keyboard.js:37-42`, used at `:232,238,242`). `d`, `f` and `s` therefore still fire
when the composer is open and focus is *not* in one of its inputs — e.g. after a click
on the composer's own chrome — which is exactly the class of accident the guard exists
to prevent. Aerion blocks reply chords while composing (`App.svelte:919-927`), but its
guard is coarser than its own doc claims — it returns for every key, not just the
chords (`../../aerion-ui-verification.md` §B6). Take the intent, not the implementation:
**destructive keys (`d`, and the reply/forward pair `r`/`f`) refuse to fire while a
dialog or the composer owns the surface; ordinary navigation and non-destructive keys
keep working** — except that while a dialog is open the existing early return still
owns the whole keyboard.

The ladder order and the guard rule must be written down where the binding table lives
(`internal/web/shortcuts.go` header comment) and rendered in the help surface, because
the table and the dispatcher are separately maintained (`internal/web/shortcuts.go:20-46`
vs `static/keyboard.js:248-307`) and that split is what ticket 03 tests.

## Acceptance

- `static/keyboard.js` gains a close-message rung in `case "Escape"`, above the
  clear-selection rung and below the help-dialog rung. The rung closes the open message
  by activating the existing server-rendered close control — no new endpoint, no new
  fetch, because every shortcut in this file activates an htmx-enabled control.
- `static/keyboard.js` gains a single guard used by `d`, `r` and `f`: returns early
  when `document.querySelector("dialog[open]")` matches or when `<body>`/the mail
  surface carries the composer-open state the composer template already sets. The key
  is not `preventDefault`ed, so the browser's own meaning survives.
- Tests in `internal/server/assets_test.go` (which already pins `keyboard.js` source
  strings — see `TestKeyboardScriptBindsShortcuts:548-580`) assert, by parsing the
  `case "Escape"` block, that the close-message branch precedes the
  `clearSelection()` branch, and that `case "d":`, `case "r":` and `case "f":` all call
  the shared guard before acting. A test that merely greps for the guard's name is not
  enough: assert the call order inside each case block.
- `internal/web/shortcuts.go`: the `Esc` row (`:45`) documents the full ladder, and a
  new row documents that destructive keys are refused while a dialog or composer is
  open. `TestHelpDocumentsKeyboardShortcuts` (`internal/server/help_internal_test.go:16`)
  must pass unchanged and the help page must render both texts.
- `TestKeyboardScriptBindsShortcuts` passes unchanged (no key removed).
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`static/keyboard.js`, `internal/web/shortcuts.go`, `internal/server/assets_test.go`,
possibly `templates/partials/compose.html` or `templates/base.html` if the
composer-open state needs a marker `<body>` does not already carry.

## Implementation

- `static/keyboard.js`: new `closeMessage()` helper activates `#message-view
  .message-back` (the message view's own server-rendered Back control — no new
  endpoint, no fetch), and the `case "Escape"` ladder is now help dialog → open
  message → selection → browser default. New `destructiveRefused()` guard
  (`document.querySelector("dialog[open]")` or `document.getElementById("compose")`)
  is consulted by `d`, `r` and `f` before they act; each returns rather than
  breaks, so the key is left unprevented. No template change was needed: the
  composer already sets `id="compose"` on its section, which is the marker.
  Header comment documents the ladder order and the guard rule.
- `internal/web/shortcuts.go`: header comment states both rules; the `Esc` row now
  reads "Escape ladder: close this help, then the open message, then the
  selection"; new row `d / r / f` — "Destructive keys are refused while a dialog
  or the composer is open" (Bulk group, keeping groups contiguous).
- `internal/server/assets_test.go`: helper `keyboardCaseBlock` slices one `case`
  block; new `TestKeyboardScriptEscapeLadderClosesTheOpenMessage` (rung call order
  help < message < selection, plus the rung activates `.message-back` and issues
  no request) and `TestKeyboardScriptRefusesDestructiveKeysWhileOwned` (each of
  `d`/`r`/`f` calls the guard *before* its `activate(...)`, the guard checks the
  dialog and composer markers, and `j`/`k`/`o`/`s`/`x`/`;`//` are not guarded).
  `TestKeyboardScriptBindsShortcuts` and `TestHelpDocumentsKeyboardShortcuts` are
  unchanged and pass.
- Gate: `go build ./... && go vet ./... && go test ./...` all green (Postgres on
  `127.0.0.1:55432` had to be started for `tests/integration`). Both new tests were
  mutation-checked: removing the `r` guard, and swapping the message/selection
  rungs, each turn them red.
- Left alone deliberately: `docs/adr/0017-v1.5-interaction-model.md:187-188` still
  quotes the old `Esc` wording ("Close this help, or clear the selection"); it is
  outside this ticket's edit boundary and is a historical record.
