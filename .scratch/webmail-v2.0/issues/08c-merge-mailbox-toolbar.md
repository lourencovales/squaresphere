# 08c: Merge the mailbox's two bands into one

**Status:** superseded by [08d](08d-band-removed-control-row.md)

**Superseded:** the operator rejected the one-band design this ticket shipped:
the band crossed the sidebar it had nothing to do with and duplicated the filter
row. 08d removes the band, puts the folder heading in the sidebar and the
controls in the list column. Everything below is the record of what 08c did, not
the intended design.

**Type:** task
**Label:** ready-for-agent
**Lane:** 2.0 thesis — "One composition: every surface is a page." (chrome budget)
**Blocked by:** (none)
**Scope doc:** `.scratch/recon/one-composition-scope.md`, `.scratch/recon/bars-audit.md`
(both recon artefacts and not committed).

## Brief

The operator read the mailbox as having **two top bars**: the layout's app bar,
and — under it — a row carrying only the folder name, Compose and Search, with
the list's filter sitting under *that* as a third band inside the pane. Ticket
08 had already taken navigation and the session controls out of the mailbox's
own row, which left it nearly empty: a row's worth of chrome above the panes for
a title and two controls.

The fix is not to shrink the row but to stop drawing two of them. The folder
`h1`, Compose, Search and the list's criteria are **one band**, placed
full-width directly above `.mail-body`, where `.mail-toolbar` sat.

Requirements that are not open:

- the folder on screen stays the page's `h1` (`id="mail-title"`, the id
  `section.mail` names in `aria-labelledby`), and it is the **only** `h1` in the
  document — the pane's own surfaces must not add a second one for the band to
  duplicate;
- Compose and Search stay **outside `#message-list`**, so a refine does not
  rebuild them;
- exactly **one content band** above the list besides `header.app-bar`.

## The swap-scope constraint, and option A

The band sits inside `section.mail` but **outside `#mail-pane`**. That is a
contract, not a taste: a message action ("Next", "Previous", "Flag") swaps
`#mail-pane`'s innerHTML with a bare message fragment (`hx-swap="innerHTML"`), so
a band drawn inside the pane would vanish on the first of them and leave this
section's `aria-labelledby` pointing at nothing. Two scopes stay separate while
the band is visually one row:

- the quick filter, the pager and the bulk form swap `#message-list` — so
  Compose, the Search link and the filter's own field are outside that region and
  a refine cannot rebuild (or unfocus) the control that started the request;
- the pane's content swaps `#mail-pane` — so the band is outside that region too.

Option (A) is the mechanism chosen: the band lives outside `#mail-pane`, and the
filter is hidden when the list is not in the pane.

## The filter rides the band without lying about its target

Two things make the moved filter safe:

1. **Server side.** `templates/partials/mail.html` renders the
   `details.list-filters` only in the branch where the pane *is* the list
   (`{{if not .Pane}}`), so a whole-page message, compose form or confirmation
   render never carries a field aimed at a `#message-list` it does not contain.
   Pinned by `TestTheFilterIsDrawnOnlyWhileTheListIsOnScreen`, both ways.
2. **Client side.** A pane swap inserts a bare fragment, which no server render
   can see. That case is CSS:

   ```css
   .mail:not(:has(#message-list)) .list-filters { display: none; }
   ```

   It is CSS and not a script's class **because a selector is evaluated against
   the live DOM after any `innerHTML` swap** — every htmx swap re-evaluates it,
   with no event to miss and no state to forget, where a JS class would have to
   be added and removed on every swap path (refine, pager, bulk form, pane
   replace, history restore) and one missed path leaves a stray field on screen.

## What lands

- `templates/partials/mail.html`: `.mail-toolbar` → `header.mail-band panel`,
  `.mail-toolbar-actions` → `.mail-band-actions`, the `details.list-filters`
  moved out of the pane and into the band (list renders only), the pane's
  `div.list-header` deleted.
- `static/app.css`: `.mail-band`/`.mail-band-actions` take the toolbar's rules;
  the wide shape flattens the filter disclosure into the band's row
  (`display: contents` on `.list-filters` and on `::details-content`, the shape
  `.app-bar-menu` takes above its breakpoint); `.list-header` deleted; the
  `.mail:not(:has(#message-list))` rule added; the phone keeps a real
  disclosure, which takes a row of the band when open (`flex: 1 0 100%`).
