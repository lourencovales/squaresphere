# webmail-v1.2

Closed 2026-10-26: the everforest direction was completed — a mobile shell, the light palette, an enforced
contrast gate and an accessibility mechanism.
Full ticket bodies are in git history under `.scratch/webmail-v1.2/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-26 — Below `48rem` the mail list is two-line cards, not a five-column table, and the chrome collapses
  into a one-row bar with a native `<details>` menu.
- 2026-10-26 — The contrast gate parses both `:root` palettes out of the served stylesheet and holds an
  explicit role table (text ≥ 4.5, boundary ≥ 3.0) with `--border` the only exemption.
- 2026-10-26 — Light is everforest light under the same fitted-ink rule as dark, so controls are painted from
  tokens in both themes and light stops being legacy blue.
- 2026-10-26 — Accessibility is a persistent polite/assertive live-region pair fed by one script, plus focus
  after the four measured swap cases — not attributes added to more fragments.
- 2026-10-26 — `aria-busy`, login per-field `aria-invalid` and a visually hidden `thead` at phone width are
  deliberately absent, each for a stated reason.
- 2026-10-26 — Tagging is not part of the close: pushing a `v*` tag fires the release workflow, so it is one
  maintainer command.

## Superseded

ADR-0016's decisions that light stays blue and that the contrast gate is deferred; both are discharged here.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.2/`.

### 01-mobile-shell

**Status:** resolved · **Type:** task — Shipped: mobile shell and message list.

### 02-contrast-gate

**Status:** resolved · **Type:** task — Shipped: contrast gate and DESIGN.md drift check.

### 03-light-palette

**Status:** resolved · **Type:** task — Shipped: everforest light palette.

### 04-accessibility

**Status:** resolved · **Type:** task — Shipped: accessibility mechanism.
