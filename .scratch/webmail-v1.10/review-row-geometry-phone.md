## Review — commit `bc86ac5` (row geometry, phone selection column)

**Environment note:** no shell in this session, so I could not run `git show`. `watchdog_diff` reports the working tree is identical to reviewer-launch HEAD `bc86ac5` with zero deltas, so the review is of the working tree **as the commit's state**; the verdict is labelled on that basis. I could not byte-diff against parent `a01f290`; desktop-unchanged is evidenced by the pinned tests and the frozen inventory, not a direct diff.

### Correct (verified)
- **Acceptance 1** — `static/app.css:2189-2211`: inside the existing mail block of `@media (max-width: 48rem)`, `.message-row` and `.message-rows[data-bulk] .message-row` both state `1rem minmax(0, 5.5rem) auto minmax(0, 1fr) 4.5rem` / `"dot from glyphs subject time"`, and `.message-row .message-select` takes `display: none` (`app.css:2206`) — unrendered, hence out of the tab order and a11y tree.
- **Acceptance 2** — desktop rules untouched at `app.css:715-733`: the bulk row still opens `1.75rem` and names `select` (pinned by `TestAppCSSPhoneRowSpendsNoTrackOnSelection`, `messages_row_phone_css_test.go:345-356`, whose `cssRule` exact-selector match cannot be answered by the indented phone rule) and `TestAppCSSSelectionCellIsVisibleAndNarrow` (`bulk_css_test.go:37`) still pins `grid-area: select` with no `display` on the base rule.
- **Acceptance 3** — grep of the sheet: exactly eight `@media (max-width: 48rem)` blocks (1958, 1995, 2446, 2615, 3154, 3231, 3438, 3542), one breakpoint family (plus the pre-existing `prefers-color-scheme` at 95), four `z-index` values only (10 @205, 2 @2801, 5 @2866, 100 @2998), and no `filter:`, `box-shadow`, `transition:`, `@keyframes`, `backdrop-filter` or `!important` (all grep hits are comments).
- **Acceptance 4** — dot 1rem, sender `minmax(0, 5.5rem)`, glyph `auto`, time 4.5rem in every phone rule; desktop sender/time/dot tracks identical to the frozen inventory (`page_shell_css_test.go:645-650`), whose bulk-row phone literal (647) is the only inventory edit described. `search-results` keeps its own tracks.
- **Acceptance 5** — the test is honestly red-able: if the phone bulk rule were deleted, the wide `[data-bulk]` rule (specificity 0,3,0 vs 0,1,0, and later in the sheet) would win inside the query and `cssRuleInMedia` (`messages_row_phone_css_test.go:30`) would fatal "no block declaring" the selector — a silent revert cannot pass. Removing only `display: none` fails `cssValue != "none"`. The desktop half is not vacuous: `tracks[0] != "1.75rem"` and missing `"select"` area both fail on a changed desktop rule.
- **Acceptance 6** — drift untouched: subject still trails the `auto` glyph cell; nothing in the commit moves glyph geometry, and the record states lever (b) remains open ("the drift is untouched", "not fixed by (a)").

