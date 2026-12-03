# 04: The mail list route is the mailbox page

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 03
**Blocks:** 08; unblocked 04b (the contacts list route)
**Scope doc:** `.scratch/recon/one-composition-scope.md` §2.2 #1 and §3.3. Recon
artefacts are not committed.

## Problem, in the reader's terms

`GET /mail/messages` — the address the quick filter and the pager actually ask
for — answered with a bare `#message-list`. Typed into the address bar, reloaded,
or restored from history, it gave the reader a list with no app bar, no folder
tree, no page around it. It was the shape a fragment is, served as a page.

## What landed

Commit **`c8bf5ab`** (`mail: the list route is the mailbox page`).

- `internal/server/messages.go` — `GET /mail/messages` builds the mailbox shell
  and hands `Renderer.RenderPage` the rendered list fragment, so the list arrives
  inside `#mail-pane` of the one mailbox document on every entry path: quick
  filter, pager, typed URL, reload, history restore. `RenderPage` is the seam
  ticket 03 added.
- The measured swap contract (ticket 02) is on every site that swaps the list:
  `hx-select="#message-list" hx-target="#message-list" hx-swap="outerHTML"` on the
  quick filter, the bulk flag form, both pager links, the bulk move, two attention
  submits and the toast undo. All stay narrow on `#message-list`.
- `internal/server/composition_internal_test.go` — the row conforms; its region is
  `#message-list` `outerHTML`, and `oneComposition` now models a converted
  surface's swap by parsing the document answer and selecting the region, the way
  `hx-select` does. Divergent rows 12 → 11.
- `internal/server/testdata/golden/mail-messages.html` (new): a plain-GET golden.
  The `mail` golden changes only by the quick filter's `hx-select` attribute.

## Acceptance, as checkable statements

- A plain GET of `/mail/messages?…` renders the same composition as `/mail` with
  that filter: one app bar, one `main#main`, one `#folder-list`, one `#mail-pane`,
  no duplicate ids.
- The swap is answered with the document and lands on `#message-list` alone.
- `refine=1` still replaces the history entry with the mail page and never reaches
  the address bar (`history_urls_internal_test.go` untouched and green).
- `compositionSurfaces` has no divergence record for `/mail/messages`.

## Note on the "widening destroys the caret" claim

This commit's body says widening a swap to `#main` "destroys the caret in the
field that started it". That claim came from ticket 02's probe and was
**withdrawn** at `163c459` (`docs: stop claiming a widened swap always loses the
caret`): a widened compose autosave kept value, focus and caret. The narrow swap
is still right, on the ground that survives in every observed case — a widened
swap places a whole document into a region and duplicates `main`, the bar, the
footer and every id in them. Read the commit body with that correction.

## Deferred

- Divergence is still 11 rows: tickets 05-08 own the rest.
- No geometry re-baseline here; `/mail/messages`' own metrics move later, with
  ticket 06's and 07's (see `06-search-is-the-mailbox-page.md`).

## Files touched

`internal/server/messages.go`, `internal/server/composition_internal_test.go`,
`templates/partials/mail.html`, `templates/partials/message-list.html`,
`internal/server/testdata/golden/mail-messages.html` (new),
`internal/server/testdata/golden/mail.html`.
