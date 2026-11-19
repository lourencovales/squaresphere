All evidence gathered. Here is the artifact:

```markdown
# Review — ticket 09, CSS (angle B: cap, separation, truncation, hover)

Scope: `static/app.css` diff vs HEAD (5 hunks, calendar blocks only: ~2484–2560, 2570–2600, 2732–2812).
Templates read only to confirm element identity: `templates/partials/calendar.html:126–136` — `.calendar-events` is a `<ul>`, each `.calendar-event` a `<li>`, `.title` an `<a>`, `.cell-more` an `<a>` outside the list.

## Verdict table

| # | Check | Result | Evidence |
|---|-------|--------|----------|
| 1 | Wide `nth-child(n+2)` is `display: none`; phone restores a showing value | **PASS** | `app.css:2510–2512` `display: none`; phone `app.css:2605–2607` `display: flex` — matches the base `.calendar-event` rule's own `display: flex` (`app.css:2855`), so rows re-show exactly as row 1. List semantics: `list-style: none` is already on `.calendar-events` (`app.css:2807`), and the base rule already blockified every row out of `list-item`, so `flex` restores nothing that was lost — the `<li>`/`role` markup is untouched at both widths. |
| 2 | Cap and hiding agree; is `max-height` redundant? | **PASS (with P2 note)** | Both bounds present (`app.css:2505–2506`, `2510–2512`). The `nth-child` bound is the operative one: it leaves one `<li>` ≈ 12.8px × 1.5 line + 2 × 0.1rem padding ≈ **22.4px**, under the 1.5rem (24px) cap, so `max-height` **never binds** on desktop — fully redundant, second bound. Harmless today (24px > 22.4px, and the block comment at 2495–2503 already names `nth-child` as the hiding mechanism), but it is exactly the drift pattern the brief warns about: see Finding 1. |
| 3 | Ellipsis resolves; no overflow reintroduced | **PASS** | `.title` is an `<a>` flex item → blockified, `flex: 1` (`app.css:2866`) gives a definite width, `min-width: 0` lets it shrink, so `nowrap + overflow: hidden + text-overflow: ellipsis` (`app.css:2553–2556`) resolves to a real ellipsis, not a mid-glyph clip — matches the measured `sp…` render. Removing `overflow-wrap: anywhere` from the wide rule cannot reintroduce column overflow: `nowrap` forbids soft wrapping, the `.time` is `flex: 0 0 auto` and small, the `dot`/`recur-marker` are tiny flex items, and the title shrinks to fill whatever remains. Measured 3850px → 80px week rows corroborate. |
| 4 | Separator vs single visible row; no stray border | **PASS** | `.calendar-event + .calendar-event { border-top: 1px solid var(--border) }` (`app.css:2535–2537`). Row 1 has no preceding sibling → no border. Rows 2+ match the combinator (DOM-based, not render-based) but are `display: none` → generate no box → no visible stray border. On phone all rows show and the separator works for rows 2+. |
| 5 | `.grid-event:hover` uses existing idiom; focus conflict? | **PASS** | Joins the existing inset-ring group (`app.css:2806–2811`, same `2px solid var(--accent)` + `offset: -2px` as today's cell at 2432) — the ring idiom, not a third fill/edge treatment; comment correctly rules out a fill against `--surface-muted`. No real conflict with `.grid-event:focus-visible` (`app.css:2795–2797`, offset 1px): same colour/width ring; when both states apply the later hover rule wins the offset (−2px vs 1px) but the focus indication stays visible and inset — see Note N1. |
| 6 | Invariants | **PASS** | `z-index` exactly 4: 10 (`:205`), 2 (`:2756`), 5 (`:2821`), 100 (`:2953`). All `@media` are the one 48rem family (8 blocks, all `max-width: 48rem`; one `prefers-color-scheme`); diff adds rules only inside the existing 2570 block. No `filter:` declaration (only prose/class names), no `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`/`!important`. `letter-spacing` only at `:3055` (pre-existing mode-badge, outside this diff). Values are tokens: `1px solid var(--border)`, `var(--accent)`; no new colour token, no new radius (`--radius` at `:51` untouched). |
| 7 | Tickets 01–08 intact | **PASS** | Diff touches only calendar blocks; `.panel` (`:221`), `.field` (`:263`), `--text-title` (`:92`), `#main` (`:177`, `2314`), `.app-footer` (`:2982`), phone disclosures (`:1057`, `:2025`), hourgrid (`:2666–2690`), `.filters-rule` (`:1818`), compose (`:3236`) all present and outside every hunk. |
| 8 | Tidy-up | **PASS (with P2 note)** | `overflow-wrap` fully removed from the wide rule — no orphan. No now-dead rule left behind. Phone `.title` override does not reset the wide rule's `overflow: hidden`/`text-overflow` — inert under `white-space: normal`, see Finding 2. |