### Risk judgements requested
- **Specificity reason — correct, and the duplicate is necessary, not redundant.** The desktop `[data-bulk]` rule out-ranks `.message-row` inside the query, so a lone phone `.message-row` override would leave the bulk row at six tracks (the implementer's red-run output shows exactly that state). Both `grid-template-columns` *and* `grid-template-areas` must be restated — the wide bulk areas still name `select`, which would otherwise define two implicit columns. The duplication is commented in the sheet (`app.css:2197-2199`) and both rules are asserted identical by the test, so any rot fails loudly.
- **Co-edited tests — legitimate.** The bulk-row floors 120→150 / 88→116 (`messages_row_phone_css_test.go:199-200`) sit *below* the new measured 156/120, and the old 88 was exactly the old measurement — they moved to keep pinning "current truth minus slack", the same policy as before. The `reasonRowTrack` edit mirrors the sheet change and the ratchet checks both directions (stale entry fails). No weakening found.

### Independent reconciliation of the track arithmetic (not accepted from the table)
348 content box; after: dot 16 + sender 88 + glyph `auto`=0 + time 72 = 176 fixed, 4 gaps × 4px = 16 → subject = 348 − 176 − 16 = **156** ✓; both glyphs = 2×16 + 4 = 36 → **120** ✓. At 768: content 726 → **534 / 498** ✓. Before (six tracks, five gaps): 28+4+16+4+88+4+0+4+124+4+72 = 348 → 124 ✓. The record's "+28 track, +4 gap = 32" is the correct arithmetic and explains the ticket's 152/116 being 4px shy. 348 and 726 come from the sheet: 390 viewport − 2×8px page inset − list frame − row 2×4px padding (test constant `phoneRowContentWidth = 348`). Numbers reconcile.

### `selection.js` gap — real, judged **acceptable (recorded), not should-fix**
`static/keyboard.js:280` still dispatches `webmail:selection-toggle` for `x`; `static/selection.js:162-167` finds the row's `input[name='uid']` and calls `box.click()`, which fires on a `display: none` element, so the Set changes and `sync()` unhides the docked bar with the count and announcement (`selection.js:110-122`, bar rules `app.css:2249-2265`). So: state changes, the bar appears, and the actions on it are reachable (`;` focuses the bar). What is lost is per-row feedback — there is no `:has(input:checked)` row paint; `.message-row.selected` (`app.css:850`) is the j/k cursor, not the checkbox state. A keyboard phone can compose a selection seeing only the count. Since the ticket's whole point was to stop rendering the affordance on phones, and the path is visible-at-the-bar and recorded in the record's Residual risks, I rate it an accepted gap — but see the P2 below, because one sentence in `DESIGN.md` denies the path exists.

### Findings
- **P2 — `DESIGN.md:428-431` contradicts the shipped behaviour.** The bullet says a phone has "**no way to select a row**", but `keyboard.js`+`selection.js` keep a working keyboard path at ≤48rem, and the record itself describes it. A reader of DESIGN.md alone is told the state cannot change, which is false for hardware-keyboard users. Smallest fix: reword to "no pointer affordance; a hardware keyboard can still toggle via `x` (the bar reports the count)".
- **P2 (report-only) — the keyboard path is asserted nowhere.** The record says "Not asserted anywhere", and it is true: no test covers `webmail:selection-toggle` at phone width. A one-line JS unit/integration test asserting `sync()` unhides the bar after a programmatic click on a hidden box would keep the recorded gap honest. Not required for this ticket.

### Merge verdict: **PASS WITH FINDINGS** (two P2s; nothing blocks)

**The one thing I would fix first:** the `DESIGN.md` selection bullet's "no way to select a row" sentence — it is the only place a reader is actively misinformed, and it is a one-line edit.

---

```
## Review
- Correct: phone block states five bulk-free tracks + display:none inside the existing 48rem mail
  block (app.css:2189-2211); desktop bulk row pinned at 1.75rem/select (app.css:727-731,
  messages_row_phone_css_test.go:345-356, bulk_css_test.go:37); invariants hold (8 blocks at
  1958/1995/2446/2615/3154/3231/3438/3542, z-index 2/5/10/100 only, no banned properties);
  neighbouring tracks untouched; drift (b) untouched and not claimed fixed.
- Specificity reasoning verified correct: the [data-bulk] phone rule is necessary, not redundant —
  the wide rule (0,3,0) would win inside the query and its areas still name `select`; both rules
  are asserted identical, so the duplication fails loudly if it rots.
- Co-edited tests legitimate: floors 150/116 sit under measured 156/120, the old 88 floor equalled
  the old measurement; the reasonRowTrack edit mirrors the sheet and the ratchet checks both
  directions. No weakening found.
- Finding: P2 — DESIGN.md:428-431 says a phone has "no way to select a row"; static/keyboard.js:280
  + static/selection.js:162-167 keep a working keyboard path (programmatic click on the hidden
  checkbox → sync() unhides the docked bar with the count). Reword to "no pointer affordance".
- Finding: P2 (report-only) — the keyboard path is untested; a small test that sync() reveals the
  bar after box.click() on the hidden box would keep the recorded gap honest.
- selection.js gap judgement: acceptable, recorded — feedback exists (bar + count + announce) and
  actions stay reachable; not a should-fix given the ticket's intent.
- Independent arithmetic: 348 − (16+88+0+72) − 16 gaps = 156; − 36 both-glyph = 120; 768: 726 →
  534/498; before 348 = 28+4+16+4+88+4+0+4+124+4+72 → 124. Reconciles exactly.
- Environment note: no shell — no git show; working tree verified identical to HEAD bc86ac5 via
  watchdog_diff, so the verdict is on the commit's tree; parent-diff (a01f290) not byte-verified.
- Merge verdict: PASS WITH FINDINGS
```

REPLY (≤12 lines):

VERDICT: **PASS WITH FINDINGS** (working-tree-as-commit review; no shell, so no `git show` — `watchdog_diff` confirms the tree is exactly `bc86ac5`, parent not byte-diffed).

Findings:
- P2 `DESIGN.md:428-431` — "a phone has **no way to select a row**" is false: `static/keyboard.js:280` + `static/selection.js:162-167` still toggle via programmatic click on the `display:none` box. Reword to "no pointer affordance".
- P2 (report-only) — that keyboard path is untested anywhere; the record admits it.

Track arithmetic, recomputed from the declared tracks (not the table): 348 − (dot 16 + sender 88 + glyph 0 + time 72) − 4×4 gaps = **156**; both glyphs 2×16+4=36 → **120**; 768 content 726 → 534/498; before (six tracks, five gaps) → 124. Reconciles exactly; the ticket's 152/116 was 4px shy of one removed gap.

`selection.js` gap: **acceptable, recorded** — the bar unhides with count + announcement and its actions stay reachable (`;`), so selection remains composable; only per-row feedback is lost. Not a should-fix.

Fix first: the one DESIGN.md sentence.