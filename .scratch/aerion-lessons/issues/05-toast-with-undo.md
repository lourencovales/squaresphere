# 05: Toast-with-undo for trash, spam and move

**Status:** open
**Type:** task
**Blocked by:** (none)

Destructive mail actions are one-way today. Delete is expunge-with-confirm
(`internal/server/actions.go:98` renders the confirm view, `:135` calls
`DeleteMessage`, whose contract at `:19-21` is "marks the message \Deleted and expunges
it"); move/trash/spam posts redirect and re-render the list with no reversal path. There
is no toast surface at all — no `toast` in `templates/`, `static/*.js` or
`static/app.css` — and no `internal/undo` package. This is the one "we don't have this"
claim from the draft that survives verification (`../../aerion-go-verification.md` §2,
undo row; `../../aerion-ui-verification.md` §B10).

Aerion's undo is a **toast action**, not a modal: `undo.NewStack(50, 30*time.Second)`
(`app/app.go:732`), a `MoveCommand` pushed per action (`app/actions.go:521-529`),
exposed to the UI (`app/undo.go:18,35,40`) and surfaced as a toast button with
`handleUndo` after trash/spam/move (`viewer/ConversationViewer.svelte:806,822-827,
869-873,961-975`). The stack prunes expired entries on every access
(`internal/undo/undo.go:113-124`), which is why it needs no timer. We borrow the
parameters (50 entries / 30 s) and the toast shape.

**The constraint that shapes this ticket.** An IMAP `EXPUNGE` cannot be undone: once the
current delete handler runs, the message is gone and no stack can bring it back. So the
undoable actions are the **reversible** ones — trash, spam and move, all of which are a
`COPY`+`\Deleted`/expunge pair or a `MOVE` that can be inverted. Delete's confirm step
stays as it is for now; making delete undoable means *deferring* the expunge, which is a
separate decision this ticket does not take.

## Acceptance

- New `internal/undo` package: a `Stack` with `maxSize` and `timeout`, entries carrying
  an id, a description, a creation time and an `Undo(ctx) error`; expired entries pruned
  on every access (no background timer). Defaults `50` entries, `30*time.Second`,
  exposed as named constants. Unit tests: capacity eviction, expiry at the boundary,
  `Undo` of an expired entry fails without running, `Undo` twice fails, concurrent
  access is safe (`go test -race` on the package).
- Trash, spam and move handlers push a command per affected message (bulk included, one
  entry per message or one entry for the batch — decided and documented in
  `## Comments`). The undone operation is the exact inverse move; if the server reports
  `COPYUID`/`UIDPLUS`, the inverse uses it, and where it does not the inverse resolves by
  Message-ID and logs the fallback at `debug`. That resolution rule is the main risk:
  state it in the ticket comments before implementing.
- A toast region in `templates/base.html` (`#toast`, `role="status"`, `aria-live=polite`,
  no `position: fixed` stacking that conflicts with the sheet's four declared `z-index`
  values — `TestAppCSSDocumentsStackingOrder` pins the count) rendered by a new
  `templates/partials/toast.html` and delivered as an htmx OOB swap from the action
  response. The toast carries the undo button as a real form post to a new
  `POST /undo/{id}` route with CSRF, not a JS callback; if `static/keyboard.js` needs to
  reach it, it activates that control like every other shortcut.
- `POST /undo/{id}` is auth-guarded, CSRF-checked, and answers 404-equivalent (the
  standard error partial) for an unknown or expired id. Its response re-renders the
  list and the toast region.
- Tests: a handler test that a move response carries the toast OOB fragment with the undo
  URL; a handler test that `POST /undo/{id}` moves the message back and re-renders; a test
  that an expired id renders the error partial and does **not** call the mover; a CSS test
  for the toast rule in the existing `*_css_test.go` style if the toast needs sheet rules.
- `static/app.css` adds no `transition` and no `@keyframes` (`DESIGN.md:315-318`): the
  toast appears and disappears without motion; the 30 s dismissal is a timer in JS, and
  the *absence* of motion is not a reason to keep it on screen indefinitely.
- Delete's confirm-gated expunge is unchanged, and `## Comments` records that making
  delete undoable needs the deferred-expunge decision.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/undo/` (new package + test), `internal/server/actions.go`,
`internal/server/bulk.go`, `internal/server/routes`/mux wiring, `templates/base.html`,
`templates/partials/toast.html` (new), `static/app.css`,
`internal/server/*_internal_test.go` (new toast/undo tests).
