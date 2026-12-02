# 01: The one-composition invariant, and the tree it pins

**Status:** resolved
**Type:** task
**Label:** ready-for-agent
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** (none)
**Scope doc:** `.scratch/recon/one-composition-scope.md` §1.2 (the invariant),
§2 (inventory), §7 (the ticket table, numbers 01-11). The doc is a recon
artefact and is not committed; this issue restates what it commits the tree to.

## Brief

Every surface of this app renders as a full document. An htmx region swap is an
**optimisation over that one composition**, never a different document. Today
that is true on some routes and false on others, in two shapes:

- **the page is the region's content** — `/mail/messages`, `/contacts/list`, and
  the two mail confirm GETs render a fragment as if it were the page, so there is
  no shell around it and no region for its own swaps to land in;
- **two homes for one surface** — `/mail/search`, `/compose` and the compose
  family render a document of their own on a plain GET and a pane's content on an
  htmx swap.

Before anything in 2.0 moves, the invariant has to exist as code, and today's
divergences have to be *asserted* so that the tickets that fix them cannot land
without this record being updated. This ticket adds tests and one issue doc. It
changes no production code.

## The invariant

For a surface `R` and any entry path — a plain GET (click, typed URL, reload,
no-JS), an htmx region swap, an htmx history restore — the document has:

- exactly one `main#main`, exactly one `header.app-bar`, exactly one
  `footer.app-footer` (or none of the latter two on a surface that legitimately
  draws no chrome: the sign-in card and the leave warning), and no duplicate ids;
- parses as well-formed HTML (one `<html>`, `<head>`, `<body>`, and a doctype);
- the same skeleton on the restore path as on the page;
- and the swap fragment, applied where the page's own markup says a swap lands,
  gives the page back — same skeleton at `main#main`, same content at the region.

Content below the region is deliberately out of scope (scope doc §1.3): this is
about composition, not about what a page says.

**The definition lives in one place in the test code:** `oneComposition`, with the
single-document clause in `documentProblems`, both in
`internal/server/composition_internal_test.go`. Later tickets call them; none may
restate the invariant, so they cannot drift from it.

## What lands

- `internal/server/composition_internal_test.go` (new):
  - `compositionSurfaces` — the inventory: **29 GET routes across 8 document
    skeletons**, each with the region its own swaps land in, the chrome the layout
    owes it, and the divergences it has today.
  - `TestEverySurfaceRendersOneComposition` — three renders per route (plain,
    `HX-Request`, `HX-Request` + `HX-History-Restore-Request`) through the real
    handler and the real templates, then `oneComposition`.
  - `TestEveryHTMLRouteDeclaresItsSurface` — drives `registerRoutes` through the
    existing `recordingRegistrar`, so a GET route added without a surface row (or
    a declared non-surface with a reason) fails the build.
  - `TestTheInvariantRejectsAWholeDocumentInARegion` — the trap proof: the page's
    own `<body>` children inserted into its `#main` (what htmx 4 does with a
    document returned to a `#main` swap) must make `documentProblems` report two
    `main#main`s, two app bars, two footers and the repeated ids.
  - `TestTheHTMLParserStaysInItsDeclaredPackages` — the dependency guard.
- `.scratch/webmail-v2.0/issues/01-composition-invariant.md` (this file).

## Divergence is asserted, not skipped

`surfaceDivergence{ticket, entry, today}` records, per route, which entry path
breaks the invariant, what it renders instead, and the §7 ticket number and title
that fixes it. `TestEverySurfaceRendersOneComposition` fails in **both**
directions:

- a surface not recorded as diverging that breaks the invariant fails;
- a surface recorded as diverging that **no longer does** fails, telling the
  reader to delete the record because its ticket has landed.

**Note for whoever lands a fix** (scope doc §7 tickets 04-07): that second
failure is the mechanism working, not a regression. The record is the tree's
state, and the test refuses to keep a stale claim about it. There is no `t.Skip`
anywhere in this file.

`/mail/updates` is a declared non-surface, in code, with its reason: the long
poll's response is an `hx-swap-oob` bundle that patches two regions in place and
cannot be a document (scope doc §4.3).

## The dependency: the premise was wrong

The ticket said `golang.org/x/net` may be "added deliberately via `go get`" and
must be "imported ONLY from `_test.go` files". **That described a tree that does
not exist.**

- `golang.org/x/net` was already a **direct** requirement of the root module at
  **v0.63.0**; `go get` is a no-op and nothing entered `go.mod`/`go.sum` here.
- It declares `go 1.26.0`, below this module's `go 1.27.1` directive, so it is
  compatible and does not raise the directive.
- It was already imported by production code in **two packages**:
  `internal/sanitize` (sanitising untrusted mail HTML) and `internal/server`
  (snippet extraction). A guard forbidding it outside `_test.go` would fail on
  the first run, for a dependency this ticket did not introduce.

The guard therefore **pins the existing usage instead of policing this ticket's
import**: `TestTheHTMLParserStaysInItsDeclaredPackages` scans every non-test
`.go` file in the root module (nested modules excluded) and requires the
importers of `golang.org/x/net/html` to be exactly an explicit, package-scoped
allowlist, each entry carrying its reason. A new production package needs a
deliberate, reviewable edit; a stale entry fails too. It is package-scoped rather
than file-scoped so a rename or split inside an allowed package is not a test
failure.

## Reconciliation: the scope doc, the ticket, and the tree

