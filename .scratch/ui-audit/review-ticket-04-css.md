All checks are complete. Here is the review artifact.

```markdown
# Review — ticket 04, Angle B: `static/app.css` (diff vs `ff1efef`)

Scope held: `static/app.css` only (4 hunks: ~999, ~1830, ~1875, ~1921). Templates/nav.js/tests read
only as cross-evidence for rule→class mapping. HEAD of this checkout is `ff1efef` (`.git/refs/heads/main`),
so the working-tree delta is exactly the ticket-04 diff (+53/−6 lines across the 4 hunks).

## Verdict table

| # | Check | Result | Measured / derived |
|---|-------|--------|--------------------|
| 1 | 200px figure reconciles arithmetically | **PASS** | At 390px, 16px root, 15px/1.5 body (22.5px lines): `.mail` pad-top 8 + `.mail-toolbar` 44 (border-box `min-height: 2.75rem`, pad `0 var(--space-2)`) + toolbar margin 8 + `.mail-body` gap 8 + `.folder-pane` ≈42 (pad 4+4, border 2, chip 22.5 line + 2.4 pad×2 + 2 border = 29.3, list pad-bottom 2.4) + gap 8 + summary row 44 (border-box) + `.list-header` margin 8 + count line 19 (`0.85rem`×1.5) + count margin 8 = **≈197px ⇒ 200px is plausible (±5px)**. Rows: 811−200 = 611px / 44px pitch = 13.9 ⇒ **13 in the footer-bounded fold, 14 raw — matches the ticket's measured 13/14**. Every component contributes; none fails to reconcile. Caveat: the 200px state requires nav.js to collapse the `<details open>`; JS-off phones show the open criteria (~180px block) — documented trade-off in the ticket. |
| 2 | Desktop unchanged | **PASS** | Only outside-query change is `.list-filters > summary { display: none }` (app.css:1005). Selector is scoped to `.list-filters`; grep of templates shows that class only in `partials/mail.html:58` — other `<details>` (`.mail-menu`, `.message-recipients`, `.message-actions-more`, `.search-more`/`.search-filters`) use different classes and are untouched. `.list-filters` has **no** other base rule anywhere (no margin/padding/border/flex), so the wrapper alters nothing above the breakpoint; with `display: none` on the summary and the template's `open` attribute, the desktop form renders exactly as before. |
| 3 | Single breakpoint stays single | **PASS** | No `@media` line added by the diff. File has exactly one query family: 8 × `@media (max-width: 48rem)` (1810, 1828, 2208, 2335, 2841, 2906, 3068, 3115) plus `prefers-color-scheme: dark` (95). No second value, no stray query. |
| 4 | Token discipline | **PASS** | All changed declarations use `--space-*`/`--control-*`/`--radius`/surface/border tokens or `0`; `border: 1px solid var(--border-control)` matches the house control edge; `cursor: pointer` allowed. No raw rem/px introduced in a changed declaration. |
| 5 | Invariants | **PASS** | `z-index` occurs exactly 4×: 10 (187), 2 (2498), 5 (2544), 100 (2681). No `box-shadow`, `transition`, `@keyframes`, `backdrop-filter`, or `!important` anywhere in the file. `letter-spacing: 0.08em` (2783) is the pre-existing `.mode-badge` rule, untouched by this diff. New rules use `var(--radius)` only; no new radius value. |
| 6 | Flex traps | **PARTIAL** | `min-width: 0` on `.folder-list` is correct and necessary (a flex item's `min-width: auto` floor would otherwise forbid the strip from shrinking); `overflow-x: auto` retained so the squeezed strip still scrolls. Toolbar `min-height: var(--control-height-touch)` is the same token used by the phone summary/controls — consistent, no conflict. **One failure: see F1 — `.quota-bar { width: 100% }` contradicts the new row layout.** |
| 7 | Earlier tickets survive | **PASS** | The diff contains only the 4 hunks above. `#main { flex: 1 0 auto; width: 100% }` (160–164), `.app-footer` (2710), `--text-title` (91), `.message-row` tracks/pitch, `.panel`/`.field`/page-column rules — none appear in the diff. |
| 8 | Tidy-up | **PASS** | No orphaned selectors or dead declarations: base `.folder-quota` (column/gap/margin-top) is fully overridden by the phone rule, not contradicted; removed literals (`0.4rem 0.5rem`, `0.25rem 0.4rem`, `0.35rem`) have no stragglers in the touched rules. Note (unchanged context, not a diff defect): touched rules retain pre-existing `0.15rem` padding-bottom literals (1914, 1942, 1962) — off-ladder but outside this diff's changed lines. |

Score: 7 PASS, 1 PARTIAL (check 6), 0 FAIL, 0 NOT VERIFIED.

## Findings

- **P1 — `.quota-bar { width: 100% }` is contradicted by the new phone row layout.**
  Location: base rule at `static/app.css:619–622` vs the diff's new `static/app.css:1945–1950`
  (`.folder-quota { flex: 0 0 auto; flex-direction: row; gap: var(--space-2); margin-top: 0 }`).
  Evidence: `width: 100%` was authored for the stacked column ("fill the width under the text"). The
  diff turns `.folder-quota` into a content-sized flex **row** (and a `flex: 0 0 auto` item of
  `.folder-pane`), so the bar's percentage now resolves against a container whose width is itself
  derived from the bar — a cyclic constraint whose outcome is engine-dependent (collapsed bar, or
  default replaced-element width inflating the quota segment). With `flex: 0 0 auto` on the quota,
  the segment never shrinks, so an inflated bar eats the strip and, if the quota's max-content
  exceeds the ~356px inner width at 390px, overflows the `.folder-pane` panel outright. The
  implementer's own record notes the smoke environment renders no QUOTA ("Quota unavailable" is the
  only rendered path), so this row is currently unexercised visually.
  Smallest fix: in the same media block add one declaration, e.g. `.folder-quota .quota-bar { flex: 0 1 8rem; width: auto }` (or drop the meter from the phone row), and verify with a
  browser-smoke shot that includes a rendered quota at 390px.
- **P2 — the "~105px of chrome" comment is not derivable from the rules it sits on.**
  Location: `static/app.css:1004` (and the mirrored comment in `templates/partials/mail.html`,
  Reviewer A's file). From the CSS, the closed criteria block costs ~44px (summary row) and the
  pane's above-rows chrome is ~79px (44 + 8 list-header margin + 19 count line + 8); open costs
  ~180px. No combination of the touched rules produces 105px. Report-only: correct or reword the
  comment in a follow-up so the recorded rationale matches the geometry.

## Verdict

**CHANGES REQUESTED** — one P1 (quota-bar width vs. the new row layout; one-declaration fix plus a
quota-present smoke shot). Everything else, including the 200px claim and desktop inertness, checks out.
```