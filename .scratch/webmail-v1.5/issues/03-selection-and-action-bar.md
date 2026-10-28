# 03: selection, action bar, and batch flag/delete

**Type:** task
**Status:** ready-for-agent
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
    `flagged=0|1`.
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
  - maintain a `Set` of selected UIDs;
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
