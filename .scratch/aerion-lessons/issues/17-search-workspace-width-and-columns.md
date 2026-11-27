# 17: The search page is a workspace, and its result row leaves the subject no room

**Status:** resolved
**Type:** task
**Blocked by:** 15

## Problem

The maintainer reports that the search page still reads as a narrow column on a large
display, and that a result row does not show a usable subject. Both are re-derivable from
the current sheet; line numbers below are as of this tree and must be re-checked before
coding because 13–16 are moving `static/app.css`.

**(a) The page column cap.** Ticket 13 established the rule in `DESIGN.md:200-215` and
`:715-720`: a **page** is capped at the shell measure, a **workspace** — "a mailbox's list
and panes, a month grid's seven day columns" — takes the window, and `#main` releases its
cap with `#main:has(> .mail), #main:has(> .calendar:not(.confirm-delete))`. A search
results list is a mailbox list: it is the same `.message-rows` table, the same
pager, and the same reading task. But `.search-page` still carries its own page-column cap
(`static/app.css:469-477`):

```css
.search-page {
  grid-template-columns: minmax(0, var(--measure-form)) minmax(var(--pane-list-min), 1fr);
  max-width: calc(var(--measure-form) * 2 + var(--pane-gap));  /* 972px */
  margin-inline: auto;
}
```

and the cap is not on `#main`, so the shell exception does not help: at 2560 the page is
972px wide and the results column is 972 − form measure − pane gap ≈ 460px.

**(b) The subject lane.** The result row is the mail row with a wider time track to carry the
folder label (`static/app.css:890-895`):

```css
.search-results .message-row {
  grid-template-columns: 1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) 8rem;
}
```

inside a pane that, from (a), is ~460px at 2560. Fixed tracks sum to 16 + the sender's 8rem
floor (128) + two glyph slots + the 8rem time/folder track (128) plus five 8px gaps, leaving
the subject `minmax(0, 1fr)` on the order of 70–90px — "Quarterly rep…" or less, on a display
with 2560px to spend. The markup does render the subject into that lane
(`templates/partials/message-list.html`, `{{define "message-rows"}}`: the
`.message-subject` cell wraps `{{$.MarkMatches .Subject}}` plus the snippet); the rendered
tests confirm the subject text is present (`search_internal_test.go:480` asserts
`Quarterly <mark class="search-match">report</mark>`), so this is geometry, not a missing
field. **Re-derive before coding**: measure the actual `.message-subject` width and the
rendered text at 2560 and at 1440, and check whether the cause is only (a) or whether the
`.search-results .message-row` override itself is wrong once the pane is wide (the mail row
in the same pane has a 5rem time track; the override spends 8rem unconditionally, and the
`min(14rem, 25%)` sender ceiling was tuned for a 1034px row, `app.css:750-759`). Fix the
cause the measurement shows; do not assume the declaration above is the only one.

The phone layout is already the shape it should be (`.search-page` at
`static/app.css:2125-2128`, `.search-results .message-row` at `:2316-2318`), and is out of
scope except that it must not move.

## Acceptance

- `.search-page` no longer caps itself as a page: on a large display the search page fills
  the window the way `/mail` does after ticket 13, with the criteria form keeping
  `--measure-form` (a form is a form measure) and the results pane taking the rest. Either
  the page joins the `#main:has(…)` workspace exception, or it drops its own cap — whichever
  the re-derivation says is the honest one; `DESIGN.md`'s shell paragraph names search as a
  workspace either way.
- The subject is visible and readable, not ellipsised to a few characters, in a result row
  at **both 1440×900 and 2560×1440**. The row's fixed tracks are re-derived against the new
  pane width; the folder label in the time track and the sender lane's ceiling are the two
  suspects, and either may be adjusted with a reason recorded in the CSS comment.
