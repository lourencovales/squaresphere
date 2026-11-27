# 05: Toast-with-undo for trash, spam and move

**Status:** resolved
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

## Comments

Re-derived against the render before implementing (engineering-lessons §1).

- **`actions.go:98`/`:135` check out**: `:98` renders the confirm view, `:135`
  calls `DeleteMessage`, whose contract at `:19-21` is mark-`\Deleted`-and-expunge.
  Delete therefore stays exactly as it is; making it undoable means *deferring*
  the expunge, which changes delete's contract and is a separate decision this
  ticket does not take.
- **There are no trash or spam handlers.** `trash`/`spam`/`junk` appear only in
  `internal/imap`'s special-use folder classification and its tests — no route, no
  control, no shortcut. Trash and spam are *destinations of the move control*, so
  the reversible actions that exist are `handleMailBulkMove` (POST
  /mail/bulk/move, any destination) and `handleMailAttention` (POST
  /mail/attention, Reply Later / Set Aside). Ticket 05 hooks those two; adding
  trash/spam actions of their own would be new UI, not an undo.
- **Granularity: one entry per request, not per message.** A move is one UID
  MOVE for the whole selection (D10), so its inverse is one UID MOVE back; N
  entries would offer N undos of one command. The toast names the batch:
  "Moved 3 messages to Trash."
- **The inverse's resolution rule** (the ticket's main risk, stated before
  implementing): a move records *what identifies the moved messages in the
  destination*. When the server reports `COPYUID` (UIDPLUS), those destination
  UIDs are the identity and the inverse is one UID MOVE addressed to them.
  Otherwise the move captures the messages' `Message-ID` headers from the source
  before the MOVE, and the inverse finds them with one `UID SEARCH HEADER
  Message-ID` in the destination (OR-ed across the set) and then sends the same
  UID MOVE; that path is logged at `debug`. A move that captured neither identity
  is not undoable and offers no toast, so nothing promises an undo that cannot
  run. The copy-without-UIDPLUS case costs one extra round trip per move on those
  servers only.
- **Ownership.** The stack is process-wide, so entries carry the account that
  pushed them and `Take` refuses another account's id — an entry's command runs
  with the pushed account's credentials, so a leaked id must not act as a
  stranger. Unknown, expired, already-claimed and foreign ids are one answer
  (`undo.ErrNotFound`, rendered as the 404 error partial), which is also why an
  expiration tells nothing about whether an id existed.

- **A non-htmx response duplicates the `#toast` id, harmlessly** (review P2).
  `Renderer.Render` wraps a fragment in `base.html` for a request without
  `HX-Request`, so a full-page render of `message-list-toast` puts the
  `toast-oob` `<div id="toast">` inside `#main` while `base.html`'s empty region
  outside `#main` still carries the same id. The toast's message is visible and
  its undo works either way: the undo is a real form post, so it needs neither
  htmx nor the out-of-band swap, and the duplicate id only means a script
  querying `#toast` finds the first one. This is the pre-existing pattern
  `folder-list-oob` already has in `message-list` and `realtime`, not a new
  defect the toast introduces; the htmx path — every path these actions are
  reached by — has the region outside the targets and no duplicate.

## Implementation

- **New `internal/undo`**: `Stack` bounded by `DefaultMaxSize = 50` /
  `DefaultTimeout = 30s`, entries carrying id (`crypto/rand.Text`), owner,
  description, creation time and `Undo(ctx) error`; expiry pruned on every access
  (no timer). `undo_test.go`: capacity eviction, expiry at the boundary
  (timeout−1ns alive, exactly timeout gone), expired `Take` never runs its
  command, `Take` twice refuses, foreign owner refuses, distinct ids, concurrent
  push/take (green under `-race`).
- **`internal/imap/move.go`**: `MoveConn` gains `SupportsUIDPlus`, `MessageIDs`,
  `SearchMessageIDs`, and `Move` now returns the COPYUID destination UIDs while
  `MoveResult` carries `DestUIDs` and `MessageIDs`. New `Mover.MoveBack` is the
  inverse (UIDs when known, else Message-ID resolution, logged at debug). New
  tests: `TestMoverRecordsCopyUIDsAndSkipsTheHeaderFetch`,
  `TestMoverCapturesMessageIDsWithoutUIDPLUS`,
  `TestMoverMovesWithoutAnUndoWhenTheHeaderFetchFails`,
  `TestMoveBackMovesTheRecordedDestinationUIDs`,
  `TestMoveBackResolvesByMessageIDInTheDestination`,
  `TestMoveBackRefusesWithoutAnIdentity`,
  `TestMoveBackRefusesWhenTheMessagesAreGone`, plus wire tests
  `TestConnMoveReturnsTheCopyUIDs`, `TestConnMessageIDsFetchesOneHeaderField`,
  `TestConnSearchMessageIDsSendsAnOrTree` (the fake server gained a COPYUID
  answer and UID SEARCH/FETCH handling).
