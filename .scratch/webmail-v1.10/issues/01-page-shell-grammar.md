# 01: Page shell grammar

**Status:** resolved
**Type:** task
**Blocked by:** (none)

The eight routes each decide their own page anatomy, and the pixels show it: two
page titles are two-thirds the size of the other titles (h1 ink 22px on
settings/contacts/filters vs 13px on search/calendar), the way back to the
mailbox is a class of its own on search, a different one on calendar/settings/
contacts/filters and absent on compose, every form surface boxes itself except
compose, and the content's left edge moves by 420px between routes (60px on
mail/search/calendar, 246–248px on settings/contacts/filters, 480px on compose)
([`../../ui-audit/visual-desktop.md`](../../ui-audit/visual-desktop.md),
"Not in the list" items 1, 2, 8; the same drift at 390px in
[`../../ui-audit/visual-phone.md`](../../ui-audit/visual-phone.md) item 5 and
"Not in the list" items 5 and 8). Nothing in the suite forbids it: every rule in
`internal/server/*_css_test.go` is a negative assertion, so a surface that
invents its own heading, gutter and container passes.

This ticket lands the grammar, not the sweep. The field primitive (02), the
pinned footer (03), each surface's own defects (04–09) and the positive gate
(10) consume it; 01 must leave each surface's layout rules in place and replace
only the four decisions named below.

## Design

- **One title step.** `:root` gains `--text-title` (a size token, not a colour,
  and declared on the light `:root` only — a token added to the
  `prefers-color-scheme: dark` block fails `TestDesignMDMatchesAppCSS`, which
  requires every dark property to be documented in DESIGN.md's `colors:` map).
  `.page h1`, `.mail-toolbar h1`, `.calendar h1`, `.login h1` and compose's
  `h2#compose-title` all declare `font-size: var(--text-title)`; the phone
  override of `.mail-toolbar h1` keeps the token instead of restating `1rem`.
  The pixel evidence does not say which of 22px or 13px ink is intended
  ([`../spec.md`](../spec.md) "Open questions" 3), so the
  implementer picks one, records it in `## Comments`, and 11 copies it into
  DESIGN.md's type scale. The pinned `.calendar h1 { font-size: 1.1rem }`
  assertion in `TestAppCSSCalendarIsInsetWithoutDoublePadding` is co-edited to
  the token.
- **One back-nav placement.** `.section-back` becomes the only back affordance:
  search's `.search-back` is renamed to it, compose gains it (07 adds compose's
  own exit link and consumes this class), and the rule keeps
  `grid-column: 1 / -1; align-self: start` with the `.calendar > .section-back`
  inline-block exception that test pins. The link stays the first row above the
  surface's h1 on every non-anonymous route; login keeps none.
- **One panel chrome.** A single `.panel` rule (background `--surface`, border
  `1px solid var(--border)`, `--radius`, `--space-3` padding) replaces the
  five copies of that declaration block now in `.search-form`, `.contact-form`,
  `.contacts-list`, `.filters-scripts`/`-editor`/`-builder` and
  `.settings`/`.filters`/`.calendar` fieldsets, and gives compose the chrome it
  lacks. The surfaces keep their own layout declarations; only paint and inner
  padding move to `.panel`. `padding` is taken off the element rule that also
  holds a layout the surface pins, so the co-edited tests below assert the class
  rather than the block.
  **The existing paint blocks are replaced, not kept** (a kept block is the
  duplication this ticket exists to remove): `.settings fieldset`,
  `.contact-form`, `.contacts-list` and the filters panels carry `panel` in the
  templates, and the three tests that pin the removed declarations are co-edited
  in the same change to assert the class instead —
  `TestAppCSSSettingsSectionPanels` (`settings_css_test.go:29-34`, keeps
  `max-width: 30rem` + `padding:` and drops the border/radius expectations),
  `TestAppCSSContactsComposesFormBesideTheBook` (`account_pages_css_test.go:68`)
  and `TestAppCSSFiltersComposesPanelsWithinTheMeasure`
  (`account_pages_css_test.go:115`). Each replaced declaration is named in the
  test diff.
- **One content measure and inset.** Every route's page column consumes an
  existing measure token (`--measure-form`, `--measure-prose` or the `.page`
  width `calc(--measure-form * 2 + --pane-gap)`) and one `--space-3` inset;
  no route states a measure or gutter literal of its own **except `.help` and
  `.settings fieldset`**, whose literal-equal-to-the-token is pinned by
  `TestAppCSSMeasureLiteralsMatchTheirTokens` (`mail_layout_css_test.go:259`) and
  `TestAppCSSMeasureTokensMatchTheSurfaces`
  (`layout_grammar_css_test.go:130`). The criterion is scoped to exclude those
  two rather than rewritten: they predate the grammar, and the two tests hold
  each literal equal to the token, so the drift they exist to catch is still
  caught. If either literal must move, both tests are co-edited in the same
  change.
