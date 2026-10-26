# 01: mobile shell and message list

**Type:** task
**Status:** resolved
**Blocked by:** —
**Read first:** [`../brief.md`](../brief.md) — the seven decisions, the test constraints, and the parallel-work rules.

## Context

At 390 px the app is unusable (review A1–A3): the app bar wraps into a vertical stack, the
six-field search form is permanently open, the folder pane pushes the list below the fold,
and the message list is still a five-column table — `From` wraps to four lines, `Date`/
`Size`/`Flags` collide and clip, rows reach ~100 px. `static/app.css:334` hides two `<td>`s
and never their `<th>`s.

The review's craft findings C1 and C3 are part of the same fix, because they are the same
markup: every subject is bold for no signalling reason, `Unread` is repeated as text in every
row, and `Size` earns a column it does not deserve.

## Work

- **Shell** (`templates/partials/mail.html`, `templates/base.html` if the scripts need it):
  Compose visible with `.btn-primary`; a mobile-only `<details class="mail-menu">` containing
  the eight destinations, the identity line and the Sign out form. Desktop `<nav>` unchanged.
  Distinct `aria-label` on each.
- **Folder strip** (`templates/partials/folder-list.html`, `static/app.css`): below `48rem` the
  `<aside class="folder-pane">` renders as one horizontal scrolling strip of chips; selected
  chip uses `--selected` and `aria-current` (already emitted). Keep the visually-hidden
  heading. Above `48rem` it stays the vertical pane.
- **Search** (`templates/partials/mail.html`): one labelled `subject` field and a `<details>`
  "Filters" containing the other five inputs and the two checkboxes. Rendered `<details open>`;
  `nav.js` removes `open` below `48rem`. Keep every existing `name=` so the server contract is
  untouched.
- **List** (`templates/partials/message-list.html`, `templates/partials/search.html`,
  `templates/partials/realtime.html`, `static/app.css`): extract `{{define "message-row"}}`;
  drop the `Size` and `Flags` cells and their `<th>`s; unread gets `weight:600` and a
  `--accent` dot (`.message-unread-dot`, `aria-hidden="true"`, with the state also carried by
  the existing `unread` class); `.message-link` returns to normal weight; `.message-date` gets
  `font-variant-numeric: tabular-nums`. Below `48rem` the table renders as two-line blocks
  (sender + date on line 1, subject on line 2) with no horizontal overflow.
- **Open a message**: add htmx's scroll modifier to the message link's `hx-swap` so the opened
  message comes into view (verify the attribute against the vendored 4.0.0 runtime; do not
  invent one).
- **Buttons** (`static/app.css`): `.btn-primary` and `.btn-danger`; Compose uses primary.
  `--accent-contrast` is the ink on the accent fill.
- **nav.js** (new, `static/nav.js`, loaded in `base.html`): close the search disclosure below
  `48rem`; scroll `[aria-current="true"]` into view inside the folder strip. ~20 lines, no
  dependencies, no framework.
- **`DESIGN.md`**: document `.btn-primary`/`.btn-danger`, the two-line list below `48rem`, and
  the chip strip in `## Components`; note the single breakpoint in `## Layout`. Do not change
  the frontmatter colours.

## Scope amendment (2026-10-26, during implementation)

Dropping the `Size` and `Flags` columns invalidates two presentation assertions no ticket
owned, so ticket `01` also updates **exactly** these:

- `internal/server/messages_internal_test.go` (`TestMessageListRendersCachedRows`) — remove the
  `Size`/`Flags` header, `2.0 KB` / `512 B` and `flag-label flag-unread`/`flag-flagged`
  expectations; keep and keep asserting `class="message-row unread"`, `data-message-row`, the
  sender, the subject and the date. Add an assertion for the new unread dot and its
  `aria-hidden="true"`.
- `internal/server/search_internal_test.go` (`TestSearchRendersResultsAndSource`) — remove the
  `1.0 KB` expectation, keep the rest.

No other assertions may be weakened or removed. `internal/server/assets_test.go` still belongs
to ticket `02`.

## Do not

- Do not edit `internal/server/assets_test.go` (ticket `02` owns it).
- Do not change any token value, the dark theme, `theme-color`, the manifest or the icons.
- Do not add a second breakpoint, a client-side router, or a JS framework.
- Do not touch `compose.html`, `settings.html`, `calendar.html`, `contacts.html`,
  `message.html`, `login.html` — those are phase-C tickets.
- Do not reduce the page size: it is server config (`limits.page_size`) and cannot vary by
  viewport.

## Acceptance criteria

- **390×844**: no horizontal document overflow (`document.scrollWidth <= innerWidth`); the
  first message row starts within 260 px of the top; the table renders as two-line blocks; the
  folder strip scrolls horizontally and the selected chip is visible on load; opening a message
  scrolls it into view.
- **1440×900**: the app bar and search look as they did except for the intended changes (the
  `Size`/`Flags` columns are gone, unread is weight + dot, Compose is the primary button);
  screenshots before/after attached to the review.
- `class="message-row unread"`, `data-message-row`, `[data-message-row]` in the CSS,
  `<table class="message-table">`, `class="message-table search-table"` and
  `@media (max-width: 48rem)` all still exist (tests assert them).
- The realtime path renders the same row: a live update re-renders `message-list-body` through
  the extracted partial, and the smoke probe's realtime check still passes.
- `gofmt -l .` clean, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...` all pass.

## Verification notes

Run the app with the SQLite backend (`storage.driver = "sqlite"`, a `/tmp` path) and
`scripts/seed-mail.sh test1`, then use a throwaway copy of `tools/browser-smoke` (outside the
repo) at 390×844 and 1440×900. The main module must not gain a browser dependency.
