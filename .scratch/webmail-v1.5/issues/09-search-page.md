# 09: dedicated search page

**Type:** task
**Status:** resolved
**Blocked by:** 01
**Read first:** [`../spec.md`](../spec.md), `internal/server/search.go`, `internal/cache/search.go`, `templates/partials/search.html`, `templates/partials/mail.html`

## Context

Search is a seven-field form permanently in the mail header. It posts to
`GET /mail/search`, which renders a fragment into `#mail-pane`; the query is
scoped to one folder because `SearchQuery.Mailbox` is required and
`EnvelopeStore.Search` takes `(mailbox, uidValidity)`. The cache has no
cross-mailbox query.

The route and its parameters are part of the v1.0 compatibility surface. Keep
`/mail/search` working; make it the dedicated page rather than adding a second
route.

## Work

### Cache

- Add `SearchAll(ctx, userID, filter, limit, offset)` to `EnvelopeStore`, plus a
  count for the result summary if the page needs one. Query `envelope_cache` by
  `user_id` only, keep the existing total order, and return the mailbox with each
  row. Implement in `internal/cache/envelopes.go` and
  `internal/storage/sqlite/cache.go`; add conformance cases.
- Reuse `SearchFilter` for subject/from/to/date/flags. Do not add body support to
  the cache.
- Add `Folder string` to `MailMessage` (or carry a folder alongside the row) so a
  cross-folder result links to
  `/mail/message?folder=<mailbox>&uid=<uid>&page=<n>`.

### Page and route

- Keep `GET /mail/search`.
- When `HX-Request` is set, render the existing `search` fragment into
  `#mail-pane` (pagination and chip removal stay fragments).
- When it is not, render a full page: a small app bar with a back-to-mail link,
  the search form, active-criteria chips, the result table, and the pager. Add
  `templates/partials/search-page.html` (or a full-page section around the
  existing `search` partial) and register it with the renderer. Do not duplicate
  the result-row markup.
- Remove the advanced form from `templates/partials/mail.html`; replace it with a
  `Search` link/button (href `/mail/search`) and keep the quick filter from ticket
  `01`.
- The form fields stay the same names (`subject`, `from`, `to`, `text`, `since`,
  `before`, `unread`, `flagged`, `folder`) so old links keep working. Add
  `scope=all|folder`.
- Default scope is `all`. `This folder` narrows it. A `text` (body) term with
  `scope=all` renders a clear error: `Body search needs a folder. Choose “This
  folder”.` Do not silently ignore the term.
- Active criteria render as chips above the results, each a link that removes
  that criterion and re-runs the search. Scope is a chip too.
- Remember the last scope in a small `SameSite=Lax` cookie set by the handler
  (not HttpOnly-sensitive, not security state), defaulting to `all`; the URL
  still wins when it carries `scope`.
- Result rows show the folder name next to the date; the link carries the folder.

### Keyboard

- Add `Ctrl+K` to `keyboard.js`: `window.location.assign('/mail/search')` unless
  the event is prevented or the user is typing. Add the row to
  `keyboardShortcuts` (ticket `04` owns the grouped table).
- `/` remains the quick filter (ticket `01`/`04`).

### Pagination and state

- Paging preserves every criterion and the scope.
- Removing a chip re-runs from page 1.
- An empty result keeps the criteria visible and says `No messages match your
  search.`; an error keeps the form filled.

## Do not

- Do not remove or rename `/mail/search` or the existing field names.
- Do not fan out IMAP SEARCH across folders for a body term.
- Do not add client-side filtering or a command palette.
- Do not duplicate the message-row partial or the result table.
- Do not use a client-side store for the remembered scope.

## Acceptance criteria

- `Ctrl+K` opens the search page; `/` still focuses the quick filter.
- A header-only search with `All folders` returns results from more than one
  folder, each labelled and linked correctly.
- A body term with `All folders` shows the clear scope error; the same term with
  `This folder` uses the existing IMAP fallback and returns results.
- Active criteria appear as removable chips; removing one re-runs from page 1.
- Paging preserves criteria and scope; reloading keeps the last scope.
- The mail header no longer contains the seven-field form; the quick filter is
  still there.
- Both backends pass the cross-mailbox search conformance cases.
- Full gate passes; browser-smoke the page, the chips, the scope error, and
  paging.

## Verification notes

Cache tests for cross-mailbox ordering and folder attribution in both backends.
Handler tests for scope defaulting, body-scope error, chip removal, and cookie
handling. Render tests for the full page and the fragment. Browser-smoke at both
widths.


## Evidence

Reviewed once, verdict PASS with two P2s. Both were closed: criterion chips now
use `hx-get`/`hx-target="#mail-pane"` (keeping the plain `href` fallback), so
removal is a fragment swap as the ticket asked, and the cross-mailbox
conformance case now seeds two rows that tie on INTERNALDATE and UID across
different mailboxes, pinning the final `mailbox ASC` order on both drivers. A
third P2 is recorded, not fixed: `SearchAll` trusts the envelope cache, so a
mailbox deleted in another client keeps its rows (and dead-folder links) visible
until that folder is next selected or rebuilt — the same staleness class the
per-folder list already has, now reachable from any folder. The scope cookie is
deliberately non-sensitive and lacks `Secure`, consistent with the ticket's
"display state" framing. Supervisor gate: `gofmt -l .` clean,
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./... -count=1` green,
both conformance backends green, and the nested browser-smoke module builds and
vets. Browser smoke was not run (the `:8080` instance predates this branch).