The ticket said the scope doc "lists 12 GET surfaces, 2 conforming, 10
divergent". Reconcile against §2 and the render, and it does not hold as a
partition:

| Source | Count |
| --- | --- |
| Ticket summary | 12 surfaces, 2 conforming, 10 divergent |
| Scope doc §2.1 | 20+ GET routes conform, grouped in 9 bullet families |
| Scope doc §2.2 | 10 divergent route entries (one of them `/mail/updates`, a non-surface) |
| This table, measured | **29 GET routes, 8 document skeletons, 17 conforming, 12 divergent** |

The ticket's "12/2/10" is §2.2's ten divergent entries plus the two mailbox
routes §2.1 calls OK (`/mail`, `/mail/message`); it silently drops `/calendar`,
`/contacts`, `/settings`, `/filters`, `/login` and `/leave`, which §2.1 marks
conforming. So the **doc has a bug**, not the tree: two sections of it disagree
about how much of the app already obeys the invariant. The table is the output
here, not the number — nothing was adjusted to reach 12/2/10.

Two further findings from doing the work:

1. **`/calendar` does not split by entry path at 4bb81e8.** The brief predicted
   "the calendar's entry-path split" would be one of the visible failures. It
   conforms on all three paths (`/calendar`, `/calendar/new`, `/calendar/event`,
   `/calendar/delete/confirm`), which agrees with §2.1 and contradicts the brief.
   The genuinely visible failures are `/mail/search`, `/mail/messages`, `/compose`
   and `/contacts/list`.
2. **§7 has no ticket for `/contacts/list`.** It breaks the invariant in exactly
   the way §2.2 #7 says, but the §7 table assigns the mailbox list to 04 and
   search to 06 and never names the contacts list. Its divergence record says so
   in words ("unassigned — §7 names no ticket for the contacts list") rather than
   being folded into another ticket's row or dropped.

## Acceptance

- The invariant is stated once, in `oneComposition`/`documentProblems`, and the
  table covers every registered GET HTML route; a route with no row and no
  declared reason fails the suite.
- Conforming routes pass on all three entry paths; divergent routes are recorded
  with the fixing ticket and asserted to still diverge, in both directions.
- The two proofs the ticket asked for are live and permanent:
  `TestTheInvariantRejectsAWholeDocumentInARegion` (duplicate chrome and
  duplicate ids) and `TestEveryHTMLRouteDeclaresItsSurface` (a new route cannot
  dodge the table).
- `gofmt -l .` clean in both modules, `go build ./...`, `go vet ./...`,
  `go test -count=1 ./...` green; `go.mod`/`go.sum` unchanged; the nested
  `tools/browser-smoke` module gains nothing.
- No production code changed. No test is skipped or weakened.

## Files touched

`internal/server/composition_internal_test.go` (new),
`.scratch/webmail-v2.0/issues/01-composition-invariant.md` (new).

## Comments

**Red-then-green evidence, all three required proofs, run against this tree.**

1. **The invariant fails on today's divergent routes.** With `/mail/search`'s
   divergence record removed, `TestEverySurfaceRendersOneComposition` fails:

   ```
   --- FAIL: TestEverySurfaceRendersOneComposition/mail_/mail/search
       /mail/search breaks the one-composition invariant on the plain GET path: the page
       does not contain the region #mail-pane its own swaps land in, so the surface
       renders as the page instead of as that region's content
       /mail/search breaks the one-composition invariant on the htmx swap path: the swap
       lands in #mail-pane, which the page it belongs to does not contain
   ```

   The same failure appears for `/mail/messages` and `/compose`, and
   `/contacts/list` adds both clauses plus `the document has 0 header.app-bar
   elements, want exactly 1`. `/calendar` produces none of them: it conforms.

2. **Duplicate-id and duplicate-chrome detection is live.**
   `TestTheInvariantRejectsAWholeDocumentInARegion` inserts the page's own `<body>`
   children into its `#main`, and `documentProblems` reports:

   ```
   htmx swap: the document has 2 main#main elements, want exactly 1
   htmx swap: the document has 2 header.app-bar elements, want exactly 1
   htmx swap: the document has 2 footer.app-footer elements, want exactly 1
   htmx swap: the document repeats ids, so a selector picks one of two elements:
              announce-assertive ×2, announce-polite ×2, connectivity ×2,
              keyboard-help ×2, keyboard-help-title ×2, main ×2, toast ×2
   ```

   With the duplicate-id clause temporarily blinded (a scratch edit, reverted),
   that test fails, so the clause is what catches it and is not decoration.

3. **`TestEveryHTMLRouteDeclaresItsSurface` fails when a surface leaves the
   table.** Removing the `/filters/script` row:

   ```
   the router registers GET /filters/script and neither a surface nor a declared
   non-surface covers it.
   ```

4. **The regression direction is asserted too.** Giving the conforming
   `/calendar` row a divergence record — the shape a *fixed* route would leave
   behind — fails with "`/calendar` no longer diverges on the htmx swap path,
   which … claims it does", which is the failure a landing fix must produce.

**Not claimed.** The swap clause compares the region's element skeleton (tag, id,
classes), not its whole subtree, so a swap that inserts the right shapes in the
wrong order of text would pass. That is the scope doc's §1.2 clause 2 at the
resolution a Go test can reach without a browser; the browser-level version is
ticket 11's `COMPOSITION` check.
