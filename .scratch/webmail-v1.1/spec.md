# webmail v1.1 — the everforest design language

**Status:** open — the direction is decided (ADR-0016), ticket `01` is the only ticket
in this version
**Plan of record:** `docs/adr/0016-ui-design-direction.md`; `docs/blueprint.json` has no
`v1.1` phase yet and is reconciled when the version closes
**Sequencing:** one ticket, serially, definition-first. Ticket `01` is independent of
every other open issue.

## Why

The UI review of v1.0 (evidence: [`review.md`](review.md)) measured the app rather than
reading it: ~24 rendered pages across light/dark and desktop/phone, plus a re-render of
the proposed palette through an injected stylesheet. It found that the current palette
is **not** the problem — every text pair passes WCAG — and that the interface's real
defects are hierarchy, mobile layout, and a missing interaction-state layer.

ADR-0016 records the direction that follows: adopt **everforest** as the design
language, **dark first**, with the review's other findings as prerequisites rather than
styling polish.

## What v1.1 does

- **Ticket `01` — the everforest dark palette.** The dark token block becomes everforest
  `dark`/`medium` (13 tokens), controls are brought into the palette inside a
  dark-scoped rule block (they have no styling at all today), and `DESIGN.md` becomes
  dark-normative with today's light values kept as a labelled legacy column.

Nothing else. The light palette, `theme-color`, the manifest, the icons, all templates
and every layout rule stay byte-identical.

## What v1.1 does not do

Recorded so a reader can tell a decision from an oversight:

| Item | Position |
| --- | --- |
| Light palette → everforest | Next ticket. Six fitted inks are already measured (accent `#1177A6`, danger `#D22E33`, muted `#617061`, focus `#C07800`, plus selection/border) |
| Automated contrast gate over `static/app.css` | Deliberately deferred; the ADR's table is the interim contract |
| Mobile list, collapsing chrome (review P0) | Prerequisite work; not palette work |
| Live regions, focus-after-swap, `aria-describedby`, delete confirmation (P1) | Prerequisite work |
| Message / compose / settings / calendar rewrites (P2) | Each is its own ticket |
| `theme-color`, `manifest.webmanifest`, icon marks | Branding ticket — all four hardcode `#2b6cb0` today |
| Calendar event colours from CalDAV | External input; whether to remap them is undecided |
| In-app theme switcher | Inherent — the app follows `prefers-color-scheme` with no JavaScript (ADR-0016) |
