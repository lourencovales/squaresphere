# 03: Shortcut coverage test

**Status:** resolved
**Type:** task
**Blocked by:** (none)

Our shortcut contract has two halves that nothing compares:

- **the table** — `internal/web/shortcuts.go:30-46`, a single Go slice rendered into
  `/help` and into the mail page's help dialog. This is a genuine improvement over
  aerion, which has a doc, a shared predicate module and an app-level `switch` with no
  check between them, so ~14 of its bindings live inline in `App.svelte` outside the
  module advertised as the single source of truth (`../../aerion-ui-verification.md`
  §B11; `../../aerion-go-verification.md` §C1);
- **the dispatcher** — `static/keyboard.js:248-307`, a `switch (key)` with cases for
  `j k o Enter r d f s l a x ; / Escape ?`, plus the `Ctrl+K` branch above it
  (`:227-235`).

What exists today is a hand-kept substring list —
`TestKeyboardScriptBindsShortcuts` (`internal/server/assets_test.go:548-580`) greps
`keyboard.js` for `case "j":` and friends — and a help-rendering test that iterates the
table (`TestHelpDocumentsKeyboardShortcuts`, `internal/server/help_internal_test.go:16`).
Neither test notices a key added to one side only: the substring list is edited by hand
next to the case it names, and adding a table row with no `case` renders help that
promises a dead key.

**Note the drift the new test will find immediately.** The table's `Ctrl+K` row
(`shortcuts.go:35`) corresponds to a modifier branch (`keyboard.js:227-235`), not to a
`case` in the switch, and the table writes `o / Enter` and `Esc` where the switch says
`o`, `Enter` and `Escape`. The test therefore needs one explicit, documented
normalisation (a small alias set + one entry for the modifier branch) rather than
string equality — but the normalisation must be *total*: its purpose is that no key can
be handled without a row, or documented without a handler.

## Acceptance

- New `internal/server/shortcut_coverage_internal_test.go` with one test,
  `TestShortcutTableCoversTheDispatcher`:
  - extracts the dispatched key set from `static/keyboard.js` by parsing the
    `switch (key)` cases (not by a hand-written list), plus the `Ctrl+K` branch;
  - extracts the documented key set from `web.KeyboardShortcuts`
    (`internal/web/shortcuts.go:30`), splitting on the table's own separator;
  - applies one documented alias map (`Enter`→`o/Enter`, `Escape`→`Esc`) declared in
    the test with a comment saying why each alias exists;
  - asserts **set equality in both directions**, with two distinct failure messages:
    `handled in keyboard.js but not documented: …` and
    `documented but not handled: …`.
- The test fails if a `case "<key>":` is added without a table row, and if a table row
  is added without a handler. Prove both directions red-then-green by temporarily adding
  a `case "q":` and a table row for `z`, observing each failure, then reverting.
- `TestKeyboardScriptBindsShortcuts` (`assets_test.go:548-580`) is retired or reduced to
  the checks the new test does not cover (DOM markers, event names, `select()` wiring):
  a second hand-kept key list beside the derived one is the same drift in a new place.
  If it is kept, `## Comments` says which assertions survive and why.
- The test reads `keyboard.js` through the assets handler (`get(t, "/static/keyboard.js")`,
  as the existing test does) rather than from disk, so it covers the embedded copy that
  ships.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/server/shortcut_coverage_internal_test.go` (new),
`internal/server/assets_test.go` (retire/reduce the substring list),
`internal/web/shortcuts.go` (comment naming the test as the table's guard).

## Implementation

New `internal/server/shortcut_coverage_internal_test.go` (package `server`, matching the
other `*_internal_test.go` files) with `TestShortcutTableCoversTheDispatcher` and its four
sources-of-truth helpers: `servedKeyboardScript` (reads `keyboard.js` through the handler,
so the compared bytes are the embedded copy), `switchCaseLabels` (locates `switch (key) {`
by its header, reads to the matching brace, and takes the `case "…":` labels),
`modifierBranchKeys` (reads `event.key === "…"` between the keydown listener and the
switch, returning `Ctrl+<key>`) and `documentedKeys` (splits each row on the table's ` / `
separator). Set equality is asserted in both directions with the ticket's two messages,
and the alias map is itself checked: a stale alias whose source key is no longer dispatched,
or whose target is no longer documented, fails.

Red-then-green was proved both ways before the commit: a temporary `case "q":` failed with
`handled in keyboard.js but not documented: q`, a temporary `z` row failed with
`documented but not handled: z`, and both were reverted.

**Drift found: none beyond the spelling the ticket predicted.** Derived sets:
handled `[/ ; ? Ctrl+K Enter Escape a d f j k l o r s x]`, documented
`[/ ; ? Ctrl+K Enter Esc a d f j k l o r s x]`. The only reconciliation needed is the
`Escape` → `Esc` alias; no `keyboard.js` change and no table row was required.

Two points where the test follows the code rather than the ticket's wording, recorded here
rather than improvised:

- The alias map holds one entry (`Escape` → `Esc`), not the two the acceptance names.
  `Enter` needs none: the table files it in the shared `o / Enter` row, and splitting on
  ` / ` already puts `Enter` in the documented set beside `o`, so an `Enter` → `o / Enter`
  alias would have to invent a documented token that does not exist after the split. The
  map's doc comment says this, so the requirement "one documented alias map with a comment
  saying why each entry exists" is met with one live entry plus the reason `Enter` needs
  none.
- The `Ctrl+K` half of the alias concern is handled by derivation rather than aliasing: the
  modifier branch's key is read with its modifier spelled in, so it matches the table's
  `Ctrl+K` row directly.

`TestKeyboardScriptBindsShortcuts` (assets_test.go) is **reduced, not retired**: its fifteen
case-label strings are superseded by the derived coverage test, while its nine DOM/event
markers are kept verbatim — the DOM markers the script reads (`[data-message-row]`, `data-shortcut-action`,
`[data-bulk-actions]`, `data-attention-submit`) and the events/selectors it raises
(`webmail:shortcut`, `webmail:selection-toggle`, `webmail:selection-clear`,
`moveToAttention("reply-later"|"set-aside")`). `select()` wiring is already covered by
`TestKeyboardScriptMovesFocusToTheRowLink` in the same file. `internal/web/shortcuts.go`
gained a paragraph naming this test as the table's guard.

Scoped gate (per the lane brief; the parent runs the full serial suite):
`go build ./... && go vet ./... && go test ./internal/server/ ./internal/web/` — all pass.
