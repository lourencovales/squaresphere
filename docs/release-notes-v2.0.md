# Release notes — v2.0

**Draft.** These notes are written as the 2.0 line lands and are not final until
the tag exists; the authoritative list of user-visible changes is the `[v2.0]`
section of [`CHANGELOG.md`](../CHANGELOG.md).

**One composition release.** Every surface is a page. No route, parameter,
storage or protocol meaning changes; what changes is that a surface answers one
document on every entry path instead of depending on how the reader arrived, and
that the markup the promise is stated in is now named in the contract and
guarded by a test.

## The short version

In 1.x there was no rule for which of the two was the document, so "what does
`GET /mail/search` return?" had the answer "it depends": a dedicated page on a plain request, the mailbox
pane's content on an htmx swap. Two templates per surface meant a surface
reached by Back could differ from the same surface reached by a click, a
fragment could drift from the page that embedded it, and `docs/compatibility.md`
had to promise the split — in two places.

v2.0 removes the second home. The routes that split —

- `GET /mail/messages`, `GET /mail/search`, `GET /compose` and `GET
  /contacts/list`, plus the compose family (`/compose/reply`,
  `/compose/reply-all`, `/compose/forward`, `/compose/draft`,
  `/compose/draft/resume`, `/compose/draft/discard/confirm`) and the two delete
  confirmations (`GET /mail/message/delete/confirm`, `GET
  /mail/bulk/delete/confirm`), which rendered a fragment *as* the page —

now render the one document on every entry path, and a region swap selects its
region out of that document with `hx-select` and `outerHTML`.

`GET /help` is gone. The keyboard map it rendered is a dialog the layout draws
on every page with a mailbox, opened by the footer's `?` and by the `?` key, so
nothing reachable was lost.

## What this asks of a reader

- **A bookmark keeps working.** Every frozen path and method is unchanged;
  `GET /help` is the only removal, and it is recorded in the route table.
- **A script that scraped a fragment gets a document.** A request with
  `HX-Request: true` to a converted route is answered with the whole page, not
  the region. That is the intended trade: the page is the contract, the region is
  an optimisation.
- **Markup is now partly contract.** `docs/compatibility.md` freezes
  `main#main`, `header.app-bar`, `footer.app-footer`, unique ids, the app bar's
  five destinations, and `#message-list`, `#mail-pane` and `#contacts-list`.
  Everything else — other ids, class names, ordering, styling — is still not
  contract.

## Where the reasoning lives

- [`docs/adr/0020-one-composition.md`](adr/0020-one-composition.md) — the
  decision, the alternatives rejected (re-nesting the divergent surfaces in the
  shell; keeping the dual path and patching symptoms; swapping the whole body;
  branching on `HX-Request-Type`), the consequences, and the one honest cost: a
  region swap now sends a whole document, so `hx-select` correctness is
  load-bearing and is guarded by the swap-site tests rather than by the
  framework.
- [`docs/compatibility.md`](compatibility.md) — the contract itself: the frozen
  route tables, the one-document promise and its selectors, the htmx behaviour
  the promise rests on, and the explicit list of what is *not* contract.
- `internal/server/composition_internal_test.go` — the invariant, stated once,
  and the inventory every HTML route has to declare itself in.
- `internal/server/compatibility_contract_internal_test.go` — the guard that
  parses the contract document and the router against each other.

## Upgrade

No migration, no config key, no storage change. Replace the binary. A deployment
that pinned a fragment-scraping integration should read *What this asks of a
reader* above first.
