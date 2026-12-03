# 05: The two delete confirmations are mailbox pages

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 03, 04
**Scope doc:** `.scratch/recon/one-composition-scope.md` §2.2 (the confirm GETs)
and §3.3. Recon artefacts are not committed.

## Problem, in the reader's terms

`GET /mail/message/delete/confirm` and `GET /mail/bulk/delete/confirm` answered
with the confirmation alone. Reached by a click they looked right, because htmx
put them in the pane; opened by a typed URL or a Back/Forward restore they were a
confirmation box with no mailbox, no bar and no way back.

## What landed

Commit **`7d7dc63`** (`mail: the delete confirmations are mailbox pages`).

- `internal/server/actions.go`, `internal/server/bulk.go` — both confirm handlers
  build the shell and hand `Renderer.RenderPage` the rendered confirmation, so the
  confirmation sits in `#mail-pane` of the one mailbox document on every entry
  path. The POST routes are untouched.
- The measured swap contract (ticket 02) is on both sites that request these
  routes: the message view's Delete control and the bulk bar's Delete carry
  `hx-select="#mail-pane" hx-target="#mail-pane" hx-swap="outerHTML"`.
- `internal/server/composition_internal_test.go` — both rows conform (region
  `#mail-pane`, `outerHTML`, swap answered with the document); six divergence
  records deleted. Divergent rows 11 → 9.
- `internal/server/testdata/golden/mail-message-delete-confirm.html` and
  `mail-bulk-delete-confirm.html` (new) — plain-GET goldens. The capture touched
  only those two files, so no existing baseline moved.
- New assertion the table cannot make:
  `TestTheDeleteConfirmsAreMailboxPages` names `.confirm-delete` inside
  `#mail-pane` on the plain GET and on the swap, with exactly one `#mail-pane` on
  both.

## Acceptance, as checkable statements

- Both routes' plain GET carries `header.app-bar`, `.mail-body`, `#mail-pane` and
  `footer.app-footer`, with the confirmation inside the pane and no double
  `#mail-pane`.
- The htmx swap into `#mail-pane` still yields `.confirm-delete` inside the pane.
- No divergence record remains for either route.
- Browser proof: the smoke suite's `ESCAPE-DELETE-UNDO` reports the batch
  confirmation opening as `.bulk-delete-confirm` inside `#mail-pane` with one
  `main#main`; the run was 27 PASS / 1 SKIP and `./geometry -check` 276/276.

## A number that was wrong in the ticket

The ticket's brief said divergent rows would go 11 → 10. That counted one route
where there are two, and the table records per route: the true delta is
11 → 9, which the commit states. Anything that reads "10" is the brief's
arithmetic, not the tree's.

## Deferred

- Nothing outstanding for this ticket's own scope. The document-answered swap
  contract these routes rely on is guarded per site only from `0df7bd6` onwards
  (`swap_select_internal_test.go`), not at the time of this commit.

## Files touched

`internal/server/actions.go`, `internal/server/bulk.go`,
`internal/server/composition_internal_test.go`,
`templates/partials/message.html`, `templates/partials/bulk.html`,
`internal/server/testdata/golden/mail-message-delete-confirm.html` (new),
`internal/server/testdata/golden/mail-bulk-delete-confirm.html` (new).
