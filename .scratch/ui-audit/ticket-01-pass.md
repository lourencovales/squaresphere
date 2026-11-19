# Ticket 01 (page shell grammar) — implementation pass

Status: implemented, gates green, rendered half measured. Reviewer resolves the ticket's `**Status:**`.
Ticket Comments carry the full record; this is the summary.

## The grammar, one line each

- **Title token** — `--text-title: 1.1rem` on the light `:root` only; consumed by `.page h1`, `.mail-toolbar h1`, `.search-toolbar h1`, `.calendar h1`, `.login h1`, `#compose-title` (new); the phone `.mail-toolbar h1` override no longer restates a size. Chosen 1.1rem over the 22px reading because the sheet's own calendar rule and DESIGN.md ("surface headings are the body face one step larger") make 1.1rem the one step above the 15px body; the 22px ink was the browser's default h1 that `.page h1` inherited.
- **Back-nav** — `.section-back` is the only class: search's `.search-back` renamed to it and moved out of the toolbar to the first row of the page grid (its `{{.BackURL}}` href kept); the four section pages keep the pinned `sectionBackLink` markup untouched. Compose's link stays 07's.
- **Panel** — one `.panel` rule (surface / border / radius / `--space-3` padding, no z-index, no position) on search's form, contacts' form + list, filters' three fieldsets, settings' fieldsets and compose's section; the five per-surface paint+padding restatements are deleted (layout kept), login keeps `.login` with no `panel`, mail's panes and the calendar's event form take no class.
- **Measure + inset** — search and the standalone calendar join the `.page` column (`calc(--measure-form * 2 + --pane-gap)`, `margin-inline: auto`, `--space-3` inset; phone `--space-2`), so the content's left edge is one edge, not three.

## Deviation found while verifying the rendered criterion

The search heading sat inside the `.mail-toolbar` panel, so its ink started 13px right of every other heading (the panel's inline padding on top of the page inset — a second inset). The header now carries `.search-toolbar` only, so the search title is a page-column row like the others and takes the token through a new `.search-toolbar h1` rule (six title rules, the Design's five all consume the token). This is what makes the "five h1 ink edges agree within 1px" criterion satisfiable; Design's selector list assumed search's h1 was a `.mail-toolbar h1`.

## Red tests (all failed before the change)

New `internal/server/page_shell_css_test.go`:

| test | first failure |
|---|---|
| `TestAppCSSTitlesShareOneStep` | `:root declares --text-title 0 times, want exactly one` |
| `TestAppCSSPhoneKeepsTheTitleStep` | `the phone toolbar heading states its own font size` (`font-size: 1rem`) |
| `TestAppCSSPanelIsOneRule` | `app.css has no ".panel" rule` |
| `TestPageShellTemplatesNameThePanel` | 8 misses, e.g. `partials/search-page.html does not carry class="search-form panel"` |
| `TestPageShellPutsTheBackLinkAboveTheHeading` | `partials/search-page.html carries no .section-back link` |

## Co-edits (each forced by a rename above)

`settings_css_test.go` (keeps `max-width: 30rem` + `padding:`, drops border/radius, asserts the paint is gone);
`account_pages_css_test.go` (both named tests assert the class, not the block);
`calendar_grammar_css_test.go` (`.calendar h1` → token);
`search_internal_test.go`, `contacts_internal_test.go`, `identity_internal_test.go`, `settings_internal_test.go` (rendered class strings).

## Gates

- `go build ./...` — clean
- `go vet ./...` — clean
- `go test ./...` — all packages ok, incl. `tests/integration` (47.9s)
- `grep -c z-index static/app.css` = **4** (2/5/10/100; `TestAppCSSDocumentsStackingOrder` unchanged and green)
- `TestAppCSSPlacesTheSectionBackLinkOnThePageColumn`, `TestSectionPagesCarryOneWayBackToMail`, `TestAppCSSMeasureLiteralsMatchTheirTokens`, `TestAppCSSMeasureTokensMatchTheSurfaces`, `TestDesignMDMatchesAppCSS`, `TestAppCSSTokenContrast` — all unchanged and green

## Rendered half: RAN

`cmd/shots` built, so the captures were taken — against a second app instance on :8082 serving this branch's embed (the shared :8080 instance was not touched and was not restarted).

- `cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8082 -out … -pages search,calendar,settings,contacts,filters` → 40/40 captured, 0 failed, no horizontal overflow at 390/820/1440/3072.
- h1 ink **left edge at 1440×900 light: 247px on all five** (baseline was 246–248, 246–248, 246–248, 60, 60) → agrees within 0px.
- At 3072: 1063px on all five (shell still capped and centred). At 390: 8–9px on all five.
- h1 ink **height** (top of ink → baseline): 13px calendar/contacts/search, 14px filters (1px of glyph hinting); settings' band is 18px only because of the "g" descender, cap rows at 14.
- Method: band the top 400px of each PNG and read the third ink band (the first two are the back link and its underline). Panel borders (`--border` on `--bg`) fall below the ink threshold, so the numbers are glyphs, not box edges.
- Visually checked: compose now carries a panel with one inset; mail and login are unchanged apart from the login title's size.

## Unverified / residual

- Ink height is a threshold read, not a font metric: met as measured (13/13/14/13 excluding a descender), not proven exact.
- The 820px band was captured, not measured; dark-scheme captures were taken but not separately measured (the change is size/box, not colour).
- The `tools/browser-smoke` working tree is another worker's in-flight lane (`shots/` output dir, `capture_test.go`, `main.go`); nothing under `tools/` was edited here.
- `git status --porcelain` for this pass: `static/app.css`, `templates/partials/{search-page,settings,contacts,filters,compose}.html`, `internal/server/*_test.go` (+ new `page_shell_css_test.go`), and the ticket file. No `go.mod`/`go.sum`, no `DESIGN.md`, no `docs/`, nothing under `tools/`.

## For ticket 11

`--text-title = 1.1rem`. The type scale line should read that a surface heading is the body face one step larger and that every title rule consumes the token.
