# 09: The compatibility contract, and the ADR behind it

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 04-08

## Problem, in the reader's terms

`docs/compatibility.md` promised, in two places, the behaviour v2.0 had just
removed: that search and the saved-draft route render differently by entry path.
A contract that describes a tree it no longer matches is worse than no contract,
and nothing read the file, so nothing noticed.

## What landed

Commit **`d3a4b1a`** (`docs: freeze the one-document contract and guard it`).

- Deleted the v1.5 paragraph "One route renders differently, with the same path
  and parameters" and kept the half still true (`GET /mail/search`'s query
  parameters keep their meaning); corrected the v1.6 `GET /compose/draft` row,
  which said "returned as a fragment to htmx and a full page to a browser". The
  frozen route tables are untouched: same rows, same order, same guarantees.
- Added the promise those paragraphs contradicted: every HTML surface is one
  document on every entry path (click, typed URL, reload, no-JS, Back/Forward,
  htmx swap, history restore), with exactly one `main#main`, one
  `header.app-bar`, one `footer.app-footer` and no duplicate ids — the sign-in
  card and the leave warning being the stated exemption. It also records the htmx
  behaviour the promise depends on: `hx-select` on a narrow region with
  `outerHTML`, never `#main`; `HX-Replace-Url` for a `refine=1` refinement;
  `HX-Request-Type` exists but must not be branched on.
- Names what **is** contract — `main#main`, `header.app-bar`,
  `footer.app-footer`, unique ids, the bar's five destinations, `#message-list`,
  `#mail-pane`, `#contacts-list` — against what is not (other ids, class names,
  ordering, styling).
- `docs/adr/0020` records the decision, the alternatives rejected (re-nest the
  surfaces in the shell; keep the dual path and patch symptoms; swap the whole
  body; branch on `HX-Request-Type`), the consequences, and the one honest cost:
  a region swap sends a whole document, so `hx-select` correctness is
  load-bearing and is guarded by the swap-site tests, not by the framework.
- `CHANGELOG`'s `[v2.0]` section gains the structure, contract and timeline
  entries; `docs/release-notes-v2.0.md` is a draft pointing at the ADR and the
  contract.

## The teeth

`internal/server/compatibility_contract_internal_test.go` is what makes the file
load-bearing:

- it parses the route tables out of the markdown (a deliberately narrow parser
  that understands exactly their shape — a method and path in backticks in the
  first cell, a row's abbreviated sibling inheriting the method and directory of
  the route before it) and asserts every frozen route is registered on the router
  through `recordingRegistrar`;
- it reads the four selectors back off a rendered page for one representative
  surface per skeleton, decided by ticket 01's `documentProblems` rather than by a
  second definition of the invariant.

## Red proofs, all run and restored

- A renamed row fails: "freezes `GET /mail/messages-TYPO`, which the router does
  not register"; a fictitious row fails: "freezes `GET /mail/pigeon`"; a frozen
  route deleted from the table is reported by name.
- Renaming `main#main` to `main#content` in `templates/base.html` fails: "the
  document has 0 `main#main` elements, want exactly 1", on every surface. So does
  rewording the duplicate-id clause.

## Declared scope, honestly

No production code changed: app behaviour, routes, templates, schema and config
are exactly as `671ef36` left them, so no smoke or geometry sweep applies. The
contract file is not a rendered artefact and no test measures its prose beyond
the tables and the four selectors.

## Deferred

- `docs/release-notes-v2.0.md` is a **draft**. Nothing publishes it, and the
  phase is untagged — the newest tag is still `v1.11`.
- The scope doc's row 09 also asked for a "2.0 changes" list naming every change
  of the release. What shipped is the structure, contract and timeline entries in
  `CHANGELOG`; a route-by-route changelog was not written.

## Files touched

`docs/compatibility.md`, `docs/adr/0020-one-composition.md` (new), `CHANGELOG.md`,
`docs/release-notes-v2.0.md` (new draft),
`internal/server/compatibility_contract_internal_test.go` (new).
