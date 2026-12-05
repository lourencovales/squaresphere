# webmail-v1.8

Closed 2026-11-07: three product defects from an independent rendered-UI review of the v1.7 screenshots were
fixed — the narrow calendar grid, the inconsistent way back to mail, and an empty search that read as an error.
Full ticket bodies are in git history under `.scratch/webmail-v1.8/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-07 — Three of the review's ranked findings are product defects and in scope; the other two are not.
- 2026-11-07 — Desktop sparseness on login/mail/search/contacts is a deliberate density and branding decision
  that needs maintainer design input, not a defect.
- 2026-11-07 — The test-data look of the captures and the filters "server could not be reached" message are
  artefacts of the probe account and the dev server's closed ManageSieve port.
- 2026-11-07 — The v1.7 layout grammar and both palettes are untouched by this pass.

## Superseded

Nothing — three defects fixed within the existing stack.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.8/`.

### 01-calendar-narrow-grid

**Status:** resolved · **Type:** task — Made the calendar month/week grid readable on narrow widths.

### 02-section-back-nav

**Status:** resolved · **Type:** task — Gave every section page a consistent way back to mail.

### 03-search-empty-state

**Status:** resolved · **Type:** task — Rendered the empty search query as a neutral empty state, not an error.
