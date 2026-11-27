# 17: The search page is a workspace, and its result row leaves the subject no room

**Status:** open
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
