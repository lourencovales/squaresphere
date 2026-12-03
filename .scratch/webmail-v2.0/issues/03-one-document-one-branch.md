# 03: One shell model, and the fragment path kept as the transition seam

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 02 (the measured swap contract)
**Blocks:** 04, 05, 06, 07
**Scope doc:** `.scratch/recon/one-composition-scope.md` §3.2 (the mechanism),
§4 (what deleting the dual path removes). Recon artefacts are not committed;
this issue states what the tree gained.

## Problem, in the reader's terms

Whether the app bar and footer were drawn depended on **how you arrived**: a
page opened by a press inside the app inherited the shell it landed in, while the
same page opened by a typed URL, a reload, a Back/Forward restore or a form post
rendered bare. A forwarded calendar came back with no bar and no footer, and
search always looked bare because it is always reached that way. Two surfaces
of one app therefore disagreed about what a page is, and the disagreement was
invisible until someone used the browser rather than the app's own links.

## What landed

Commit **`d52430a`** (`render: one shell model, with the fragment path kept as
the transition seam`).

- `internal/web/render.go` — `Shell{Mode, Chrome, Pane}` replaces the layout's
  `Page`. `barePages`, `appBarModes`, `appBarFor`, `Page.Footer`, `Page.AppBar`
  and the `{{if .AppBar}}`/`{{if .Footer}}` presence tests in
  `templates/base.html` are gone. What is left is one table (`surfaces`) saying,
  per page name, which mode it is and which chrome it gets, plus `contentShell`
  for a surface's own content.
- "No chrome" became a decision a page **states** rather than an absence:
  `Chrome` has three values — `ChromeFull`, `ChromeFooter`, `ChromeNone` — and
  `/login`, `/leave` and the error page state `ChromeNone`. The bar's links are
  derived from the shell's own mode (`appBarLinks`), so a link cannot claim to be
  current on a page it is not.
- `historyRestoreHeader` and `IsHTMX`'s second clause were deleted. Measured in
  ticket 02: a real restore sends `Hx-History-Restore-Request` and **no**
  `HX-Request`, so a restore was already a plain GET to this renderer and already
  got the whole page; the branch was never exercised by the browser's own
  traffic. Three tests that modelled a restore as "HX-Request plus the restore
  header" now send the headers a browser sends; their assertions are unchanged.
- The fragment path **stays, deliberately**: a request carrying `HX-Request` still
  gets the region alone, pinned by
  `TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted`. Deleting it
  before the swap sites carry `hx-select` would insert a whole document inside the
  page. Tickets 04-08 convert the routes; this branch goes when they have.

## Acceptance, as checkable statements

- A plain GET and a swap-rendered page share one shell definition: `surfaces` is
  the only place a page's mode and chrome are decided.
- `/login`, `/leave` and the error page carry neither bar nor footer, stated as
  `ChromeNone` rather than by omission.
- A history restore is answered with the whole page **without** the renderer
  branching on a restore header.
- A plain GET of `/mail` and of `/calendar` is byte-identical to the pre-change
  render — pinned as goldens in `internal/server/testdata/golden/` with the
  pre-change capture's sha256 recorded in the commit body
  (`mail f763882…de9f7`, `calendar 984a59c…b67f3ce`).
- Ticket 01's invariant still reports 28 routes, 12 divergent rows and 27
  divergence records after the change.

## Red proof

Not a failing assertion but a **byte-identity** proof: the two goldens above were
captured from the pre-change build and are unchanged by the commit, so "one shell
model" did not move a single rendered byte for a plain GET.

## Correction to the record

The scope doc §7 proposed for this ticket "a request with `HX-Request` still
returns the fragment **until** the routes are converted (one release-internal
step), asserted explicitly" — that is what shipped — but it also proposed
deleting `historyRestoreHeader` **and** making the layout unconditional in one
move. The second half could not be unconditional while any route still answered a
swap with a fragment, which is why the seam exists. Ticket 02's finding that a
restore sends no `HX-Request` is what made deleting the restore branch safe at
all.

## Deferred

- The fragment branch itself. It is dead code the day ticket 08's last route
  converts (it went with the route conversions, tickets 04-08; see
  `07-compose-one-home.md` for the last one).
- Geometry: no re-baseline here. A plain GET renders the same bytes.

## Files touched

`internal/web/render.go`, `templates/base.html`, `internal/web/render_test.go`,
`internal/server/testdata/golden/mail.html`,
`internal/server/testdata/golden/calendar.html`.
