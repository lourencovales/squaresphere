# webmail-v1.7

Closed 2026-10-30: a layout grammar was codified and applied to every surface — content measures, max widths,
control sizing, spacing rhythm and desktop pane proportions.
Full ticket bodies are in git history under `.scratch/webmail-v1.7/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-30 — Comfortable density, capped: the existing spacing generosity stays and what changes is content
  measure, max widths and placement.
- 2026-10-30 — Panes are geometry only: opening a message still swaps the list pane, with no preview pane and
  no focus-model or history change beyond v1.6.
- 2026-10-30 — The grammar is enforced in `DESIGN.md` and the `baseline-ui` skill, so it is a rule rather than
  a one-off restyle.
- 2026-10-30 — Desktop-led: phone layouts keep their v1.6 shape and only inherit shared tokens.
- 2026-10-30 — The maintainer's visual review of rendered screenshots is the acceptance gate, with each
  ticket's reviewer given screenshots.

## Superseded

The per-surface local decisions on title size, panel chrome, label placement, field width and content measure.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.7/`.

### 01-layout-grammar

**Status:** resolved · **Type:** task — Shipped: layout grammar.

### 02-mail-surfaces

**Status:** resolved · **Type:** task — Shipped: mail surfaces.

### 03-compose-login

**Status:** resolved · **Type:** task — Shipped: compose and login.

### 04-calendar-surface

**Status:** resolved · **Type:** task — Shipped: calendar surface.

### 05-settings-contacts-filters

**Status:** resolved · **Type:** task — Shipped: settings, contacts, and filters.

### 06-integration-close

**Status:** resolved · **Type:** task — Shipped: integration and close.
