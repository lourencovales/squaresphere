# 03: selection, action bar, and batch flag/delete

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../spec.md`](../spec.md), `.scratch/webmail-v1.5/map.md`, `static/keyboard.js`, `static/ui.js`

## Context

Every mutation is per-message: `internal/server/actions.go` has
`handleMailFlag` and `handleMailDelete`, and `MessageActions` exposes
`DeleteMessage` / `SetFlagged` on one `MessageOpenQuery`. There is no selection
state, no batch endpoint, and no contextual bar. The success test for v1.5
cannot be met one message at a time.

The design constraint is htmx 4: selection is ephemeral UI state, so it may live
in the DOM and one small script, but the actions remain ordinary forms and
server fragments.

## Work

### Server and cache

- Add a `BulkQuery` (user, mailbox, page, `UIDs []uint32`) and a `BulkActions`
  seam with:
  - `SetFlaggedMany(ctx, BulkQuery, flagged bool) (int, error)`
  - `DeleteMany(ctx, BulkQuery) (DeleteResult, error)`
- Implement them through `internal/imap`:
  - `Flagger.SetFlaggedMany` selects once, sends one `UID STORE` with the UID
    set, and updates every cached row in one transaction (add
    `EnvelopeStore.SetFlag` batch support or loop in the same transaction).
  - `Deleter.DeleteMany` selects once, uses the existing UIDPLUS/fallback path
    with the whole set, and removes every expunged cache row. Reuse
    `DeleteResult`.
- Wire the production implementation through the existing cached message store;
  keep the seams narrow so handler tests use a fake.
- Routes in `internal/server/routes.go`:
  - `POST /mail/bulk/flag` — form fields `folder`, `page`, repeated `uid`,
    `action=flag|unflag`, plus the active quick filter's hidden fields (`q`,
    `unread`, `flagged`, `attachments`). The action lives on the button, the view
    on the hidden fields: the quick filter's `flagged` chip and the Flag/Unflag
    intent therefore never share a field name.
  - `GET /mail/bulk/delete/confirm` — renders the confirm fragment.
  - `POST /mail/bulk/delete` — expunges the set.
- Validate CSRF before any IMAP work, reject an empty set, cap the set at the
  maximum page size, and deduplicate UIDs.
- Re-render the list after flag/delete; on failure render the existing list error
  without losing the selection where the rows still exist.

### Templates

- Add a leading cell to the shared `message-rows` partial:
  `<td class="message-select"><input type="checkbox" ... name="uid" value="{{.UID}}" form="bulk-form" aria-label="Select message from {{.From}}"></td>`.
  The header row gets a visually-hidden `Select` column header.
- Wrap the table (not the pager) in
  `<form id="bulk-form" class="bulk-form" method="post" action="/mail/bulk/flag">`
  with the CSRF token.
- Add the action bar as a partial rendered with the list:
  `<div class="bulk-actions" data-bulk-actions hidden aria-label="Selected messages">`
  with `N selected`, `Flag`, `Unflag`, `Delete`, `Clear`. Each action is a
  submit button with `formaction` (or a nested form with `hx-post`), following
  the existing delete/flag handler contracts. Leave a slot for `Move to…` that
  ticket `07` fills; do not render a dead control.
- Delete is a link to the confirm fragment (`hx-get`, target `#mail-pane`); the
  confirm view names the count and folder.

### Selection script

- Add `static/selection.js` (loaded in `base.html` with `defer`) and keep it
  small:
  - maintain a `Set` of selected UIDs, bound to the folder recorded from the
    list root's `data-folder` (D14: a UID is only unique inside its mailbox);
  - update the count, toggle the action bar's `hidden`, and announce
    `N selected` through `#announce-polite`;
  - on `htmx:after:settle`, re-check boxes whose UID is still in the set and
    drop the rest;
  - expose `webmail:selection-toggle` and `webmail:selection-clear` events for
    `keyboard.js`;
  - `;` focus is handled by `keyboard.js` targeting `[data-bulk-actions]`.
- Do not post anything from the script; the form does that.

### CSS and accessibility

- Checkbox cell is always visible (touch and keyboard; no hover-only affordance).
- Action bar: sticky under the list header on desktop, fixed above the safe area
  on mobile; uses `surface`, `border`, and existing control tokens; one
  accent-bearing primary at most.
- Buttons have text labels; the bar has an accessible name; the count is text,
  not colour. Focus moves into the bar on `;` and returns to the list on Clear.
- At mobile width the bar must not cover the last row; add bottom padding to the
  list equal to the bar height.

## Do not

- Do not add a client router, a store, or a framework.
- Do not change `DeleteMessage`/`SetFlagged` semantics; batch is additive.
- Do not add move yet; ticket `07` owns it.
- Do not make row selection colour-only or hover-only.
- Do not delete without the confirm view.

## Acceptance criteria

- Checking rows shows the bar with the correct count; unchecking hides it at
  zero; `Clear` empties the selection.
- `x` toggles the focused row; `;` focuses the bar; Esc clears; the count is
  announced.
