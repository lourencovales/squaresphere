# webmail v1.2 — the everforest design language

**Status:** resolved — all four tickets merged; the version is closed (tagging is the
maintainer's call, see below)
**Plan of record:** `docs/blueprint.json` phase `v1.2-1`;
`docs/adr/0016-ui-design-direction.md` holds the direction
**Tickets:** [`issues/01-mobile-shell.md`](issues/01-mobile-shell.md),
[`02-contrast-gate.md`](issues/02-contrast-gate.md),
[`03-light-palette.md`](issues/03-light-palette.md),
[`04-accessibility.md`](issues/04-accessibility.md)

## Why

The UI review of v1.0 (evidence: [`review.md`](review.md)) measured the running app rather
than reading it and found that the palette was not the problem: every text pair passed WCAG.
What was missing was hierarchy, mobile behaviour, and an interaction-state layer. ADR-0016
records the direction that followed, and the review's own errors (B5 retracted, B1 restated,
B2 narrowed) are recorded in its "Corrections from implementation" section because a review
that cannot be audited is not evidence.

## What shipped

| Ticket | Content |
| --- | --- |
| `01` | Mobile shell: one-row bar with a `<details>` menu, single search field with a filters disclosure, folder chip strip, two-line message cards below `48rem`, `Size`/`Flags` columns dropped, unread dot, shared `message-rows` partial, `.btn-primary`/`.btn-danger` |
| `02` | Contrast gate: both `:root` palettes parsed from the served stylesheet, an explicit role table (text ≥ 4.5, boundary ≥ 3.0), `--border` as the only exemption, plus a `DESIGN.md` frontmatter drift check |
| `03` | Light palette: everforest light with the same fitted-ink rule as dark; control rules moved out of the dark query so both themes style controls from tokens |
| `04` | Accessibility mechanism: persistent polite/assertive regions fed by `static/ui.js`, three server-rendered confirmations (message, contact, identity), `data-error-for` field-error reflection, focus after the four measured swap cases, `aria-expanded`-free native disclosures, first validation of search dates, duplicate shortcuts block removed |

## Not in v1.2

| Item | Position |
| --- | --- |
| Message / compose / settings / calendar rewrites (P2) | Phase C, undecided — see [`brief-phase-c-draft.md`](brief-phase-c-draft.md) |
| `theme-color`, manifest, icon marks | Branding ticket; all hardcode `#2b6cb0` |
| `thead` hidden at phone width | Accepted: cells self-describe; a visually-hidden thead is fiddly with a disassembled table |
| `aria-busy` | Deliberately absent: a busy region suppresses the announcements ticket `04` adds |
| Login per-field `aria-invalid` | Deliberately absent: it would undo the anti-enumeration design |
| CalDAV event colours | Still the user's own colours; remapping is undecided |
| Tagging/release | Not done here: `v1.1` was never tagged either, and pushing a `v*` tag fires the release workflow. One command for the maintainer |