- Phone width (390) is unchanged: same one-column `.search-page`, same five-track result row.
- CSS tests updated: `TestAppCSSSearchPageComposesFormBesideResults`
  (`internal/server/mail_layout_css_test.go:96`; the page-column assertions at `:121-132` are
  the ones whose premise this ticket retires) and, where the row's pinned tracks are named,
  the search-row pins in that file (`:339`) and `internal/server/account_pages_css_test.go`'s
  account-page column test (`TestAppCSSAccountPagesAreOneMeasuredColumn:16`) must keep proving
  the account pages are still capped and centred. `layout_grammar_css_test.go`'s
  `TestAppCSSShellIsCappedAndCentred:51` gains search in the workspace exception if that is
  the chosen mechanism.
- Geometry: `tools/browser-smoke/cmd/geometry` gains a search route with results
  (`/mail/search?folder=INBOX&…`, `ready: ".search-results .message-row"`) and a
  `search.content-fill` metric per the ticket-13 pattern (`contentFill`, `main.go:593`, wide
  viewports only), in the committed `geometry-baseline.json`; `-check` green at 1440 and 2560,
  and every account-page `page.content-left` unchanged.
- `go build ./... && go vet ./... && go test ./...` pass;
  `cd tools/browser-smoke && go build ./... && go vet ./... && go test ./...` passes.

## Files likely touched

`static/app.css`, `DESIGN.md`, `internal/server/mail_layout_css_test.go`,
`internal/server/account_pages_css_test.go`, `internal/server/layout_grammar_css_test.go`,
`tools/browser-smoke/cmd/geometry/main.go`, `tools/browser-smoke/geometry-baseline.json`,
`tools/browser-smoke/README.md`.

## Implementation

**The re-derivation, measured before any change.** A search route was added to
`cmd/geometry` first and run against the unmodified sheet (`-update` to a
throwaway baseline): the results pane was **456px at 1440 and 456px at 2560**
(`search.content-fill` 31.7% / 17.8%), and the first result row's subject cell was
**80px at both** (`search.subject-lane`). The arithmetic reconciles exactly: the
`.search-page` cap is 972px, so the pane is 972 − 480 (form measure) − 12 (pane
gap) − 24 (page padding) = 456; inside it the row is 456 − 16 (`.mail-pane`
inset) − 8 (`.message-row` inset) = 432; the fixed tracks are 16 (dot) + 128
(sender floor; 25% of 432 = 108 < 128) + 40 (two `--glyph-slot`) + 128 (time) +
40 (five `--space-2` gaps) = 352, leaving the subject `minmax(0, 1fr)` 80px. So
the collapse was **(a) only** — the pane width — not the row override: the time
track's 8rem and the sender's `min(14rem, 25%)` ceiling both behave correctly once
the pane is wide. The `minmax(0, 1fr)` subject lane was never starved by the
floors; it was handed 80px and did exactly that.