- **Login is the one route without the panel class.** Login renders an
  anonymous centred card — not a page-column form surface — and `.login` already
  paints it, pinned by `TestAppCSSGivesLoginAPanel` (`login_css_test.go:45`),
  including its own `max-width: min(26rem, 100% - 2rem)`. Adding `panel`
  alongside `.login` would double-paint the same box, so login keeps `.login`
  alone and 10's per-route table records the exemption and its reason (see
  Acceptance).
- **No new stacking level.** Panels get no `z-index` and no `position`. If a
  change genuinely needs one, `TestAppCSSDocumentsStackingOrder`
  (`internal/server/login_css_test.go:85`) asserts the sheet contains *exactly*
  four `z-index` values (2/5/10/100) and that they are the ones in the header's
  `Stacking:` note, so that test and the note are updated in the same commit —
  a silent fifth value fails the gate.

## Acceptance

- New `internal/server/page_shell_css_test.go`, helper `servedStylesheet` +
  `cssRule` + `cssValue`: `TestAppCSSTitlesShareOneStep` asserts each of
  `.page h1`, `.mail-toolbar h1`, `.calendar h1`, `.login h1` contains
  `font-size: var(--text-title)` and that `:root` declares `--text-title` once.
- Same file: `TestAppCSSPhoneKeepsTheTitleStep` asserts
  `phoneRule(t, css, ".mail-toolbar h1")` contains no `font-size:` declaration.
- Same file: `TestAppCSSPanelIsOneRule` asserts `cssRule(t, css, ".panel")`
  carries the four token-based declarations, and that `.search-form`,
  `.contact-form`, `.contacts-list`, `.filters-editor` and `.settings fieldset`
  no longer restate a `background:`/`border:`/`border-radius:` paint block. The
  three tests that pin those blocks today are co-edited in the same change, as
  named in Design — the criterion is unchanged, its blast radius is listed.
