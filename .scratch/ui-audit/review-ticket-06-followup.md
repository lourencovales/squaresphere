All checks complete. Final artifact below (to be persisted at `/home/claude/webmail/.scratch/ui-audit/review-ticket-06-followup.md`).

```markdown
# Review — ticket 06 fix pass (closure check, both prior reviews' findings)

## Closure table

| # | Item | Status | Evidence |
|---|------|--------|----------|
| 1 | P1 — four dead-hover instances | **CLOSED** | `.message-reply-all:hover` and `.message-forward:hover` are inside the shared boxed group itself — `button:hover, .btn-secondary:hover, .btn-danger:hover, .message-reply-all:hover, .message-forward:hover { border-color: var(--accent) }` (`app.css:3229-3235`), same single declaration, no per-surface rule. The three calendar anchors get one rule, `outline: 2px solid var(--accent); outline-offset: -2px` (`app.css:2645-2650`). Both are real rules pinned by revert-red tests: `TestAppCSSHoverIsTwoIdioms` (`state_css_test.go:84`, exact group selector lookup + `border-color: var(--accent)`) and `TestAppCSSHoverReachesTheUnderlineLessAnchors` (`state_css_test.go:131`, which also asserts all three rest rules still say `text-decoration: none`, so it cannot go stale). The followup recorded red-probe failures and per-pin revert probes. |
| 2 | Calendar step is an `outline` | **CLOSED** (both risks judged non-problems — see New concerns) | Rule is exactly as claimed (`app.css:2648-2649`); test pins both declarations. |
| 3 | P2 — primary hover step `--bg` | **CLOSED** | Token values verified: light `--bg #f4f0d9` vs `--accent #1177a6` = **4.35:1**; dark `--bg #232a2e` vs `--accent #7fbbb3` = **6.70:1** (recomputed from `app.css:25/33, 97/105` — both figures reproduce). Design verdict: acceptable (see New concerns). |
| 4 | P2 — `.grid-event` backlog | **CLOSED** | Explicitly NOT fixed and recorded as a backlog line in the ticket of record: `.scratch/webmail-v1.10/issues/06-state-primitive.md:311-314` ("Backlog, not fixed … carry it into a future ticket"). Sheet confirms `.grid-event` (div, `cursor: grab`, `app.css:2600-2615`) still has no hover rule. |
| 5 | No new token, no banned property | **CLOSED** | `internal/server/assets_test.go` is absent from the working-tree delta → `TestAppCSSTokenContrast` untouched, no new token; the new rules use only existing `--accent`/`--bg`. `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`/`!important`/`filter:` — zero CSS occurrences in `app.css` (the only `filter:` hit is prose in a comment at `:992`; the brightness-filter absence is also test-pinned at `state_css_test.go`). `letter-spacing: 0.08em` appears only on pre-existing `.mode-badge` (`app.css:2889`, documented by its own comment) — not introduced by this pass. |
| 6 | Nothing else moved | **CLOSED** | All six empty-state sites verified by both prior reviews and untouched by the fix pass; retired class strings (`search-empty`, `message-empty`, `folder-empty`, `contacts-empty`, `calendar-empty`) survive only in the deliberate absence list (`state_css_test.go:30`), scratch prose, and the pre-existing out-of-CI browser-smoke probe (already a recorded P2, out of this ticket's scope) — no test or template lingers. `z-index` exactly 4 values: 2 (2595), 5 (2655), 10 (205), 100 (2787). Outline inventory: the only *new* outline rule is the three-anchor hover group; `:focus-visible` (164), `#main:focus` (169), `.confirm-delete h2:focus` (1488), `.calendar-cell.today` (2380), `.hourgrid-day.today` (2566), `.grid-event:focus-visible` (2634) are all pre-existing. Limitation: `watchdog_diff` cannot isolate the fix-pass delta from the ticket-06 delta in the working tree, so "tickets 01-05 untouched" rests on the fix pass's own scope statement plus these spot-checks — consistent, nothing contradicts it. |

## New concerns

Both questions the brief flagged were judged and **neither is a real problem** — recorded for the audit trail:

- **Outline hover vs focus ring — sufficiently distinct, no fix needed.** Colours differ in both palettes: light `--focus #c07800` (burnt orange) vs `--accent #1177a6` (blue); dark `--focus #dbbc7f` (pale amber) vs `--accent #7fbbb3` (desaturated teal). Geometry also differs: focus is `outline-offset: 2px` (outset, `app.css:163-166`), hover is `-2px` (inset) — so the two states are distinguishable even to a hue-vague viewer by ring position alone. Edge case, report-only: on a cell-date/title that is keyboard-focused *and* hovered, the hover rule ((0,2,1)) beats the global `:focus-visible` ((0,1,0)), so the ring switches to the accent inset while hovered; it remains clearly visible and the distinction holds. No action.
- **`outline-offset: -2px` clipping/visibility — no problem.** Inset outlines draw inside the element's own border box: no clipping on `.calendar-cell .cell-date` (inline-block), `.hourgrid-day .cell-date` (absolute, `z-index: 2`), or `.grid-event .title` (an element's own `overflow: hidden` does not clip its own outline, and the ring is inside the box anyway). The ring paints over the cell background and cannot disappear. Cosmetic only: the inset ring hugs the link's line box rather than the glyph — no correction warranted.
- **`.btn-primary:hover { border-color: var(--bg) }` design verdict: acceptable.** It does read as an inner ring on the fill rather than a darkening — but inset accent rings are this sheet's established state idiom (`.calendar-cell.today`, `.grid-event:focus-visible`), and the button's outer boundary against the page is still carried by the accent fill itself (4.62:1 light / 5.74:1 dark), so it does not look like it lost its edge. The hover step is a strong 4.35/6.70:1 luminance change where the previous choice was 1.40/1.49:1, and the fill-vs-container caveat is honestly documented. No change.
- **Hover is structural only** (carried from the fix pass's own NOT MEASURED section): no hovered-state screenshot exists; every claim is rule-presence + computed ratio. The brief's Phase-0 smoke captures exist but show rest states. A browser-smoke pass with pointer events remains a sensible later confirmation, not a merge blocker for a closure check.

## Verdict

**APPROVE.** All six closure items are CLOSED; the two design questions resolve to "distinct / acceptable" with evidence. Ticket 06 may be set to `resolved`.
```

---

Verdict: **APPROVE** — ticket 06 may be set to `resolved`.
Six statuses: 1 CLOSED · 2 CLOSED · 3 CLOSED · 4 CLOSED · 5 CLOSED · 6 CLOSED (one caveat: `watchdog_diff` cannot isolate the fix-pass delta from the ticket-06 delta, so "01-05 untouched" rests on scope statement + spot-checks, all consistent).
Outline-vs-focus: **sufficiently distinct** — light orange `#c07800` vs blue `#1177a6`, dark amber `#dbbc7f` vs teal `#7fbbb3`, plus outset-2px vs inset-2px geometry; no fix needed.
`--bg` border design verdict: **acceptable** — reads as this sheet's established inset-ring idiom on the fill (4.35:1/6.70:1 verified by recomputation); the outer edge stays carried by the accent fill (4.62/5.74:1), so no lost-edge effect.
New concerns: none blocking — three non-problem analyses recorded (focus/hover collision edge case, inset-clip check, structural-only hover with no painted capture; suggest a pointer-event browser-smoke pass later, not a blocker).
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-06-followup.md` (full text above).