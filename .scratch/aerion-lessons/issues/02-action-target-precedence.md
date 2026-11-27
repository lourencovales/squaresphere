# 02: Action-target precedence contract

**Status:** open
**Type:** task
**Blocked by:** (none)

A mail action (`d`, `f`, `s`, `l`, `a`, move, delete) can have three candidate targets
in our app and nothing states which one wins:

1. the **checked** rows (`static/selection.js`, `templates/partials/bulk-actions.html`);
2. the **keyboard-focused** row (`.selected` in the list, `static/keyboard.js:49-70`);
3. the **viewed** message, which is a different thing from either.

Aerion writes the rule down: actions apply to (1) checked messages, else (2) the
keyboard-focused row; the *viewed* conversation is deliberately independent — "you can
navigate to and delete a different message without opening it first"
(`docs/KEYBOARD_SHORTCUTS.md` → "Message Actions Hierarchy", verified at
`../../aerion-ui-verification.md` §B3; code `App.svelte:1052-1075`, `:1447-1470`).
Our implementation is already close — `l`/`a` act on "the selected messages, or the
opened message" (`internal/web/shortcuts.go:40-41`), `d` acts on the opened message
(`:39`) — but the precedence is scattered across three partials and one JS function,
and nothing in the tree or the tests says what happens when a row is checked *and* a
different message is open.

The ticket writes the contract, then makes the code and the tests match it.

## Acceptance

- The precedence rule is written in `internal/web/shortcuts.go`'s header comment beside
  the table it governs, in three numbered rules, and rendered in the help surface
  (`templates/partials/keyboard-shortcuts.html`) as a short "which message does a key
  act on" note. Ticket 01 documents the Escape ladder in the same place; keep the two
  notes in the same style.
- Behaviour implemented and tested against the current selection code:
  - checked rows exist ⇒ the action targets **exactly** the checked rows, even when one
    of them is not the focused row and the open message is a third one;
  - no checked rows ⇒ the action targets the **focused** row;
  - the **viewed** message is never implicitly added to or substituted for either.
- New table-driven test over `static/selection.js`'s state plus the server's action
  handlers: for each of `d`, `f`, `s`, `l`, `a`, assert the target set for the three
  states (checked + focused + open, focused + open only, open only). Server-side, the
  bulk handler already takes an explicit id list — the test asserts the JS produces the
  right list, by reading the request the shortcut's form post would issue (the existing
  `internal/server/actions_internal_test.go` harness is the seam).
- Where the current behaviour disagrees with the written rule, the disagreement is
  either fixed or recorded in `## Comments` with the reason it stays: this ticket may not
  leave a rule in prose that the code contradicts without saying so.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/web/shortcuts.go`, `templates/partials/keyboard-shortcuts.html`,
`static/selection.js`, `static/keyboard.js`, `internal/server/actions_internal_test.go`
or a new `internal/server/shortcut_targets_internal_test.go`.
