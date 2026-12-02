# 10: Retire the assertions the composition change made obsolete

**Status:** done
**Type:** task
**Label:** ready-for-agent
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** (none)
**Scope doc:** `.scratch/recon/one-composition-scope.md` §6.1. The doc is a recon
artefact and is not committed; this issue states what the tree actually still
asserted, and what replaced each assertion it lost.

## Brief

The scoping pass listed "23 dual-path tests" to rewrite (§6.1, a numbered list of
file:line entries). That list was written **before** the route conversions of
tickets 02-08c, and several of its entries were rewritten on the way through, so
23 is a stale hypothesis and not a target. This ticket enumerated the tree,
retired what still asserted page-vs-fragment duality **as a contract**, and kept
everything that guards a behaviour the composition table does not.

The rule applied throughout: an assertion is obsolete when its only purpose is
"the plain GET has the chrome and the fragment does not", because
`TestEverySurfaceRendersOneComposition` (`composition_internal_test.go`) now makes
that claim for every route on all three entry paths. A test that happened to use
the same shape while checking something else was converted, not deleted. Nothing
that was the only guard for a real behaviour was deleted.

No production code changed. No template, no handler, no CSS.

## The enumeration: 12 tests, not 23

`internal/server` and `internal/web` test files were walked for tests whose
assertions are (a) a full document on one entry path **and** a bare fragment on
another, or (b) a fragment that must lack a doctype/bar/footer/main **as a
property of the route**. Twelve tests do, at `53efe29`:

| # | Test | Location | Shape it asserted | Disposition |
| --- | --- | --- | --- | --- |
| 1 | `TestFolderTreePartialVersusFullPage` | `folders_internal_test.go:297` | `/mail` plain = document, htmx = fragment | **deleted** |
| 2 | `TestModeRoutesRenderTheirOwnFullPageOnADirectGET` | `mode_nav_internal_test.go:279` | five mode routes: plain = doctype+`main#main`+bar, htmx = none of them | **converted** |
| 3 | `TestSwappedSurfaceCarriesNoChrome` | `surface_chrome_internal_test.go:426` | htmx `/settings` = no doctype/bar/footer/`main#main` | **deleted** |
| 4 | `TestMessageViewHistoryRestoreRendersAFullPage` | `message_internal_test.go:1028` | restore `/mail/message` = the whole mailbox document | **deleted** |
| 5 | `TestMessageViewFragmentCarriesNoShell` | `message_internal_test.go:1062` | htmx `/mail/message` = no doctype/band/`#folder-list`/`.mail-body` | **deleted** |
| 6 | `TestLoginReturnsFragmentForHTMXRequest` | `server_test.go:40` | htmx `/login` = no doctype | **deleted** |
| 7 | `TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted` | `internal/web/render_test.go:171` | `Renderer.Render` answers htmx with the fragment alone | **keeper** |
| 8 | `TestLoginErrorSwapsLoginFragmentForHTMX` | `error_responses_internal_test.go:53` | POST `/login` error: fragment for htmx | keeper |
| 9 | `TestLoginErrorReturnsFullPageWithoutHTMX` | `error_responses_internal_test.go:77` | the same error as a page without htmx | keeper |
| 10 | `TestCSRFErrorSwapsFragmentForHTMX` | `error_responses_internal_test.go:98` | an action's CSRF refusal: fragment for htmx | keeper |
| 11 | `TestCSRFErrorReturnsFullPageWithoutHTMX` | `error_responses_internal_test.go:123` | the same refusal as a page without htmx | keeper |
| 12 | `TestRecoverReturnsFragmentForHTMXRequest` | `middleware_test.go:56` | the panic recovery's body for htmx | keeper |

