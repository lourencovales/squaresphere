# 08d: Remove the mailbox band; the controls join the list column

**Status:** done (code only; browser proof and geometry re-baseline owed)
**Type:** task
**Label:** ready-for-agent
**Lane:** 2.0 thesis — "One composition: every surface is a page." (chrome budget)
**Supersedes:** `08c-merge-mailbox-toolbar.md`

## Brief

08c merged the mailbox's two bars into one full-width band above `.mail-body`.
The operator rejected it: the band spanned the sidebar it had nothing to do
with, it duplicated the filter row, and it looked like a page toolbar. The
correction is not to restyle the band but to delete it:

- no band of any kind above `.mail-body`;
- the **sidebar** carries the `h1` — the loaded folder name — at the top of the
  folder list, which is also where the folder is already marked (`aria-current`
  and the selected row's ink). One indicator, one heading;
- the **list column** has one control row above the messages, inside `#mail-pane`
  and outside `#message-list`: Compose, Search, the filter's field, the filter's
  toggles, in that order, left-aligned with the field taking the spare width.

Because the row now lives inside `#mail-pane`, a message or a compose form
replacing the pane replaces the row with it — which is correct, and it is why
`templates/partials/mail.html` renders the row only in the branch where the pane
is the list, and why the `.mail:not(:has(#message-list)) .list-filters {
display: none }` rule was deleted rather than carried over.

## What landed

- `templates/partials/mail.html`: `header.mail-band panel` and
  `.mail-band-actions` deleted; the folder `h1` moved into `aside.folder-pane`
  (replacing the visually hidden "Folders" `h2`); `div.list-controls` added as
  the pane's first block, holding Compose, Search and the filter's form; the
  filter's `details.list-filters` narrowed to the toggles (the field stays on the
  row) and placed inside the form so the chips submit with it; the field carries
  `aria-label="Filter"` so its caption can fold away on a phone.
- `static/app.css`: `.mail-band`, `.mail-band h1`, `.mail-band-actions` and the
  `:has(#message-list)` presence rule deleted; `.folder-pane h1`, `.list-controls`
  and the glyph/label pair added; `.quick-filter` flattens into the row
  (`display: contents`) so the field and the toggles are row items; a new
  `@media (max-width: 44rem)` block turns Compose and Search into 44x44 glyph
  buttons and hides their words, while the field keeps the row.
- `static/icons/icon-compose.svg`, `static/icons/icon-search.svg`: the two glyphs,
  in the existing line style, painted by mask from `currentColor`.
- `internal/server/mail_band_internal_test.go` → `mail_row_internal_test.go`:
  no band in the DOM; one `h1` in the sidebar naming the folder; the control row's
  place, order and swap scopes; the actions named once at every width; the
  toggles in the form; the row drawn only with the list.
- CSS tests: the flattening/phonepair, the glyph-button shape, the field in the
  row, and the title step's new home (`mail_layout_css_test.go`,
  `mail_density_css_test.go`, `page_shell_css_test.go`, `alignment_css_test.go`,
  `surface_chrome_internal_test.go`, `history_urls_internal_test.go`).
- Render goldens re-captured (9 files, every document that draws the shell).
- `DESIGN.md`: the panel overrides and the mailbox's composition restated without
  the band, and the phone glyph pair recorded beside the action glyphs.

## Red proof

Nesting Compose inside `#message-list` (a scratch edit to
`templates/partials/message-list.html`, reverted) fails:

```
--- FAIL: TestComposeSearchAndTheFilterKeepTheirOwnTargets
    mail_row_internal_test.go:212: Compose is inside #message-list, so a refine
    replaces it and a message action drops it
```

## The phone row, by arithmetic

The row's content is the window less the page inset and the pane inset: **328px at
360×640**, **358px at 390×844**. Two 44px boxes, the toggles' `Options` summary
(~70px) and three `--space-1` gaps (12px) are 170px, leaving the field **158px at
360** and **188px at 390**: one row, no wrap, no target under the 44px floor.

## Owed (not claimed here)

1. **Browser smoke** (`tools/browser-smoke`): its BAND-FILTER check and every
   `.mail-band` / `.mail-band-actions` selector in `cmd/smoke` and `cmd/geometry`
   still describe 08c and must be rewritten to the row before the suite can pass.
2. **Geometry re-baseline** (`cmd/geometry`): a row above the panes was removed,
   so the chrome-budget numbers and `geometry-baseline.json` must be re-measured.
3. **Screenshots** at 1440×900 and 390×844 to confirm the row's left alignment
   and the phone arithmetic above.

## Acceptance (as landed)

- No band in the DOM or the sheet; the `:has()` presence rule is gone.
- One `h1`, in the sidebar, naming the loaded folder.
- One control row inside `#mail-pane` above `#message-list`: Compose, Search,
  field, toggles; Compose swaps `#mail-pane`, the filter swaps `#message-list`.
- `go build ./...`, `go vet ./...`, `gofmt -l` clean on both modules;
  `go test -count=1 ./internal/server/ ./internal/web/` green; goldens re-captured.
