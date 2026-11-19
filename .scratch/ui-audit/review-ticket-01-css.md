## Review — Ticket 01, Angle B (`static/app.css` only)

```
## Review
- Correct: (evidence below) — no issues caused by this diff.
- Finding: P2 (report-only, pre-existing, out of lane) — see below.
- Merge verdict: OK
```

# Review: Ticket 01 (page shell grammar) — Angle B, `static/app.css`

**Verdict: APPROVED** · Checks passed: **9/9** · Findings: 0 caused by the diff, 3 report-only notes.

## Verdict table

| # | Check | Result | Measured value |
|---|-------|--------|----------------|
| 1 | z-index stack exhaustive | **PASS** | Exactly **4** declarations: `10` (app.css:177, `.skip-link:focus`), `2` (:2447, `.hourgrid-day .cell-date`), `5` (:2493, `.grid-event.dragging`), `100` (:2656, `.offline-banner`). Matches the four levels pinned by `TestAppCSSDocumentsStackingOrder` (login_css_test.go:95-98). `.panel` (app.css:188-196) carries **no `z-index` and no `position`**. |
| 2 | Token placement | **PASS** | `--text-title: 1.1rem` declared **once**, at app.css:92, inside the light `:root` (block 23–95, before `@media (prefers-color-scheme: dark)` at :96). Absent from the dark `:root` (:96) and the third `:root` (:1959, phone). Six consumers, each `font-size: var(--text-title)`: `.login h1` :238, `.mail-toolbar h1` :301, `.search-toolbar h1` :364, `.page h1` :1497, `.calendar h1` :2095, `#compose-title` :2907. |
| 3 | No forbidden paint | **PASS** | Sheet-wide: `box-shadow`, `transition`, `@keyframes`, `backdrop-filter` = **0**. The diff adds none of the banned properties. One pre-existing `letter-spacing: 0.08em` on `.mode-badge` (:2752) is untouched by the diff and documented in the rule's own comment (see note N2). |
| 4 | One radius | **PASS** | The new `.panel` uses `border-radius: var(--radius)`. Every other radius in the sheet is `var(--radius)`, a `999px` pill, a `50%` dot, or a deliberate `0`. No new non-token radius introduced. |
| 5 | Token discipline in `.panel` | **PASS** | `.panel` (:188-196): `background: var(--surface)`, `border: 1px solid var(--border)`, `border-radius: var(--radius)`, `padding: var(--space-3)`. No raw rem/px in the rule; the `1px` border width matches the sheet's universal convention. |
| 6 | Measure composition | **PASS** | `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` + `margin-inline: auto` added to `.search-page` (:343-344) and `#main > .calendar:not(.confirm-delete)` (:2071-2072) — character-identical to the existing `.page` rule (:1484-1485), so it is the pinned grammar's own column, not a new width. `--shell-measure: 84rem` (:70) and the `.mail-body` tracks are untouched by the diff. The `:not(.confirm-delete)` exclusion is live: the calendar delete-confirm renders `class="calendar confirm-delete"` (partials/calendar.html:290), so the dialog keeps its own `.confirm-delete` measure instead of the page column. |
| 7 | Deleted declarations | **PASS** | All four removed paint blocks keep their layout half: `.search-form` (:371-375) keeps display/flex-direction/gap/width/max-width; `.settings fieldset` (:1419-1423) keeps `max-width: 30rem`, `margin: 0` and its pinned literal `padding: 0.75rem 1rem 1rem`; `.contact-form, .contacts-list` (:1587-1589) keep `min-width: 0`; `.filters-scripts, .filters-editor, .filters-builder` (:1666-1670) keep `min-width: 0; margin: 0`. Only `background`/`border`/`border-radius` and the transferable `padding` moved to `.panel`. |
| 8 | Typography | **PASS** | Body is 15px (app.css:128); `1.1rem` = 16.5px — the body face one step larger, per DESIGN.md:157-158, and the scale the sheet already used (`.mail-toolbar h1` and `.calendar h1` were both `1.1rem` before). The phone `.mail-toolbar h1` (:1826-1828) now carries only `margin-right: auto` — the `font-size: 1rem` override is genuinely deleted, not relocated; no other phone rule restates a title size. |
| 9 | Anything the diff broke | **PASS** | No `!important` in the file (0). No dead selectors: `.search-back` has no remaining CSS reference (renamed cleanly); `.search-toolbar`'s layout rule pre-existed and is pinned. `.search-page`'s phone inset (`--space-2`, :1853-1855) pre-existed, and the added phone rule gives the calendar the same inset (:1805-1808). No inline styles, no literal restated in the new rules. |

## Findings

No issues caused by this diff. Report-only notes (pre-existing, untouched by the diff, out of a diff-review's blocking scope):

- **N2 — P2 (pre-existing).** `static/app.css:2752` — `.mode-badge { letter-spacing: 0.08em }` contradicts DESIGN.md:172 ("spacing between letters is never adjusted by hand"). The brief's "the repo has zero today" is not accurate for this property, but the diff adds none and the rule's own comment documents it ("tracked, uppercase word (parcel §0)"). Fix if desired: one DESIGN.md exception line or a token; not this ticket's lane.
- **N3 — P2 (pre-existing).** `static/app.css:1369` — `kbd { border-radius: 4px }` remains the one undocumented non-token radius. The check asked only whether the new `.panel` introduces a non-`--radius` radius — it does not; `kbd` predates the diff and is unchanged.
- **N4 — P2 (pre-existing, recorded deviation).** `static/app.css:2645-2648` — `.calendar-form fieldset` still restates `border: 1px solid var(--border); border-radius: var(--radius); padding: var(--space-3) var(--space-4)` rather than joining `.panel`. The ticket Design's prose listed "calendar fieldsets" among the copies, but the Acceptance gate (`TestAppCSSPanelIsOneRule`) names only `.search-form`, `.contact-form`, `.contacts-list`, `.filters-editor`, `.settings fieldset`; its padding differs (`--space-3 --space-4`), and the implementer recorded the sub-view exemption in the ticket Comments ("the calendar's event form is a sub-view"). Consistent with the gate; flagged for ticket 10's route table to carry the same exemption.

## Verdict

**APPROVED** — the sheet matches the implementer's account on all nine checks; the three notes above are pre-existing and belong to other lanes (11 / 10), not to this diff.