**PASS 8 / FAIL 0 / NOT VERIFIED 0.** (Could not run a browser — measured values in the brief are taken as given and are consistent with the derived geometry: 22.4px row < 24px cap; 5rem pitch = day line + one row + count.)

## Findings

1. **P2 — Redundant second cap.** `static/app.css:2505–2506` (`max-height: 1.5rem; overflow: hidden`) never binds: the `nth-child(n+2)` hiding at 2510–2512 leaves a single ≈22.4px row, so the 24px cap clips nothing, and the phone must undo both pairs (2600–2607) for a bound that does no work. Two bounds on one quantity is where drift starts — if the pitch changes and someone retunes `max-height` alone, the cell silently clips a mid-glyph line the `nth-child` rule had already prevented. Smallest fix: keep the `nth-child` bound as the single mechanism — delete the `max-height`/`overflow` pair and the matching `max-height: none; overflow: visible` phone reset. If the author prefers a belt, add "not the operative bound; `nth-child(n+2)` below does the hiding" is already in the comment, so no change is strictly required. Non-blocking.
2. **P2 — Phone title override leaves the wide rule's clip machinery in place.** `static/app.css:2619–2622` restores `white-space: normal; overflow-wrap: anywhere` but not `overflow: hidden` / `text-overflow: ellipsis` (2554–2555), which remain applied on phone — inert today (wrapped lines never overflow the inline axis, and the auto-height box contains its lines), but a future edit to the wide title rule would silently leak onto the stacked cell. Smallest fix: add `overflow: visible` to the phone override, or delete it on the wide side and scope `text-overflow` to the one rule. Non-blocking.

Notes (no fix required):
- **N1** — When `.grid-event` is both focused and hovered, the hover rule (`:2806–2811`) wins `outline-offset` (−2px) over `focus-visible`'s 1px (`:2795–2797`). Same 2px accent ring either way; focus stays visible and inset. Cosmetic only.

## Verdict

**APPROVED** — with the two P2 tidy-ups recommended before or with the next ticket 09 follow-up; neither blocks merge.
```

---

**Verdict: APPROVED** (8 PASS / 0 FAIL / 0 NOT VERIFIED; 2 P2 findings, both non-blocking).

- **Bounds:** yes, redundant — `nth-child(n+2)` does all the hiding; the 1.5rem `max-height` never binds (one visible row ≈ 22.4px < 24px) and the phone must undo both pairs. Recommend collapsing to the single bound.
- **Ellipsis:** resolves — `.title` is a blockified flex item with `flex: 1` + `min-width: 0`, so the width is definite; removing `overflow-wrap: anywhere` cannot reintroduce overflow under `nowrap`.
- **Separator:** behaves — row 1 has no preceding sibling, and hidden rows 2+ generate no box, so no stray border.
- **`.grid-event:hover`:** joins the existing inset accent-ring idiom (today's cell / `cell-date:hover`), no fill; no real conflict with `:focus-visible` (same ring, offset difference only when both active).
- **z-index:** exactly 4 (2/5/10/100); all other invariants clean.
- **Most serious findings:** (1) redundant double cap on the events list, (2) phone title override leaves `overflow: hidden`/`text-overflow` unrestored from the wide rule.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-09-css.md`