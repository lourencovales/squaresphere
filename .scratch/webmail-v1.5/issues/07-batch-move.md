# 07: batch move UI and destination picker

**Type:** task
**Status:** resolved
**Blocked by:** 03, 06
**Read first:** [`../spec.md`](../spec.md), `templates/partials/message-list.html`, `internal/server/actions.go`, `internal/server/folders.go`

## Context

Ticket `03` adds selection and a batch flag/delete bar; ticket `06` adds the
`MOVE` client and `MoveAvailable`. The bar has no move control yet, and there is
no endpoint that accepts a UID set plus a destination.

## Work

- In the action bar, when `MoveAvailable` is true, render:
  - `<label for="bulk-move-dest">Move to</label>`
  - a native `<select id="bulk-move-dest" name="dest">` of folders from the same
    tree the sidebar uses, indented to show nesting, excluding the current
    folder; no client-side search;
  - a `Move` submit button.
  When `MoveAvailable` is false, render nothing and keep the rest of the bar
  unchanged.
- Add `POST /mail/bulk/move` (CSRF, repeated `uid`, `folder`, `page`, `dest`).
  The handler validates the destination against the current folder tree, rejects
  the source folder, the empty set, and an oversized set, then calls the `Mover`.
- On success, re-render the list at the same page and announce
  `Moved N to X` through the polite region (use the existing `.saved` /
  `role="status"` convention). On `ErrMoveUnsupported`, render the list error and
  hide the control; on any other error, keep the selection and report it.
- The list re-render replaces the rows; the selection script drops the moved
  UIDs because they are absent. Do not post a second "clear selection" request.
- CSS: the select and button share the action bar; at phone width the select
  takes the full bar width and the button sits beneath or beside it without
  overflow. Use the existing control tokens.
- Keep the native select keyboard-operable; no custom listbox.

## Do not

- Do not add a searchable dialog or recent-folders state (D25).
- Do not move to a folder that is not in the current tree.
- Do not add a COPY fallback; ticket `06` owns `ErrMoveUnsupported`.
- Do not confirm batch move; only delete confirms (D19).
- Do not lose the current quick filter/URL state after the move; preserve the
  query parameters when re-rendering.

## Acceptance criteria

- With `MOVE`, selecting rows and choosing a destination moves them in one
  command; the rows disappear; the status names the count and destination.
- The destination select lists the folder tree with indentation, omits the
  current folder, and is keyboard-operable.
- Without `MOVE`, the control is absent and the rest of the bar works.
- An invalid destination or empty selection is rejected with a clear message and
  no IMAP command.
- The quick filter, page, and chip state survive the re-render.
- At 390×844 the select and button fit without horizontal overflow.
- Full gate passes; browser-smoke the move and the unavailable state.

## Verification notes

Handler tests for CSRF, destination validation, empty/oversized sets, and the
re-render state. Fake-tier test for one batch move through the endpoint. Render
tests for the indented select and the hidden state. Browser-smoke move on desktop
and mobile.


## Evidence

Reviewed once, verdict PASS with minor notes. The reviewer confirmed one
`UID MOVE`, no COPY fallback, destination validation against the current tree
before any command, filter/page/selection preservation, D11's hidden control on
unsupported, and the result+warning rendering when the destination index cannot
be invalidated. Two follow-up notes were recorded rather than fixed: a full
`/mail` render performs a second folder LIST for the destination select (the
ticket's AC only forbids one when MOVE is unavailable), and the shared 5rem
mobile reserve over-reserves on a server without MOVE. The test gap — proving
the destination LIST is skipped when MOVE is unavailable — was closed by adding
a call counter to the fake folder source and asserting zero calls. Supervisor
gate: `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./... -count=1` green, both conformance backends and the real-Dovecot
`TestMove` green, and the browser probe moved a set with exactly one POST.
