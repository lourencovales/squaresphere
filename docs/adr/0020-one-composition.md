# One composition: every surface is a page, and the fragment is an optimisation

**Status:** accepted (v2.0). Supersedes nothing; it restates the structural
promise [ADR-0006](0006-htmx-server-rendered.md) made about *how* htmx is used,
for the release that finished it.

## Context

The app has always been server-rendered templates plus htmx. What it never had
was a rule for **which of the two is the document**. Which one a route answered
with depended on where the reader came from:

- **the page was the region's content.** `GET /mail/messages`, `GET /contacts/list`
  and the two mail delete confirmations rendered a fragment as if it were the
  page, so a plain GET produced a list with no shell around it, no `main#main`,
  no bar, and no region for its own swaps to land in.
- **two homes for one surface.** `GET /mail/search` and the compose family
  rendered a dedicated document on a plain GET and a pane's content on an htmx
  swap — two templates, two heads, and `docs/compatibility.md` stated the split
  as a promise ("a full page for a plain request, the results fragment for an
  htmx request").

So the answer to "what does `GET /mail/search` return?" was "it depends", and
every consequence of that followed: a surface reached by Back could differ from
the same surface reached by a click; a fragment's markup could drift from the
page's because nothing compared them; `docs/compatibility.md` had to describe
entry paths instead of routes, and nobody could tell which of the two was
canonical. The v2.0 recon
([`.scratch/recon/one-composition-scope.md`](../../.scratch/recon/one-composition-scope.md))
measured 29 GET routes across 8 document skeletons, 17 conforming and 12
divergent. Ticket 01 then made the divergence *asserted* rather than tolerated:
one invariant, one inventory, both in
`internal/server/composition_internal_test.go`.

## Decision

**Every surface renders one document. A region swap is an optimisation over that
one composition, never a different document.**

Concretely:

1. Every HTML route answers every entry path — plain GET, `HX-Request` swap,
   history restore, Back, Forward, typed URL, no-JS — with the same page.
2. The page holds exactly one `main#main`, one `header.app-bar`, one
   `footer.app-footer` and no duplicate ids. The two surfaces with no mailbox and
   no mode (the sign-in card, the leave warning) draw no bar and no footer, and
   are the single stated exemption.
3. A swap site names a **narrow region** in `hx-select` and asks for
   `outerHTML`; it never names `#main`. The response is the whole document and
   the browser inserts one region out of it.
4. The fragment templates stay. They are what the page embeds and what a swap is
   answered with while a route is unconverted — the same subtree in both places,
   never a second definition of the surface.
5. A new HTML route declares its surface in the inventory, or states in code why
   it renders no document.
6. `docs/compatibility.md` names the selectors the promise is made of, and a Go
   test parses that document and the router so the document cannot drift from the
   tree.

The invariant is stated once, in `oneComposition` and `documentProblems`, and
later work calls it rather than restating it. The swap mechanism itself is not
assumed: it was measured against the bundled htmx 4.0.0 first (v2.0 ticket 02),
which is where `hx-select` + `outerHTML` and the `HX-Request-Type` finding come
from.

## Consequences

- **Routes that were pane swaps now render documents.** `GET /mail/messages`,
  `GET /mail/search`, `GET /compose` and `GET /contacts/list` — with the compose
  family and the two delete confirmations — answer a swap with the page, and the
  swap site reduces it. Their plain-GET output is unchanged in substance: the
  document they already rendered or the shell they were missing.
- **The contract now names selectors, not just paths.** `docs/compatibility.md`
  freezes `main#main`, `header.app-bar`, `footer.app-footer`, unique ids, the app
  bar's five destinations and the three regions `#message-list`, `#mail-pane`
  and `#contacts-list`, and keeps class names, ordering and styling explicitly
  out of contract. This is new: markup used to be wholly non-contract.
- **A new route must declare its surface.** `TestEveryHTMLRouteDeclaresItsSurface`
  drives `registerRoutes` through `recordingRegistrar`; a route with neither an
  inventory row nor a declared non-surface with a reason fails the suite. Adding
  a page is no longer a route-table-only change.
- **The document and the render are checked against each other.** A Go test
  parses `docs/compatibility.md`, expands its frozen route tables and asserts
  every documented route is registered; another reads the four selectors out of a
  rendered page for a representative surface, using the same invariant the
  surface tests use. Neither existed before: nothing read the file.
- **Rendering cost moves, and does not grow.** A swap now transfers a document
  instead of a region. The composition was already rendered for the page path, so
  no new query, template or store read is added; the transferred bytes are the
  price.

## The one honest cost

**A region swap now sends a whole document, so `hx-select` correctness is
load-bearing — and it is guarded by the swap-site tests, not by the framework.**
htmx will not complain about a `hx-select` that names a region the response does
not contain: measured, a selector that matches nothing *deletes the target*. The
server must therefore always render the region, including on error paths, and the
attribute on every swap site must name a region its own page contains. Nothing in
htmx enforces that, and nothing in Go's type system does either. What enforces it
is `oneComposition`: it applies the swap where the page says it lands and requires
the swap to give the page back — with the honest limit that it compares the
region's element skeleton, not its whole subtree, and is a Go test rather than a
browser. The browser-level version is the smoke suite's `COMPOSITION` check
(ticket 11).

The second, smaller cost is that a document response also carries the page's
`<title>`, so a region swap changes the document title. That is consistent under
one composition — the title belongs to the page — and was measured, not assumed.

## Alternatives considered

- **Re-nest the divergent surfaces inside the shell, and keep the split.** What
  the ticket series actually rejected: give `/mail/search` a shell on its plain
  GET and keep the fragment on the swap path. It fixes the visible symptom (a
  fragment with no bar) and keeps the cause: two templates per surface, two
  entry-path behaviours, and a contract that has to describe entry paths. Every
  later surface re-opens the question, and the invariant has nothing to assert
  beyond the one route that was patched.
- **Keep the dual path and patch each symptom as it is reported.** The 1.x
  posture. It is cheaper per bug and unbounded in total: the set of symptoms is
  "any difference between two templates of one surface", which nobody can
  enumerate, and it leaves `docs/compatibility.md` promising the difference.
- **Delete the fragment path entirely and answer swaps with the page, letting
  htmx swap the whole body.** Rejected as the opposite overreach: it throws away
  the reason a region swap exists (the field the user is typing into survives, the
  scroll position survives) and it makes every swap a body morph — the mechanism
  whose caret and focus behaviour needed measurement before it could be trusted
  at all.
- **Branch on `HX-Request-Type` to decide document versus fragment.** Rejected on
  measurement: it reports `full` for a region swap that carries `hx-select` and
  for a body swap alike, so it cannot distinguish the two, and a server that
  branched on it would take the wrong path on exactly the swaps the design
  depends on. `HX-Request` remains the only request header the renderer reads.

## Follow-ups

| Item | Position |
| --- | --- |
| Delete the fragment branch in `Renderer.renderStatus` once every route is converted | Open, deliberate. It stays while any route calls `Render`; the seam is what keeps a converted route honest, because a swap site that forgot `hx-select` would otherwise insert a whole document inside the page |
| Browser-level composition check | Ticket 11's `COMPOSITION` check in `tools/browser-smoke` |
| `GET /mail/updates` | A declared non-surface, in code, with its reason: an `hx-swap-oob` bundle cannot be a document |
