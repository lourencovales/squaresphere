# 01: list header and quick filter

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md), `.scratch/webmail-v1.5/map.md`, `DESIGN.md`

## Context

`templates/partials/mail.html` renders a generic `<h1>Webmail</h1>`, a nav row,
and the seven-field search form as a permanent header. The list itself
(`templates/partials/message-list.html`) has no folder name, no count, and no
local filter. `internal/server/messages.go` has `MessagePage` with
`Folder/Messages/Page/...` but no filter state; `internal/cache.EnvelopeStore`
has `List` and `Count` but neither takes a filter.

The external survey's strongest single pattern is Thunderbird's Message List
Header: folder name, message count, quick filter, and display options at the
point of scanning.

## Work

### Cache

- Add a `ListFilter` type to `internal/cache` with:
  - `Text` — matches Subject **or** From display name/address, case-insensitive;
  - `HasFlags` / `NotFlags` — the existing bitmask convention;
  - `HasAttachment` — matches `FlagHasAttachment` (bit 16).
- Add `ListFiltered(ctx, userID, mailbox, uidValidity, filter, limit, offset)` and
  `CountFiltered(ctx, userID, mailbox, uidValidity, filter)` to `EnvelopeStore`.
- Implement both in `internal/cache/envelopes.go` (pgx) and
  `internal/storage/sqlite/cache.go`. Keep the total order
  `internaldate DESC NULLS LAST, uid DESC` so pagination stays stable.
- Add the methods to `internal/storage/conformance` so both backends are held to
  the same contract.
- Reuse the existing `envelope_cache_date_idx`; add no migration for this ticket.

### Server

- Extend `MessageQuery` with `Filter cache.ListFilter` and `Filtering bool`.
- Extend `MessagePage` with the filter state and counts: `Total int`, `Matches
  int`, `Query string`, `Unread/Flagged/Attachments bool`, `Filtering bool`,
  `NoMatches bool`.
- `handleMail` passes the selected folder name and the mailbox index total
  (`Exists`) to `mailPage`. Add `FolderName string` to `mailPage`.
- `messagePage` reads `q`, `unread`, `flagged`, `attachments` from the query,
  applies the filter, resets the page to 1 when filtering, and reports matches.
  `pageURL` must preserve the filter parameters on prev/next.
- A filter that matches nothing renders `No messages match this filter.` with a
  clear link, not the folder-empty state.

### Templates and CSS

- In `mail.html`, replace the `h1` with the folder name; add a
  `<p class="mail-count">` showing `{{.Messages.Total}} messages` and, when
  filtering, `{{.Messages.Matches}} matches`.
- Add the quick-filter form above the list: one labelled search input
  (`name="q"`), three chip-style checkboxes (`unread`, `flagged`, `attachments`),
  and a hidden `folder` input. It uses
  `hx-get="/mail/messages"`, `hx-target="#message-list"`,
  `hx-swap="outerHTML"`, `hx-trigger="input delay:250ms, search, change"`
  (no `changed` modifier — see Review fix),
  and `hx-indicator="#message-list-loading"`. Keep the native `method="get"
  action="/mail/messages"` fallback.
- Keep the existing advanced search form in the header for now (ticket `09`
  removes it). Render the quick filter first and visually primary.
- Chips are `<label><input type="checkbox" ...><span>Unread</span></label>`; no
  JS toggle, no colour-only state. Selected chips use the existing control
  tokens.
- CSS in `static/app.css`, beside the existing mail/list rules: a wrapping header
  row, tabular count, chip row that scrolls horizontally at phone width, and a
  filter-clear link.

## Do not

- Do not remove the advanced search form yet (ticket `09`).
- Do not add a client-side filter or new JavaScript; htmx and a native form do
  the work.
- Do not change the row markup beyond what the header needs; selection is ticket
  `03`.
- Do not change the page-size default or the cache key.

## Acceptance criteria

- `/mail?folder=INBOX` shows the folder name and the folder total, not `Webmail`.
- Typing in the quick filter after a pause swaps only `#message-list`; the count
  shows `N matches`; the page resets to 1; the URL carries `q` and the chips.
- Chips combine with the text (Unread + text means both), and the native form
  works with JavaScript off.
- A no-match filter shows the specific empty state and a clear link; an empty
  folder still shows `No messages in this folder.`
- Prev/next links preserve the filter; changing folders drops it.
- Both Postgres and SQLite pass the same filtered-list conformance cases.
- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...`
  pass.

## Implementation note

The `N messages` / `N matches` count renders as the first child of the swapped
`#message-list` fragment (`<p class="mail-count" id="mail-count" role="status">`),
not in `mail.html` as written above: the quick filter swaps only `#message-list`,
so a count in the toolbar could never update. The folder name and the quick-filter
form stay above the list and are not swapped.

## Verification notes

Unit-test the cache filter in both backends (subject/from OR semantics, flags,
attachment, stable order). Handler-test the URL parsing and the match count.
Render-test the header, chips, and no-match state. Browser-smoke at 1440×900 and
390×844: type, pause, verify the swap, the URL, and the chip row.

## Review fix

The review found the quick filter's trigger was dead scope: htmx 4's `changed`
modifier compares the listening element's own `.value`, and the listening element
here is the `<form>`, which has none — the same trap `compose.html` documents and
`TestComposeFormAutosaveTrigger` pins. The trigger is now
`input delay:250ms, search, change`, and `TestMailPageHeaderRendersTheQuickFilter`
asserts that string and forbids `changed` in the page.

The review also found the Clear link went stale: it was rendered inside the quick
filter's form, which a filter swap never re-renders, so it could not appear or
disappear with the filter. The link now rides in the swapped list fragment, in a
`<div class="mail-count-row">` beside the count (`role="status"` stays on the
count paragraph only). The duplicate link inside the no-match paragraph is gone —
the count row's link is present in that state and is the one way out.


## Evidence

Reviewed in two passes against the working tree. The first review blocked on a
dead htmx trigger (`changed` on a form has no `.value` in htmx 4) and a Clear
link rendered outside the swapped fragment; the fix pass corrected both and added
fragment-level tests. The focused re-review returned PASS. Supervisor gate on the
final tree: `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
`go test ./...` green (Postgres conformance skipped without
`WEBMAIL_POSTGRES_DSN`; SQLite conformance green). Browser smoke was not run —
there is no live IMAP instance in the agent VM; the trigger is validated against
the repo's documented htmx-4 behaviour and pinned by a test, not executed in a
browser.