- `internal/server/mail_band_internal_test.go` (new): the four band tests below.
- `internal/server/mail_layout_css_test.go`: the sheet's ladder and region
  guards follow the rename, plus
  `TestAppCSSFlattensTheBandDisclosureAndHidesItWithTheList`.
- `DESIGN.md`: the first-class surface list and its panel override now name
  `.mail-band`, and the one-row/outside-the-pane decision is recorded beside
  them.
- Rename fallout in `alignment_css_test.go`, `mail_density_css_test.go`,
  `page_shell_css_test.go`, `message_internal_test.go`,
  `surface_chrome_internal_test.go`, `history_urls_internal_test.go` —
  selector and helper renames only, no assertions weakened.
- Render goldens re-captured with `-update-render-baseline`: `mail.html`,
  `mail-messages.html`, `mail-search.html`, `mail-bulk-delete-confirm.html`,
  `mail-message-delete-confirm.html`, `compose.html`, `compose-draft.html`,
  `compose-complete.html`, `compose-draft-discard-confirm.html` (every document
  that draws the mailbox shell).

## Tests

`internal/server/mail_band_internal_test.go`:

- `TestTheMailboxDrawsOneBandAboveTheList` — exactly one `.mail-band`, it is
  `section.mail`'s own leading child, one `<header>` in the section, page order
  app bar → band → `#message-list`, and **no** `.mail-toolbar` / `.list-header`
  left to draw a second row.
- `TestTheMailboxBandLeadsWithTheFolderHeading` — on the list page *and* on a
  whole-page message: the band leads with an `h1` reading the folder on screen,
  `id="mail-title"`, named by the section, and exactly one `h1` in the document
  (the no-duplicate-`h1` clause).
- `TestComposeSearchAndTheFilterStayOutsideTheMessageList` — Compose, the Search
  link and the quick filter are inside the band and outside `#message-list`, the
  filter still targets `#message-list` for both `hx-target` and `hx-select`.
- `TestTheFilterIsDrawnOnlyWhileTheListIsOnScreen` — the filter is in the band
  with the list, and absent from a message page, which also carries no
  `#message-list` (the server's half of the presence rule).

`TestAppCSSFlattensTheBandDisclosureAndHidesItWithTheList` pins the CSS half:
the flattening, the `::details-content` reveal, the
`.mail:not(:has(#message-list)) .list-filters { display: none }` rule, and the
phone's restored disclosure.

## Red proof

Nesting Compose inside `#message-list` (a scratch edit to
`templates/partials/message-list.html`, reverted) fails:

```
--- FAIL: TestComposeSearchAndTheFilterStayOutsideTheMessageList
    mail_band_internal_test.go:161: Compose is inside #message-list, so a refine
    replaces it and a message action drops it
```

## Owed

This run landed **code only**; two checks are owed and are **not** claimed here:

1. **Browser proof** (`tools/browser-smoke`): a message round trip with the band
   in place, the filter hidden on the message and visible again — with its query
   — on returning to the list, and focus behaviour across a refine.
2. **Geometry re-baseline** (`tools/browser-smoke/cmd/geometry`): the band
   removes a row above the panes, so the chrome budget numbers and
   `geometry-baseline.json` must be re-measured rather than inherited.

## Acceptance (as landed)

- One band above the panes, no `.mail-toolbar`, no `.list-header`, one `h1`.
- Compose/Search outside `#message-list`; the filter targets `#message-list`
  alone.
- Filter drawn only while the list is on screen, by both the render and the
  `:has()` rule; the rule's reason (live-DOM evaluation after any `innerHTML`
  swap) is stated at the rule.
- `go build ./...`, `go vet ./...`, `gofmt -l .` clean;
  `go test -count=1 ./internal/server/ ./internal/web/` green; goldens
  re-captured.

## Files touched

`templates/partials/mail.html`, `static/app.css`, `DESIGN.md`,
`internal/server/mail_band_internal_test.go` (new),
`internal/server/mail_layout_css_test.go`,
`internal/server/alignment_css_test.go`,
`internal/server/mail_density_css_test.go`,
`internal/server/page_shell_css_test.go`,
`internal/server/message_internal_test.go`,
`internal/server/surface_chrome_internal_test.go`,
`internal/server/history_urls_internal_test.go`,
`internal/server/testdata/golden/*.html` (9 files),
`.scratch/webmail-v2.0/issues/08c-merge-mailbox-toolbar.md` (this file).
