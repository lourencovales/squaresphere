# 08: Reply Later and Set Aside folders

**Type:** task
**Status:** resolved
**Blocked by:** 04, 06
**Read first:** [`../spec.md`](../spec.md), `internal/imap/folders.go`, `internal/server/folders.go`, `static/keyboard.js`

## Context

There is no way to say "deal with this later" except leaving a message unread or
flagging it. Unread is attention, not a todo list; flagging is already the star.
HEY's two piles map cleanly onto two folders, which every other IMAP client can
see.

`internal/imap` can list folders but has no CREATE. `MOVE` exists after ticket
`06`; without it, the actions must stay hidden (D11). The folder tree is built in
`internal/server/folders.go`; the keyboard map is in `static/keyboard.js` and
`internal/server/help.go`.

## Work

### Folder creation

- Add an IMAP `Create` path in `internal/imap/folders.go`: a narrow `FolderCreator`
  seam and a `Create(ctx, conn, name)` that sends `CREATE`. Treat "already
  exists" as success by listing first; do not parse server-specific error text.
- Add an `EnsureAttentionFolder(ctx, user, name)` helper in the server/imap
  boundary that:
  1. returns early if the folder is already in the tree;
  2. otherwise calls `Create`;
  3. returns a clear error if creation fails, leaving the message in place.
- Constants for the two names: `Reply Later`, `Set Aside`. Top-level, no
  hierarchy. Do not create them on page load; only on first use.
- Pin them after INBOX in the folder tree when present (rank Inbox, Reply Later,
  Set Aside, then the existing order). Do not reorder other folders.

### UI and shortcuts

- Add `POST /mail/attention` (CSRF) with `folder`, `page`, repeated `uid`, and
  `which=reply-later|set-aside`. The handler ensures the folder, then moves the
  set with the `Mover`, and re-renders the list. If the set is empty, return a
  no-op with an announcement.
- In the message view's action row, render `Reply Later` and `Set Aside` as
  secondary actions when `MoveAvailable`; each is a form posting one UID to the
  attention route. Do not render them when `MOVE` is unavailable.
- In `keyboard.js`, `l` and `a` activate the corresponding control if present.
  If a list selection exists, post the selected set to the attention route
  (batch is allowed; the route takes a set). If no control and no selection,
  dispatch the observable `webmail:shortcut` event.
- Add `l` and `a` to `keyboardShortcuts` (ticket `04` owns the grouped table and
  the dialog; this ticket adds the rows and their handlers).
- The folders appear in the sidebar like any other folder, with the normal unread
  badge. Selecting one shows the ordinary list and message view. No focus page.

## Do not

- Do not create the folders on page load, login, or settings save.
- Do not use IMAP keywords; the cache drops unknown keywords and other clients
  may not preserve them.
- Do not add a focus page or a second compose path.
- Do not show the actions when `MoveAvailable` is false; existing folders remain
  ordinary folders.
- Do not move to a nested name or create a parent hierarchy.

## Acceptance criteria

- First use of `l` on a message creates `Reply Later` if absent and moves the
  message into it; the folder appears in the sidebar with the message and its
  unread state.
- A second use reuses the folder without a CREATE error.
- `a` does the same for `Set Aside`.
- With `MOVE` unavailable, neither the message actions nor the shortcuts are
  offered; if the folders already exist they are still listed and readable.
- A CREATE failure shows an error and leaves the message in its source folder.
- The folder tree pins the two folders after INBOX and does not disturb the rest.
- With a selection, `l`/`a` moves every selected message; with no selection, it
  moves the open message. The rule is tested both ways.
- Full gate passes; browser-smoke first use, reuse, and the unavailable state.

## Verification notes

Fake-tier tests for CREATE, idempotent reuse, and MOVE into the new folder. Handler
tests for the empty set, CSRF, and failure. Render tests for the pinned order and
the hidden actions. Browser-smoke the shortcuts and the sidebar counts.


## Evidence

Reviewed once, verdict PASS with two P2 notes. The reviewer confirmed the
LIST-first CREATE (exact top-level name, no error-text parsing), creation only on
first use, the handler order (CSRF → UIDs → `which` → seam → capability → ensure
→ one UID MOVE), the hidden list submits and message-view forms, the `l`/`a`
precedence, the stable INBOX/Reply Later/Set Aside pin, and the partial-failure
warning path. Two notes were recorded rather than expanded into scope: the
`AttentionActions` comment originally overstated htmx's submitter handling (the
comment now states the URL is deterministic, not why a name would be lost), and
`templates/partials/folder-list.html` still builds `id="folder-{{.Name}}"`, which
becomes invalid HTML for the two new spaced names; nothing consumes those ids
today, so it is a follow-up template cleanup. Supervisor gate: `gofmt -l .`
clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./... -count=1`
green, both conformance backends and the real-Dovecot `TestMove` green. Sidebar
unread badges remain the pre-existing 0 until a STATUS source exists; the
ticket's "unread badge" could not be exercised.
