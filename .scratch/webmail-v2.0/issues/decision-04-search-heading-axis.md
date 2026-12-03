# Design decision 4: the search heading shares the form's axis

**Status:** resolved — **after one failed attempt**
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 4 (findings §3.2-§3.3), committed `cb7f5b3`
**Commits:** `f209416` (did not fix it), `7aa9b97` (fixed it)

## The problem

The "Search" heading sat on the pane's leading inset while the criteria form
below it was a centred column at `--measure-form`, so the page read as two
alignments stacked.

## The ruling

The heading is centred with the form panel; the results panel keeps the full pane
width. **Rejected:** one left-aligned column at the form measure (a results list
wants the pane's width); dropping the heading (the page then has no name).

## What was claimed, and what was true

`f209416` (`search: centre the heading on the form's axis`) added
`text-align: center` to the heading and a sheet-text test,
`TestAppCSSSearchHeadingSharesTheFormAxis`, which read the form's axis out of the
sheet and required the heading to be centred in the toolbar row.

**It did not fix the defect, and the test could not see that.** Measured at
1440×900 in a real Chrome at `7aa9b97`: heading centre **319.2px**, form centre
**854.0px**, delta **534.8px**. `text-align: center` centres the glyphs inside a
flex item that shrink-wraps at the row's leading edge — so the heading was
centred *within its own box*, and its box was still on the left. The test read
`text-align` and nothing about geometry, so it passed while the page was wrong.

**`7aa9b97`** replaced it with `margin-inline: auto` on the heading: after,
854.0 vs 854.0, delta **0.0px**. The guard now fails on the property that
mattered (`margin-inline` absent), quoted in that commit as "the heading is a flex
item of the row … (margin-inline: \"\")".

## The record this corrects

Earlier notes — including the v2.0 blueprint's own phase summary — attribute the
search-heading fix to `f209416`. `f209416` shipped a change that looked like the
fix, was pinned by a test that could not distinguish it from the bug, and left
the heading 534.8px off the form's axis for the rest of the design batch. The
defect was found by the v2.0 UI/UX review (`ui-ux-review.md`, item 3) and fixed
at `7aa9b97`.

## Checkable acceptance, as landed

- At 1440×900 the heading's centre and the form's centre are the same value
  (measured 0.0px delta).
- The results column keeps the pane's width.
- A test fails if the heading loses its `margin-inline` centring.

## Deferred, and not to be re-litigated

- No geometry metric was added for the heading axis, by both commits: the sheet
  test is the guard and the measurement above is the evidence. A regression would
  be caught by the property, not by a pixel baseline.
- §3.1 (search renders inside the mail shell with a redundant "Back to mail"),
  §3.3 (two widths stacked) and §3.5 ("Search" appears three times as an action)
  were outside this ruling. The duplicate back link went at `acc6726`; the rest
  stand.

## Files touched

`static/app.css`, `internal/server/mail_layout_css_test.go`, `DESIGN.md`
(`f209416`); `static/app.css`, `internal/server/mail_layout_css_test.go`
(`7aa9b97`).
