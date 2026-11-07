# 02: Give every section page a consistent way back to mail

**Status:** resolved
**Type:** task

The v1.7-final screenshot review (rank 3 finding): navigation is uneven. Mail
has the full app bar; the dedicated search page renders a `Back to mail` link
(`search-back` in `templates/partials/search-page.html`); but the calendar,
settings, contacts and filters pages — when opened as full pages or swapped
into the pane — show no route back to the mailbox. A user landing on
`/settings` directly has no visible way back into mail.

## Acceptance

- Calendar, settings, contacts and filters surfaces carry a consistent,
  labelled way back to the mailbox (`/mail`), styled like the search page's
  existing back link rather than a new visual invention; same markup pattern
  across all four.
- The back link works in both render contexts: as a full page (plain
  navigation to `/mail`) and when the section is swapped into `#mail-pane`
  (htx/hx attributes consistent with how the section's other links target the
  pane).
- Accessible name is explicit (not just an icon/arrow); the link is reachable
  by keyboard and follows the baseline-ui house rules.
- No route or handler changes; template + CSS only.
- Existing route tests pass unmodified; a new test pins the back link's
  presence and href on each of the four surfaces.

## Files likely touched

`templates/partials/calendar.html`, `templates/partials/settings.html`,
`templates/partials/contacts.html`, `templates/partials/filters.html`,
`static/app.css`, plus tests in `internal/server/`.

## Comments

- Implemented in commit `48a6a66` ("v1.8 ticket 02: give every section page a
  consistent way back to mail", 7 files, +131/−0) by a worker subagent (tdd,
  use-modern-go, baseline-ui, fixing-accessibility skills applied). Shared
  pattern: one `section-back` anchor — `<a class="section-back" href="/mail"
  hx-get="/mail" hx-target="#main" hx-swap="innerHTML" hx-push-url="true">Back
  to mail</a>` — as the first element of each of the four surfaces' root
  section, above the h1. Plain navigation when full-page; in-pane the htmx
  request swaps the mailbox shell in `#main` (the mail fragment *contains*
  `#mail-pane`, so targeting the pane would nest the shell inside itself),
  matching the existing logout shell-swap precedent. CSS is placement-only.
  Tests: `TestSectionPagesCarryOneWayBackToMail` (4 subtests) and
  `TestAppCSSPlacesTheSectionBackLinkOnThePageColumn`; full gate green.
- Independent review (reviewer subagent, fresh context, default model):
  **APPROVED** — all criteria PASS with evidence; the `#main`-target nesting
  argument verified against base.html/mail.html structure; a11y and
  baseline-ui clean. One report-only P2: the `.section-back` CSS comment says
  it spans "the page column" — true for the settings/contacts grids, inert
  for filters' flex `.page`; harmless. The reviewer's suggested test
  verification was run by the parent: both new tests PASS.
