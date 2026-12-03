# 06: The search page is the mailbox page

**Status:** resolved
**Type:** task
**Lane:** 2.0 thesis — "One composition: every surface is a page."
**Blocked by:** 03, 04, 05
**Scope doc:** `.scratch/recon/one-composition-scope.md` §2.2 (search) and §3.3.
Recon artefacts are not committed.

## Problem, in the reader's terms

`GET /mail/search` rendered a document of its own — a second page name, a second
template, its own layout — rather than the mailbox with the results in it. The
app therefore had two answers to "what is a mail page", and the search one was
the bare shape: the reader who reached search by its form always got the page
without the folder tree because the form always posts a whole page.

## What landed

Commit **`ed4dedf`** (`search: the results page is the mailbox page`).

- `internal/server/search.go` — `handleMailSearch`'s `search`/`search-page` name
  split is gone; the route renders the mailbox shell with the search surface in
  `#mail-pane` on every entry path, through `Renderer.RenderPage`.
- `templates/partials/search-page.html` is **deleted**: the form and its results
  are one fragment, `templates/partials/search.html`, because the pane is what the
  pager and the chips replace.
- The `search-page` row is gone from the layout's surface table, the mode-bar and
  page-shell tables, the invariant table and the geometry probe's route; the
  shell's workspace exception no longer needs a search case — the mailbox releases
  it.
- The pager and the chips keep `closest .mail-pane` and gain
  `hx-select="#mail-pane" hx-swap="outerHTML"`.
- `composition_internal_test.go`: the row conforms (region `#mail-pane`
  `outerHTML`, answered with the document); divergent rows 8 → 7. A new plain-GET
  golden (query plus one result) pins the converted page.
- `internal/server/search_internal_test.go` — the full-page test names all eleven
  query parameters against the shell, so every one is asserted to survive the
  conversion.

## Acceptance, as checkable statements

- Ticket 01's `/mail/search` row passes on all three entry paths.
- All eleven query parameters round-trip through the one page.
- `search-page` no longer exists as a name, a template or a route table row.
- The pager and chips still work on both paths, through `closest .mail-pane`.

## Measurement not taken here, deliberately

Four search metrics move and the drift is **named, not absorbed**: at 1440
`search.content-left` +277px (the folder pane is beside the results now),
`search.results-fill` 67.5% → 78.5% at 1440 and 38.0% → 87.9% at 2560,
`search.subject-lane` 516px → 674px / 1794px. No baseline was rewritten in this
commit; the re-capture is a separate commit, which is why `geometry -check` is
red on `main` for these rows between here and the re-baseline.

## Deferred

- The geometry re-baseline (folded into the batch re-baseline,
  `geometry-rebaselines.md`).
- The search **heading's** alignment defect, which this conversion did not touch
  and which `f209416` then failed to fix; see
  `decision-04-search-heading-axis.md` for the full correction.

## Files touched

`internal/server/search.go`, `internal/server/search_internal_test.go`,
`templates/partials/search.html`, `templates/partials/mail.html`,
`templates/partials/search-page.html` (deleted), `internal/web/render.go`,
`internal/server/composition_internal_test.go`,
`internal/server/testdata/golden/*.html`.
