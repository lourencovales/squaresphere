# 02: Action-target precedence contract

**Status:** resolved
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

## Comments

**The ticket's three states are not three DOM states in this app.** `templates/partials/mail.html`
renders `#mail-pane` as *either* the list *or* the message (`{{if .Pane}}{{.Pane}}{{else}}list{{end}}`),
and the two candidates live on opposite sides of that switch: the checked rows and the action bar in
`templates/partials/message-list.html` / `bulk-actions.html`, every `[data-shortcut-action]` control in
`templates/partials/message.html`. So "checked + focused + open" and "focused + open" cannot be
rendered — the hierarchy is borrowed from a split-pane app. Per `docs/agents/engineering-lessons.md`
lesson 1 the rule was re-derived against the render before it was written: rule (1) and rule (3) are
enforced in `static/keyboard.js`'s `actionTarget`, and `TestShortcutTargetsKeepTheThreeCandidatesApart`
holds the architecture that makes the order decidable, so a future split pane turns the test red
rather than silently dating the contract.

**Rule (2) — "no checked rows ⇒ the focused row" — has no control to act through.** The list renders no
per-row action control; the action bar's controls post the *checked* set, so a focused row with nothing
checked has nothing to click. It is therefore written in `internal/web/shortcuts.go` as a rule and
named there as not wired, rather than left as prose the code contradicts. Candidate follow-up work (per
row controls in the list partials, plus a flag-vs-unflag decision, since the bar offers two explicit
buttons where a key has one toggle): recorded here for the parent to ticket, not built here.

**`s` and `f` deliberately have no set-side target.** The bar offers *Flag* and *Unflag* as two explicit
buttons, so one toggle key cannot choose for a mixed set, and forward takes one message. They are absent
from `BULK_CONTROL`, which means a checked set makes them announce themselves (`webmail:shortcut`)
instead of falling back to the message that happens to be open — rule (3) forbids that substitution.

**`static/selection.js` needed no change.** Its `sync()` already writes the set into the checkboxes, and
those boxes are the form's `uid` fields, so the boxes *are* the resolver's source of truth.

**One behaviour change beyond the wording.** `d` on a list with checked rows now opens the bar's own
delete confirmation for exactly that set (before, the key announced itself, because the only delete
control lives in the message view). `l`/`a`'s resolution order flipped in code from "the opened
message, otherwise the selection" to the contract's order; that is behaviour-neutral today only because
the two surfaces never coexist, and it removes the disagreement this ticket names.

## Implementation

- `internal/web/shortcuts.go`: the precedence rule as rule (3) of the header comment, beside the
  table, with the enforced/not-wired split stated; the `d`/`l`/`a` rows now read "the checked
  messages, else the opened message".
- `templates/partials/keyboard-shortcuts.html`: a one-paragraph "Which message does a key act on?"
  note above the table, so `/help` and the mail page's help dialog carry it (same style as ticket 01:
  the rule beside the table it governs). No CSS added — plain prose in the existing panel.
- `static/keyboard.js`: `BULK_CONTROL` names the bar's set controls (delete + the two attention
  submits), `hasCheckedRows()` reads the checked `uid` boxes, and one `actionTarget()` resolves
  checked rows → opened message's control; `activate()`, `moveToAttention()` and therefore `d`, `f`,
  `s`, `l`, `a` all go through it, and the header comment documents the order.
- `internal/server/shortcut_targets_internal_test.go` (new): `TestShortcutTargetsKeepTheThreeCandidatesApart`
  (markup of both surfaces), `TestShortcutActionTargetsFollowTheContract` (table over the five keys ×
  the three renderable states, asserting the UID set the server acts on),
  `TestKeyboardScriptResolvesActionTargetsInContractOrder` (resolver order and single-route cases) and
  `TestHelpRendersTheActionTargetNote` (positive gate on both help surfaces).
- Gate: `go build ./... && go vet ./... && go test ./...` all green (31 packages, exit 0; Postgres on
  127.0.0.1:55432 was already up). Two mutations were checked red: an `actionTarget` without the
  checked-first branch, and a `moveToAttention` that looks its own control up.