- Template seam (rendered through `web.New(webmail.Templates())`, as
  `TestHelpPageRendersProseContainer` does): each of the eight routes renders
  its form panel with `class="…panel…"` — **except login**, which renders
  `.login` and no `panel` (see Design, "Login is the one route without the panel
  class"; 10's route table carries the same exemption with its reason) — and the
  `class="section-back"` anchor appears before its `<h1` on search, calendar,
  settings, contacts and filters (compose's own link is 07's criterion).
- `TestAppCSSPlacesTheSectionBackLinkOnThePageColumn`
  (`section_back_nav_css_test.go`) passes unchanged, and
  `TestAppCSSDocumentsStackingOrder` passes unchanged (still four `z-index`
  values).
- Rendered: re-capture at 1440×900 light (`tools/browser-smoke` lane) and read
  the left ink edge of the h1 off `settings-1440x900-light.png`,
  `contacts-1440x900-light.png`, `filters-1440x900-light.png`,
  `search-1440x900-light.png` and `calendar-1440x900-light.png`; all five must
  agree within 1px. Today they are 246–248, 246–248, 246–248, 60 and 60
  (`../../ui-audit/visual-desktop.md`, "Not in the list" item 8).
- Rendered: on the same re-captures, the five h1 cap heights agree within 1px
  (today 22px on three routes and 13px on two — same source, item 1).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`static/app.css`, `templates/base.html`,
`templates/partials/search-page.html`, `templates/partials/calendar.html`,
`templates/partials/compose.html`, `templates/partials/settings.html`,
`templates/partials/contacts.html`, `templates/partials/filters.html`,
`templates/partials/login.html`, `templates/partials/mail.html`,
`internal/server/page_shell_css_test.go` (new),
`internal/server/calendar_grammar_css_test.go` (co-edit),
`internal/server/settings_css_test.go` (co-edit, `TestAppCSSSettingsSectionPanels`),
`internal/server/account_pages_css_test.go` (co-edit,
`TestAppCSSContactsComposesFormBesideTheBook`,
`TestAppCSSFiltersComposesPanelsWithinTheMeasure`), `DESIGN.md` (not here — 11).

## Comments

- Pass 1 (2026-11-19). Word fix landed: Acceptance "four tests" → "three"
  (Design names three; no fourth pins a removed paint block — verified).
- Red tests first, all in new `internal/server/page_shell_css_test.go`:
  `TestAppCSSTitlesShareOneStep`, `TestAppCSSPhoneKeepsTheTitleStep`,
  `TestAppCSSPanelIsOneRule`, `TestPageShellTemplatesNameThePanel`,
  `TestPageShellPutsTheBackLinkAboveTheHeading`. Their failures before the
  change: `:root declares --text-title 0 times, want exactly one`; `the phone
  toolbar heading states its own font size` (it stated `font-size: 1rem`);
  `app.css has no ".panel" rule`; eight template misses (e.g. `partials/
  search-page.html does not carry class="search-form panel"`);
  `partials/search-page.html carries no .section-back link`.
- One title step: `--text-title: 1.1rem` on the light `:root` only (a size
  token; the dark block is untouched and DESIGN.md's `colors:` mapping is
  untouched). Consumed by `.page h1`, `.mail-toolbar h1`, `.search-toolbar h1`
  (new — see below), `.calendar h1`, `.login h1` and `#compose-title` (new
  rule in the compose section). The phone `.mail-toolbar h1` override keeps
  only `margin-right: auto`. **Size chosen: 1.1rem, recorded here for 11.**
  Reason: the sheet's own calendar rule documented `1.1rem` as "the one step
  above body the grammar's typography allows it" and DESIGN.md's Typography
  says a surface heading is "the body face one step larger" — 13px ink would be
  *smaller* than the 15px body, so the 22px reading is the drift (it was the
  browser's default h1 inherited by `.page h1`), not the intended step. The
  letters to 11: `--text-title = 1.1rem`.
- One back-nav placement: search's `.search-back` is renamed to `.section-back`
  and moved out of the toolbar header to the first row of the `.search-page`
  grid, above the heading, keeping its `{{.BackURL}}` href (it returns to the
  originating folder, not `/mail`). The four section pages keep the pinned
  `sectionBackLink` markup unchanged; `TestSectionPagesCarryOneWayBackToMail`
  and `TestAppCSSPlacesTheSectionBackLinkOnThePageColumn` pass unmodified.
  Compose's own exit link is 07's, not added here.
- One panel paint: new `/* == shared: the panel == */` `.panel` rule
  (`background: var(--surface)`, `border: 1px solid var(--border)`,
  `border-radius: var(--radius)`, `padding: var(--space-3)`; no z-index, no
  position — the sheet still has exactly four `z-index` declarations,
  2/5/10/100). The paint and inner padding were removed from `.search-form`,
  `.contact-form`/`.contacts-list`, `.filters-scripts`/`-editor`/`-builder` and
  `.settings fieldset` (that rule keeps `max-width: 30rem` and its own
  `padding`, the pinned measure literal exemption); their layout declarations
  stay. Templates name the class: `search-form panel`, `contact-form panel`,
  `contacts-list panel`, `filters-scripts|editor|builder panel`,
  `<fieldset class="panel">` and `<fieldset class="settings-identity panel">`
  in settings, and `class="compose panel"` on compose's section (it had no
  chrome). Login keeps `.login` alone with no `panel` — the documented
  exemption. The mailbox and the calendar page carry no panel class: the
  mailbox's painted surfaces are its two panes and the calendar's event form is
  a sub-view, neither is a page-column form surface.
- One content measure and inset: search and the standalone calendar now take
  the page column the account pages already use — `max-width: calc(var(--measure-form)
  * 2 + var(--pane-gap))` + `margin-inline: auto` — so a heading starts on the
  same left edge on every route instead of 186px left of the account pages'.
  The `#main > .calendar:not(.confirm-delete)` rule holds that measure, and the
  phone query gives that page the phone's one inset (`--space-2`) so the phone
  edges agree too. `.help` and `.settings fieldset` keep their documented
  literal-equals-token exemptions; no other literal was added.
- Deviation found while verifying the rendered criterion, and why: with the
  search heading inside the `.mail-toolbar` panel it sat 13px right of every
  other heading (the panel's own inline padding on top of the page inset — a
  second inset). The toolbar header now carries `.search-toolbar` only (its
  layout rule already existed and is pinned: `grid-column: 1 / -1`), so the
  search heading is a row of the page column like every other title, and
  `.search-toolbar h1` is the sixth title rule. This keeps the rendered
  criterion (1px agreement) satisfiable; Design's list of five selectors
  assumed search's h1 was a `.mail-toolbar h1`.
- Co-edits beyond "Files likely touched", each required by a rename above:
  `settings_css_test.go` (`TestAppCSSSettingsSectionPanels`: keeps
  `max-width: 30rem` + `padding:`, drops border/radius, asserts the paint is
  gone); `account_pages_css_test.go` (both named tests: the surface rules keep
  layout only, the templates name `panel`); `calendar_grammar_css_test.go`
  (`.calendar h1` consumes `var(--text-title)`); `search_internal_test.go`
  (rendered `class="search-form panel"`; the htmx-fragment ban widened to
  `class="search-form` so it still bites); `contacts_internal_test.go`
  (`class="contact-form` prefix, same reason); `identity_internal_test.go` and
  `settings_internal_test.go` (the rendered fieldset markup now names `panel`).
- Gates: `go build ./...` clean; `go vet ./...` clean;
  `go test ./...` all packages ok (incl. `tests/integration`, 47.9s);
  `grep -c z-index static/app.css` = 4.
- Rendered half: RAN (ticket 12's `cmd/shots` builds and the dev app was
  reachable; a second app instance on :8082 served this branch's embed so the
  shared :8080 instance was not disturbed). Full-page captures at 1440×900
  light (and 390, 820, 3072) via
  `cd tools/browser-smoke && go run ./cmd/shots -base http://127.0.0.1:8082
  -out … -pages search,calendar,settings,contacts,filters`, 40/40 captured, no
  horizontal overflow. Measured from the PNGs: the h1 ink left edge is 247px on
  all five routes at 1440 (was 246-248 on settings/contacts/filters and 60 on
  search/calendar), and 1063px on all five at 3072 (the shell cap still
  centres); at 390 the edges are 8-9px on all five. h1 ink height (top of ink
  to baseline) is 13px on calendar/contacts/search, 14px on filters (1px of
  glyph hinting); settings' 18px band includes the descender of "g" and its
  cap rows match at 14. Method: band the top 400px of each capture and read the
  third ink band (the first two are the back link and its underline) — the
  panels' 1px borders are `--border` on `--bg` and fall below the ink threshold,
  so the numbers are glyphs, not box edges.
- Unverified / residual: the ink-height numbers are an image threshold read,
  not a font metric, so "agree within 1px" is met as measured (13/13/14/13,
  descender excluded) rather than proven exact; the 820px band was captured but
  not measured; dark-scheme captures were taken and are pixel-identical in
  geometry by construction (the change is size/box, not colour) but were not
  separately measured. No screenshots were added to the repo.
- Pass 2 (follow-up) — review artifacts and verdicts. Angle A
  ([`../../ui-audit/review-ticket-01-tests.md`](../../ui-audit/review-ticket-01-tests.md)):
  APPROVED (with notes), 5 PASS / 1 FAIL (criterion 3, the four P2 notes below) /
  1 NOT VERIFIED (the reviewer's runtime had no exec tool, so it could not run
  `go test ./internal/server/`). Angle B
  ([`../../ui-audit/review-ticket-01-css.md`](../../ui-audit/review-ticket-01-css.md)):
  APPROVED, 9/9, zero findings caused by the diff (its three notes — `.mode-badge`
  letter-spacing, `kbd`'s 4px radius, `.calendar-form fieldset` — are
  pre-existing and belong to 10/11).
- Pass 2 — the four P2 notes are closed, each pinned by red-then-green:
  1. The deviation fix was unpinned (reverting the bar to
     `class="mail-toolbar search-toolbar"` passed every test). Landed in
     `TestPageShellTemplatesNameThePanel` (`internal/server/page_shell_css_test.go`):
     the search-page partial must carry no `mail-toolbar` substring.
  2. Search joining the page column was unconstrained. Landed in
     `TestAppCSSSearchPageComposesFormBesideResults`
     (`internal/server/mail_layout_css_test.go`): `.search-page` must state
     `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` and
     `margin-inline: auto` (a bare `var(--measure-` was not enough — an uncapped
     grid passed it).
  3. Calendar joining the page column, and its phone inset. Landed in
     `TestAppCSSCalendarIsInsetWithoutDoublePadding`
     (`internal/server/calendar_grammar_css_test.go`): the same two want-strings
     on `#main > .calendar:not(.confirm-delete)`, plus
     `phoneRule(t, css, "#main > .calendar:not(.confirm-delete)")` must contain
     `padding: var(--space-2)` — mirroring the search page's phone pin at
     `mail_layout_css_test.go:126`.
  4. Stale prose fixed (`templates/partials/search-page.html:3-4`): the comment
     said "an app bar with the way back to the mailbox"; it now says the way back
     is the page's first row, outside the header.
  Red cycle performed: all four reverts applied together (two page-column
  declaration pairs removed, the phone inset removed, `mail-toolbar` re-added to
  the header) and the three tests failed on exactly the new assertions; restored
  and all three pass. No existing assertion was weakened or deleted.
- Pass 2 — gates, in the prescribed order (`tests/integration` expunges test1's
  INBOX, so the root suite runs last and the mailbox is re-seeded after it):
  `go test ./internal/server/` exit 0 (4.6s); `gofmt -l .` exit 0 (no output);
  `go build ./...` exit 0; `go vet ./...` exit 0; `go test ./...` exit 0 (all
  packages ok, `tests/integration` 48.7s). Re-seeded immediately afterwards:
  `scripts/seed-mail.sh test1` exit 0 ("appended 50 fixture messages"), and IMAP
  `STATUS INBOX (MESSAGES 50)` — verified over IMAP, not `curl /mail` (the
  envelope cache reconciles on the page's first long-poll).
