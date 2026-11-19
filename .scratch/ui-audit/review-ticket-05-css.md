```
# Review — ticket 05, Angle B: static/app.css only (diff vs f1c5ac0)

## Verdict table
| # | check | verdict | measured / derived |
|---|---|---|---|
| 1 | Track lists match claim; 124px arithmetic | PASS | app.css:2020, 2026, 2034 match the sheet exactly. 348−28−16−88−0−72−20 = **124** ✓ (content box 348 = measured row 356 − 2×4px padding, messages_row_phone_css_test.go:7-10; --space-1 = 0.25rem, app.css:74; bulk = 5 gaps). Plain 156 = 348−16−88−72−16 ✓; search 148 = 348−16−72−96−16 ✓ |
| 2 | `display: contents` + desktop grid untouched | PASS | Base rule app.css:736 `display: contents`; phone override app.css:2041-2042 `display: flex` + `grid-area: glyphs`. Diff hunks confined to 728-737 and 2005-2062; desktop rules 645-648, 662-665, 778-780 byte-identical |
| 3 | Which rule the app renders | PASS | templates/partials/message-list.html:31 `{{if .Bulk}} data-bulk{{end}}`; server/messages.go:498 `Bulk: s.bulk != nil`; cmd/webmail/main.go:161 always wires `WithBulkActions` → `[data-bulk]` (0,3,0) always wins in mail view. Plain rule is NOT dead weight: it is the no-bulk-seam fallback (bulk_internal_test.go:476) and the base under search rows — search.html:7 renders `.message-rows` **without** data-bulk, so `.search-results .message-row` (0,2,0) correctly wins on columns, inheriting plain areas (5 areas = 5 columns ✓); SearchPage.Bulk always false (search.go:174-178) so no stray checkbox |
| 4 | `1rem` raggedness | PASS (recorded limitation) | Glyph cell = flex of 1rem boxes + 4px gap → 0/16/36px; subject origin shifts up to **36px (2.25rem)** between a both-glyph row and a bare one; no `min-width` mitigation (app.css:2040-2045) — consciously recorded in the ticket. Also derived: a no-glyph row still pays two 4px gaps around the empty `auto` track (8px sender→subject), reconciling the pass report's measured 14-15px gap (8px gaps + ~6px sender-track slack) |
| 5 | Separator | PASS | app.css:2052-2054: `+` combinator exempts the first row; `.message-rows`/`.message-list` declare no border; base `.message-row` is border-free (pinned by TestAppCSSPhoneRowsAreSeparated); after a `.message-divider` the `+` chain breaks and the divider's own border-bottom is the single line — no double rule; global `box-sizing: border-box` (app.css:121) keeps the 2.75rem pitch |
| 6 | Time lane | PASS | Mail phone 4.5rem (app.css:2021, 2027); search 6rem (2035); desktop 5rem/8rem untouched. "Jan 2, 2006 fills 72px" — NOT VERIFIED (needs a render) but the lane predates the diff, so no new inconsistency; search's wider lane is justified by the rendered folder label |
| 7 | Invariants | PASS | z-index exactly {2,5,10,100} (app.css:187, 2554, 2600, 2737); no `@media` added (8 pre-existing 48rem blocks, none new); zero box-shadow/transition/@keyframes/backdrop-filter/!important; sole letter-spacing (2839) pre-existing and untouched; changed declarations use var(--border)/var(--space-1); rem track literals match house style; no new radius |
| 8 | Earlier tickets intact | PASS | .panel:203, .field:218, --text-title:92, `#main` 159-165 (`width:100%; flex:1 0 auto`), footer and ticket-04 phone disclosure rules all outside the two diff hunks |
| 9 | Tidy-up | PASS | `--glyph-slot` (app.css:45) still served by 647/663/779; `.message-glyph` rules reachable through the dissolved span; no leftover two-slot declarations at ≤48rem |

**Counts: 9 PASS / 0 FAIL.** 124px reconciles. Desktop grid untouched. Plain rule unreachable in the shipped config, reachable as fallback + search base. Raggedness worst case 36px.

## Findings
- **P2 — comment inaccuracy, app.css:2012-2013 and 2045-2046.** "A row with no state glyph pays nothing there" and "the sender and the subject are one gap apart": the named `glyphs` column persists at 0 width, so two `var(--space-1)` gaps (8px) still apply. Measured gap (14-15px) confirms it. Smallest fix: reword to "nothing but the two gaps it sits between (8px)".
- **P2 — report-only, app.css:2040-2045.** The single `auto` glyph cell gives an unmitigated 0/16/36px subject-origin drift between adjacent rows (worst 36px ≈ 2.25rem). This is the tradeoff ticket 05 records rather than hides; if a later ticket restores fixed origins at phone width, a `min-width` on the cell is the lever — deliberately not acted on here.

## Verdict
**APPROVED** — CSS is correct against the claimed sheet; both findings are comment/record-level, non-blocking.
```