- **`internal/server`**: new `undo.go` (`UndoMover` seam, `UndoMove`, `ToastView`,
  `pushUndoMove`, `handleMailUndo`, the 404-expired and failed-undo notices), the
  route `POST /undo/{id}`, and the toast wired into both move handlers
  (`internal/server/attention.go`, `bulk.go`, with `CachedMessageStore.MoveBack`
  as the production adapter). A completed move now announces itself with the
  toast instead of a status line; with no undo seam, or no recorded identity, the
  status line stays.
- **Templates**: `templates/partials/toast.html` (`toast`, `toast-oob`,
  `message-list-toast`), the `#toast` region in `templates/base.html` (outside
  `#main` and every htmx target, `role="status"` `aria-live="polite"`), and
  `toast-oob` appended to the attention response. The undo button is a real form
  post with the CSRF token, not a JS callback.
- **`static/app.css`**: a `surface: toast` section — no `position`, no `z-index`
  (the sheet still declares the four the stacking test pins), no `transition`, no
  `@keyframes`. **`static/toast.js`**: the 30 s dismissal, a timer kept out of
  `static/ui.js` on purpose (that file's test forbids timers); `ui.js` skips
  `#toast` when mirroring status text so the sentence is not announced twice.
- **Server tests**: `undo_internal_test.go` (move response carries the toast OOB
  fragment with its undo form post; the undo moves the messages back and
  re-renders the list with the region emptied; the Message-ID path reaches the
  mover; an unclaimable id — unknown, replayed, foreign — renders the error
  partial and never calls the mover; bad CSRF; a failed inverse is reported and
  the entry is spent; the attention move carries the toast; no undo seam, no
  toast; the route is POST-only and sends an anonymous request to login) and
  `undo_css_test.go` (the toast rules, the empty-region rule, the base region's
  place outside `#main`, and `toast.js`'s timeout equal to
  `undo.DefaultTimeout`).
- **Gate**: `go build ./...` (exit 0), `go vet ./...` (exit 0), `go test ./...`
  (exit 0, Postgres-backed packages included), `go test -race ./internal/undo/`
  (exit 0).

## Post-review

**The visual pass found a defect every automated test was blind to: the undo
mover was never wired in production.**

`internal/server` builds the toast only when both the undo stack and the mover
seam are set (`pushUndoMove`, `undo.go:114`). The stack is created by
`server.New`; the mover comes only from `server.WithUndoMover`, whose callers
were `undo_internal_test.go` and nothing else. `cmd/webmail/main.go` wired every
other seam (`WithBulkActions(messages)`, `WithMessageActions`, `WithMoveProbe`,
…) and not that one, so in the running app `pushUndoMove` returned nil, `#toast`
was never populated, every move fell back to the status line, and `POST
/undo/{id}` could only ever answer "That action can no longer be undone."

Why review missed it: the reviewer's surface was the diff and the handler tests,
and those tests pass `WithUndoMover` themselves — a server constructed *with* the
seam is exactly the case the ticket's acceptance criteria described. The gap is
between the options the tests apply and the options production applies, which no
test in the package could see; the smoke gate's `ESCAPE-DELETE-UNDO` rung, which
drives the real server, saw it on the first run (`.scratch/aerion-lessons/visual-pass.md`
§3, finding F1).

Fix (this pass):

- `cmd/webmail/main.go` passes `server.WithUndoMover(messages)` beside
  `server.WithBulkActions(messages)` — the same cached store performs the move and
  its inverse, as `var _ UndoMover = (*CachedMessageStore)(nil)` already promised.
- `cmd/webmail/wiring_test.go`'s `TestServerConstructionWiresUndoMover` reads the
  entrypoint's `server.New` call out of the source and fails if `WithUndoMover` is
  not among its options. Building main's server in a test is not possible (main
  opens the configured storage backend and listens), and the package's other test
  seam is a helper function; the option list is the surface that was wrong, so it
  is the surface the test pins. Verified both ways: with the option removed the
  test fails naming the options it did see, with it present it passes.
- The `ESCAPE-DELETE-UNDO` check's restoration assertion was rewritten in the
  same pass: a message re-entering a folder gets a fresh UID, so the restored row
  can never be matched by the UID the move took away. The check now reads the
  undo's own response (emptied toast, the list's "Moved back to …" notice, no
  error notice) and the folder total, and the run is idempotent — INBOX and Trash
  counts are unchanged across repeated runs.

Re-verified: `go build ./... && go vet ./... && go test ./internal/server/
./cmd/webmail/ -count=1` green, and the smoke gate 21 PASS / 3 SKIP / 0 FAIL
(exit 0) with `ESCAPE-DELETE-UNDO` PASS.

Lesson for the next ticket with a server seam: a new `server.With…` option needs a
wiring test at the entrypoint, or the handler tests will keep proving the seam
works while production never supplies it.