Items 8-12 are the same *shape* as the obsolete ones and are deliberately kept:
they assert an **error response**, not a surface. `/login` POST, action CSRF
refusals and `Recover` are not rows in `compositionSurfaces` (the table covers
GET routes that render a document), so if these went, an error answered with a
whole document into a pane would have no guard at all. The scope doc says so
(§2.1, "an error fragment rendered into a region is not the page — accepted,
since an error is not a surface").

## Deleted, each with its replacement

| Deleted test | Why it is obsolete | What covers it now |
| --- | --- | --- |
| `TestFolderTreePartialVersusFullPage` | Its only purpose was "the plain GET is a layout, the htmx GET is a fragment". `/mail` still answers a swap with the fragment (the transition seam), so nothing regressed — the claim simply stopped being the route's own contract and became the composition table's. | `TestEverySurfaceRendersOneComposition` row **`mail /mail`** — page, swap and restore: one bar/footer/`main#main`, the swap fragment applied at `#main` gives the page back, so a document answered to that swap fails on the duplicate-chrome and duplicate-id clauses. The folder tree on the page is still asserted by `TestFolderTreeRendersNestedTreeWithUnreadAndSelection` (`folders_internal_test.go:106`) and `TestModeNavigationIsTheLayoutBarOnly`. |
| `TestSwappedSurfaceCarriesNoChrome` | A fragment must not carry the app shell: the same page-vs-fragment claim, for one route. | Row **`settings /settings`** (swap path, `swapFragment` at `.settings`): the response is applied where the surface's own markup says a swap land, and the result must still be one `main#main`, one bar, one footer with no repeated ids. `data-mode="settings"` is kept by `TestModeRoutesNameTheirModeOnBothEntryPaths` and `TestModeSurfacesNameTheirMode`. |
| `TestMessageViewHistoryRestoreRendersAFullPage` | The restore half of the message pair; it restates what the composition table asserts for `/mail/message`'s restore, and its content list (`mail-band`, `mail-body`, `#folder-list`, `#keyboard-help`) is asserted by `mail_band_internal_test.go`, `TestMailPageRendersRealtimePoller` and `shortcuts_internal_test.go`. | Row **`mail /mail/message`** `entryRestore`: the restore is one document with the same skeleton as the page; the pane holds the message because the same row's swap comparison requires the page's `#mail-pane` subtree to equal the message fragment the handler renders. The restore's doctype is pinned in `internal/web` by `TestAHistoryRestoreIsAnsweredWithTheWholePage`. |
| `TestMessageViewFragmentCarriesNoShell` | The other half: "the pane swap gets no band, no folder list, no `.mail-body`, no doctype". | Same row's swap path: a fragment carrying the shell would differ from the page's `#mail-pane` subtree (`treeShape`) **and** repeat `id="folder-list"`/`main`, which `documentProblems` reports. |
| `TestLoginReturnsFragmentForHTMXRequest` | "The htmx login has no doctype" — the page-vs-fragment claim for `/login`, nothing else. | Row **`login /login`** (swap path, `swapFragment` at `#login outerHTML`): a document answered to that swap would replace `#login` with a second `main#main`, bar and footer. The page's own shape is still pinned by `TestLoginRendersFullLayout` and `TestLoginPageCarriesNoChrome`. |

No deletion left a behaviour unguarded and no test had to be stopped on: each of
the five had a named replacement before it was removed.

## Converted, not deleted

`TestModeRoutesRenderTheirOwnFullPageOnADirectGET` →
**`TestModeRoutesNameTheirModeOnBothEntryPaths`** (`mode_nav_internal_test.go`).

The test did two things: it checked the five mode routes render a document on a
direct GET (now the composition table's job, rows `/settings`, `/filters`,
`/contacts`, `/calendar`, `/mail`) and it checked each route **names its own
`data-mode`**, which is what the footer's keymap reads to pick a mode. Only the
first half was a duality contract, so the second was kept and the chrome lists
were dropped: the test now drives both entry paths and requires
`data-mode="<mode>"` on each. `getMode` is unchanged.

## Keepers, untouched

- `TestFragmentRendersWithoutTheLayout` (`internal/web`) — the mechanism that
  survives as the optimisation: a surface composed into a pane is embedded, not
  rendered as a second document.
- `TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted`
  (`internal/web`) — `Renderer.Render`'s fragment branch is still live for the
  routes that have not been converted (`/calendar`, `/contacts`, `/settings`,
  `/filters`, `/mail/message`, `/login`, `/leave`), and it is where that branch
  is guarded once instead of per route.
- `TestNoTemplateSwapsAModeIntoAPane` (`mode_nav_internal_test.go`) — the static
  guard that no template swaps a mode into a pane.
- `TestLoginPageCarriesNoChrome`, `TestErrorPageCarriesNoAppBar`
  (`surface_chrome_internal_test.go`) and `leave_internal_test.go`'s chrome
  absence — the surfaces that legitimately draw no chrome. `/login` is a row in
  the composition table with `chromeAbsent`; the other two are not surfaces at
  all, so these are their only guard.
- `TestPagerLinksPushThePageURLButRequestTheFragment` and
  `TestPagerFragmentRequestDoesNotReplaceTheHistoryEntry`
  (`history_urls_internal_test.go`), plus the `refine=1` leak guard in
  `messages_filter_internal_test.go` — `HX-Replace-Url` for `refine=1`.
- Every caret/focus assertion (`data-focus-after-swap`, `data-focus-target`,
  `static/ui.js` and the vault's selection/focus tests). None were touched.
- The error path (`error_responses_internal_test.go`,
  `error_text_internal_test.go`, `middleware_test.go`) and the long poll
  (`realtime_internal_test.go`) — see items 8-12 above; `/mail/updates` is a
  declared non-surface whose OOB fragment is its contract.

## Reconciliation against the scoping pass's 23

**23 was never a count of tests.** §6.1 numbered 23 *entries*, and several
entries covered a helper plus a family of tests ("the ~12 tests that set
`HX-Request`", five error tests in one entry), while three were not duality
assertions at all (items 7, 10, 11 of that list are the keepers the same section
marked "keep"). Walking the tree at `53efe29` found **12** tests that still
assert duality as a contract. Entry by entry:

| §6.1 entry | State at `53efe29` |
| --- | --- |
| 1-6 (`render_test.go` render/restore/IsHTMX rules) | Already rewritten during tickets 02-03: `TestRenderWrapsTheFragmentInTheWholeLayout`, `TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted`, `TestRenderIgnoresNonTrueHTMXHeader`, `TestIsHTMXDetectsHeader`, `TestIsHTMXKeysOnTheHTMXHeaderAlone`, `TestAHistoryRestoreIsAnsweredWithTheWholePage`. The fragment half they assert is the `Renderer`'s one mechanism, not a route's shape — kept. |
| 7 (`TestFragmentRendersWithoutTheLayout`) | The keeper the entry itself marked. Untouched. |
| 8 (`TestFolderTreePartialVersusFullPage`) | Still duality. Deleted here. |
| 9 (`TestModeRoutesRenderTheirOwnFullPageOnADirectGET`) | Still duality. Converted here. |
| 10 (`TestNoTemplateSwapsAModeIntoAPane`) | Keeper, as the entry said. Untouched. |
| 11 (`TestModeNavigationIsTheLayoutBarOnly`) | Keeper. Untouched. |
| 12 (the whole `surface_chrome_internal_test.go`) | Rewritten across tickets 06 and 08c; what remains asserts chrome *content* (bar order, one `aria-current`, one session menu, no second copy in the band), which the composition skeleton does not. Only its `TestSwappedSurfaceCarriesNoChrome` was still duality. Deleted here. |
| 13 (`leave_internal_test.go` chrome absence) | Keeper. Untouched. |
| 14 (`TestLoginPageCarriesNoChrome`, `TestErrorPageCarriesNoAppBar`) | Keepers. Untouched. |
| 15 (the `message_internal_test.go` pair) | Still duality, both halves. Deleted here. |
| 16 (search's fragment-only test) | Already rewritten during ticket 06 into `TestSearchAnswersAnHTMXSwapWithTheSameDocument`, which asserts the page and the swap are the **same document** — the opposite of duality. Nothing left. |
| 17 (compose `HX-Retarget`/`HX-Reswap`, the ~12 `HX-Request` tests) | Re-read: they set `HX-Request` to drive the htmx branch and then assert form fields, status region, identity or attachment content — never that a fragment lacks chrome. `TestComposeDraftFailureRendersTheStatusRegion` was rewritten in ticket 07 to assert the page and `hx-select`. Not duality; untouched. |
| 18, 19 (`HX-Replace-Url`, the refine leak guard) | Keepers. Untouched. |
| 20 (the long poll's OOB fragment) | Keeper; `/mail/updates` is a declared non-surface. Untouched. |
| 21 (error fragment path, five tests) | Keepers — see items 8-12 above; errors are not surfaces. Untouched. |
| 22 (`HX-Redirect` on login) | Keeper. Untouched. |
| 23 (`mode_nav:281`, `messages_internal_test.go:104`, `messages_density_internal_test.go:111`) | `mode_nav:281` is entry 9 above (converted). The other two set `HX-Request` while asserting list content (pager, density) and were already rewritten during ticket 04; not duality. |

So: **12 enumerated, 5 deleted, 1 converted, 6 kept** — not 23 deleted, and not
23 rewritten. Eight of §6.1's entries had already been dealt with by the tickets
that did the conversion work, three were keepers by its own marking, one was a
family that never asserted duality, and one (entry 12) was a whole file whose
surviving tests are still worth having.

## Acceptance

- Every deleted test is listed above with its replacement, and each replacement
  exists by name.
- No behaviour lost its only guard: the five deletions cover `/mail`,
  `/settings`, `/mail/message` (both halves) and `/login`, all of them rows in
  `compositionSurfaces` with three entry paths asserted.
- `gofmt -l` clean in both modules, `go build ./...`, `go vet ./...`, and
  `go test -count=1 ./...` green with `WEBMAIL_POSTGRES_DSN` from
  `/home/claude/webmail-dev/dev.env` (read by path; no value printed).
- No production code, template, CSS or geometry change; the browser smoke suite
  was not run (it is green, and this ticket moves no runtime behaviour).

## Files touched

`internal/server/folders_internal_test.go`,
`internal/server/surface_chrome_internal_test.go`,
`internal/server/message_internal_test.go`,
`internal/server/server_test.go`,
`internal/server/mode_nav_internal_test.go`,
`.scratch/webmail-v2.0/issues/10-retire-dual-path-tests.md` (this file).

## Comments

**Test-function counts, counted by `grep -c '^func Test'` over each package's
`*_test.go` files:** `internal/server` 1017 → 1012 (five deleted, one renamed in
place), `internal/web` 13 → 13. Subtests are unchanged apart from the converted
test, which keeps its five `t.Run` cases and gained a second entry path inside
each.

**What is not claimed.** The composition table's swap clause compares the
region's element skeleton, not its attributes, so a swap that returned the right
shapes with the wrong `data-mode` would pass it — which is exactly why
`TestModeRoutesNameTheirModeOnBothEntryPaths` survives rather than being folded
into the table.