**Direction change (see ## Comments).** The maintainer directed the stacked
composition — form above, results beneath — over the form-beside-results layout
this ticket assumed, so (a) is solved by making the results list the page's
workspace width rather than by sharing a wide page with a form column.

**Changes.** `.search-page` is one column (`grid-template-columns: 1fr`) with no
`max-width`/`margin-inline` of its own; the shell releases its page measure with
`#main:has(> .search-page)`, joining `.mail` and `.calendar` in the ticket-13
exception, so the page fills the window it is given. `.search-form` keeps
`max-width: var(--measure-form)` and is centred (`margin-inline: auto`): a form is
a form measure, and the decision recorded here is that the *form* keeps its
measure while the *results* take the window. `.search-toolbar` lost its
`grid-column: 1 / -1` (there are no second column to span); the phone query keeps
only the tighter inset, because the page is one column at every width now. The
`.search-results .message-row` override is **unchanged** — the re-derivation shows
it was not the cause — with its comment rewritten to record the 8rem/ceiling
arithmetic and the new lane widths.

**Measured after the change** (geometry, light scheme; dark identical):

| metric | 1440×900 | 2560×1440 | 390×844 | 768×900 |
| --- | --- | --- | --- | --- |
| `search.subject-lane` | 944px | 2064px | 150px | 528px |
| `search.content-fill` | 98.3% | 99.1% | — | — |
| `search.content-left` | 12px | 12px | 8px | 8px |

The row arithmetic again reconciles: 1440 − 24 page inset = 1416 pane, row 1392,
fixed 448 (sender now at its 224px ceiling), subject 944; 2560 − 24 = 2536 pane,
row 2512, subject 2064. `search.content-fill`'s remainder is the page's own 12px
inset each side — the same 99.1% the mailbox's `.mail-body` shows at 2560. Phone
and the 768 band are unchanged (page one column, same five-track row), and every
`page.content-left`, `calendar.*` and `compose.*` baseline entry is unchanged.

**Tests.** `TestAppCSSSearchPageComposesFormBesideResults` is retired and replaced
by `TestAppCSSSearchPageStacksTheFormOverTheResults` (one column, no page cap,
`minmax(` absent, form centred on `--measure-form`, no `grid-column` on the bar,
phone on the tight inset); `TestAppCSSShellIsCappedAndCentred` gains
`#main:has(> .search-page)` in the workspace exception;
`TestAppCSSMeasureLiteralsMatchTheirTokens` drops `.search-page` from the
measure-consuming surfaces (it has no width now; the form carries the measure) with
the reason in its comment. `TestAppCSSSearchResultsRowsKeepTheRowOrigins` and
`TestAppCSSAccountPagesAreOneMeasuredColumn` pass unmodified, which is the point:
the row's ports did not change and the account pages stay capped and centred.

**Geometry.** New route
`/mail/search?folder=INBOX&subject=Fixture&scope=all` (`ready:
".search-results .message-row"`, all-folders so each row carries the folder label
in the time track) with `search.subject-lane`, `search.content-fill` (wide
viewports only, per `contentFill`) and `search.content-left`; 220 metrics at 7
routes, baseline regenerated (`-update`), `-check` 220 pass / 0 fail.

**Gate.** `go build ./...` 0, `go vet ./...` 0, `go test ./internal/server/
-count=1` ok (5.2s); `cd tools/browser-smoke && go build ./...` 0, `go vet ./...`
0, `go test ./...` ok; `geometry -base http://127.0.0.1:8082 -check` exit 0 (220
pass, 0 fail). Scoped suite only: a concurrent lane shares `internal/server`
fixtures.

**Visual.** Screenshots at 1440×900, 2560×1440 and 390×844 (rendered through
`cmd/shots` with a temporary, reverted patch that pointed its `search` page at
the results query and added a 2560 viewport — the committed tool is untouched):
at both wide widths the results list runs the full window, every subject is
rendered whole (`Fixture message 049 (multipart-alternative)`), and the folder
label fits in the time track (`INBOX  Oct 6`, no clipping); at 390 the layout is
the same one-column form-over-results stack with the same five-track row and its
ellipsised subject, unchanged from before.

Not measured: hover/focus paint (the harness sends no pointer or key events), the
results at scroll depth (the shot is the whole document), and a search whose
folder labels are wider than "INBOX" — the 8rem track was kept and proven with
the fixture's own label, not with every folder name the app can write.

## Comments

**Maintainer direction (mid-ticket, before the commit).** The search results
should render **under** the search form — form on top, results beneath — not
beside it. This is the conventional mail-client search page, it gives the results
list the full window width instead of sharing it with a form column, and it keeps
the form on its measure without making the page a two-column composition. The
ticket's original premise (a wide page with the form column and the results
column side by side) is therefore superseded: the page is a workspace whose
surface is the results list, the form is the page's measured block above it, and
the workspace rule is expressed with `#main:has(> .search-page)` exactly as the
mailbox and calendar do it. The beside-layout work was not shipped.
