# webmail-v1.1

Closed 2026-10-26, never tagged: the everforest design language was adopted and shipped dark-first, with the
review's other findings recorded as prerequisites rather than styling polish.
Full ticket body and review are in git history under `.scratch/webmail-v1.1/`.

## Decisions

Dates are the phase's recorded dates. v1.1 has no `CHANGELOG.md` entry of its own — it was
never tagged — so 2026-10-26 is the close of the phase that records this work.

- 2026-10-26 — everforest `dark`/`medium` becomes the design language; dark ships first and the light palette
  keeps its existing blue for one release.
- 2026-10-26 — Controls are brought into the palette inside a dark-scoped rule block, `--border-control` is the
  control boundary and `--border` stays a decorative separator at its existing call sites.
- 2026-10-26 — `DESIGN.md` becomes dark-normative, with today's light values kept as a labelled legacy column.
- 2026-10-26 — Mobile layout, live regions, focus-after-swap, error association and delete confirmation are
  prerequisites of the direction, each ticketed separately, and no palette work may argue them cosmetic.
- 2026-10-26 — No in-app theme switcher: the app follows `prefers-color-scheme` with no JavaScript, so one
  source of theme truth stays.

## Superseded

The pre-everforest token block in `static/app.css` and `DESIGN.md`'s light-first framing.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.1/`.

### 01-everforest-dark

**Status:** resolved · **Type:** task — Shipped: everforest dark palette.