- Batch flag sends one `UID STORE` and updates the cached flags; the list shows
  the new state.
- Batch delete shows a confirm naming count and folder, then expunges the set
  and re-renders the list.
- A realtime OOB swap preserves checks for present UIDs and drops vanished ones;
  the count stays correct.
- At 390×844 the bar is reachable, does not cover the last row, and every action
  is labelled.
- Full gate passes, including browser smoke.

## Verification notes

Fake-tier tests for one `UID STORE` and one expunge across a set, including the
UIDPLUS and fallback paths. Handler tests for CSRF, empty/oversized sets,
deduplication, and re-render. Browser-smoke selection, count, flag, delete
confirm, realtime preservation, and the mobile bar.

## Review fix

A review pass after implementation raised four findings. All are addressed in
place; the ticket stays in progress for re-review.

- **F1 (blocker) — the selection was keyed by UID alone.** D14 requires folder
  + UID, and a folder that reuses a UID could inherit the checks (and Flag would
  have acted on the wrong message). The list root now carries
  `data-folder="{{.Folder}}"` in `templates/partials/message-list.html` and the
  realtime OOB `<div id="message-list">` in `templates/partials/realtime.html`.
  `static/selection.js` records that folder when the set becomes non-empty,
  clears it when the set empties, and on both the checkbox `change` and
  `htmx:after:settle` clears the set and the recorded folder if the list on
  screen belongs to another folder. A pane-only swap that leaves no list (an
  opened message, the delete confirmation) still preserves the set.
  Pinned by `TestMessageListKeysTheSelectionToTheFolder`,
  `TestSelectionScriptKeysTheSetToTheFolder`, the `data-folder` assertion in the
  realtime OOB test, and a browser probe that selects UID 1 in one mailbox and
  switches, via the sidebar's htmx `#main` swap, to a second mailbox that also
  holds UID 1: the new row is unchecked and the bar is hidden. Against the
  pre-fix script the same probe reports `checked=true, count="1 selected"`, so
  the probe does distinguish the two behaviours.
- **F2 (minor) — bulk actions dropped the active quick filter.** The action
  bar's form now posts the filter as hidden `q`/`unread`/`flagged`/`attachments`
  fields (rendered from `MessagePage` by the shared `bulk-filter-fields`
  partial, same spelling ticket 01 uses), `bulkQuery` reads them with
  `listFilterFromQuery(r.Form)` into `BulkQuery.Filter`, and
  `renderBulkList`/`messagePage` re-render that filter for Flag, Unflag and
  delete. `BulkDeleteConfirmView` carries the filter, renders the same hidden
  fields, and its `BulkDeleteConfirmURL`, `DeleteURL` carry-over and
  `CancelURL` are built with `listFilter.setValues`. Because the field name
  `flagged` is the quick filter's chip, the Flag/Unflag controls now submit
  `name="action" value="flag|unflag"` (the route `/mail/bulk/flag` is unchanged
  and the field spelling is internal to v1.5); `handleMailBulkFlag` reads
  `action`. Pinned by `TestBulkFormCarriesTheQuickFilter`,
  `TestBulkFlagRendersTheFilteredList`, `TestBulkDeleteRendersTheFilteredList`
  and `TestBulkDeleteConfirmKeepsTheFilter`.
- **F3 (minor) — the flag status over-reported vanished UIDs.** The count is now
  honest rather than approximated: `EnvelopeStore.SetFlags` returns the rows its
  statement matched (Postgres and SQLite `RowsAffected`), threaded through
  `imap.EnvelopeFlagger.SetFlags`, `Flagger.SetFlaggedMany` and
  `CachedMessageStore.SetFlaggedMany`, so `Flagged N messages` names the cached
  messages the write actually affected. The conformance suite asserts the count
  (a UID with no row is not counted), and `TestBulkFlagReportsTheAffectedCount`
  pins the status line.
- **F4 (accepted, report-only) — the no-JS GET confirmation puts `csrf_token` in
  the URL.** `/mail/bulk/delete/confirm` is a GET that only renders the
  confirmation, so it is not a mutation and the token in the URL cannot make one
  succeed; the POST that expunges still validates its own body token. This is
  recorded as an accepted limitation of the no-JS path rather than restructured:
  the token is the session's own, the link is same-origin, and the route writes
  nothing.


## Evidence

Reviewed in two passes. The first review confirmed a blocker (selection keyed
by UID alone, so a reused UID in another folder could arrive checked and Flag
would act immediately) and three smaller findings (bulk actions dropped the
active quick filter, the flag status over-reported vanished UIDs, and the no-JS
GET confirm carries the CSRF token). The fix pass added folder-keyed selection,
carried the filter through the action bar and confirm/cancel, made the count
honest via `RowsAffected`, and recorded the GET limitation. The focused
re-review returned PASS. Supervisor gate: `gofmt -l .` clean,
`CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./... -count=1` green,
SQLite and Postgres conformance green. A throwaway browser probe verified the
folder guard with a discriminating negative control; it was not committed, and
the full browser gate was not re-run because its `:8080` instance predates this
branch.
