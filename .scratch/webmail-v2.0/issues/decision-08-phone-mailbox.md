# Design decision 8: the phone's folder strip and filter row

**Status:** resolved (stylesheet-guarded; no browser exercised the snap)
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 8 ("Mailbox at 390×844" 2-4), committed `cb7f5b3`
**Commit:** `b748079`

## The problem

At 390×844 the folder list was a horizontal chip strip that clipped "Drafts"
mid-word with no fade, no scroll cue and nothing to suggest it scrolls; the filter
input was squeezed to ~250px between two 44px glyph buttons and truncated its
placeholder; and the filters' disclosure sat alone on the next row, reading as a
stray control.

## The ruling

The strip scrolls horizontally with a mask that fades at the edge, and snaps so a
chip is never left half-shown. The filter field takes its own full-width row under
the two glyph buttons, and the toggle disclosure is renamed and sits at the right
end of that row. **Rejected:** a native folder `<select>` below 48rem (a second
folder-navigation pattern at one breakpoint only); wrapping the chips onto a
second row (pushes the list, already below a third of the viewport, further down).

## What landed

`b748079` (`mobile: the phone's strip, filter row and month list`), below 48rem:

- the folder strip is a snap container whose chips align on its leading edge, and
  its trailing edge is a **mask** that fades the strip's own ink into the surface
  the pane already carries — no colour is named, so one rule serves both palettes
  and a clipped chip reads as "more this way";
- the list's control row is two rows of a grid instead of one wrapped flex line:
  the two 44px glyph buttons lead, the field takes the row under them, the
  disclosure closes that row at its trailing end;
- the disclosure is labelled **"Filters"** rather than "Options": it names the
  three criteria it holds. Its `<details>` behaviour, `data-filter-active` wiring
  and its Unread / Flagged / Attachments contents are unchanged.

## What was NOT measured — read this before trusting the strip

`TestAppCSSPhoneFolderStripSnapsAndFadesItsEdge` is the sheet's **declarations**,
not a measurement: `scrollWidth > clientWidth` at 390 needs a browser, and this
module's browser tooling is the separate `tools/browser-smoke` module that
`go test` does not run. There is **no smoke check for the strip**, and the folder
names the harness renders fit the 390 strip, so the overflow the rule exists for
does not occur there either — the snap and the mask are, in practice,
unexercised. Do not cite this ruling as browser-proven.

The filter row's phone shape *is* browser-checked, by `ROW-FILTER`, which had to
be rewritten at `5a97c0e` when `b748079` turned the row into two grid rows: it had
still asserted the field's top within 2px of Compose's.

## Checkable acceptance

- The strip declares snap alignment and an edge mask on its trailing side.
- Below 48rem the control row is two rows: glyph pair, then field plus the
  "Filters" disclosure at its end.
- The disclosure still opens to the three named criteria.

## Deferred

- The strip's scroll behaviour has no browser proof (above). Not filed as a
  debt anywhere; recorded here.
- §1's "INBOX printed twice" survives the phone layout in its new form (h1 plus
  selected chip). The h1 was made visually hidden at `8cac10a`, which addresses
  the painted duplication, not the chip.

## Files touched

`templates/partials/mail.html`, `static/app.css`,
`internal/server/mail_layout_css_test.go`, `DESIGN.md`,
`tools/browser-smoke/cmd/smoke/main.go` (later, `5a97c0e`).
