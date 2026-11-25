All six items verified against source. Writing the artifact now.

````markdown
# Review — Ticket 07 fix pass (closure check)

Scope: re-verify `.scratch/ui-audit/ticket-07-followup.md` against the findings in
`review-ticket-07-css.md` (Angle B: 1 P1 + 2 P2) and `review-ticket-07-templates.md`
(Angle A, Finding 1). Read-only; nothing executed.

| Item | Status | Evidence |
| --- | --- | --- |
| 1. P1 — reserved slot can no longer grow | **CLOSED** | `static/app.css:3177–3179` `#compose-status > * { margin: 0 }` — scoped to the slot, targets any child, not just `.error`/`.saved`. Test `TestAppCSSComposeReservedSlotsPinTheirChildren` (`internal/server/compose_css_test.go:171–198`): removal → `Fatalf` (line 178 message matches the reported red probe); scan at 183–190 fails any compose-section rule reaching into `#compose-status`/`#compose-uploading` that lacks `margin: 0` — the reported `.saved { margin-top… }` probe would fail here. "Nothing is swapped into `#compose-uploading`" verified in the template: both `hx-target`s are `#compose-status` (`compose.html:15`, `:82`); `#compose-uploading` is the indicator paragraph itself (`compose.html:74`, `class="htmx-indicator"`) and `.htmx-indicator` states `margin: 0` (`app.css:1397`). |
| 2. Re-measurement honest | **CLOSED** | 15px is empirically supported: the control run against the pre-fix build reports doc height 1262 → 1277 and slot top 1119.73 → 1134.73 (both 15px), with the reset the only difference. The collapse explanation is coherent (borderless, paddingless slot with `margin: 0` — `app.css:3165–3167` — lets a child margin collapse through the edge instead of stacking inside the box), and 15px < Angle B's ~68px rough estimate is a measured correction, not an adjustment. The self-correction is coherent: the buttons sit **above** the slot (template closes the `<form>` at `compose.html:85` before `#compose-status` at `:86`), so pass-1's actions-row Δ 0px was true pre-fix — confirmed by the control table (Save draft y 1083.73 in both builds) — and the shift only showed below the form; the pass also honestly notes the footer is fixed-position and uses document height as the measure. Method is sound: real served CSS/DOM, synthesised trigger stated as such, probe at `/tmp/t07probe` outside the repo, `tools/browser-smoke/**` untouched. |
| 3. P2 — phone height kept at 46px | **CLOSED** | Calc byte-identical at `app.css:3245` (`calc(var(--control-height-touch) - 2 * var(--space-1))`); no `2px` in any declaration (grep: only pre-existing outline/`text-decoration-thickness` literals; 3237/3239 are comment prose). Comment (3232–3239) states the resolved 46px and why: the chip rides the input's own 8px padding and 2px border; the calc subtracts padding, not the border; kept rather than gaining a literal 2px. |
| 4. P2 — stale comment | **CLOSED** | Outer comment now reads "leave it as body-ink action text that opens the picker" (`app.css:3104–3109`) and the declaration is still `color: var(--text)` (`:3117`) — they agree. Defensible against the contrast table: `contrastPairs` (`assets_test.go:73–87`) holds `--accent` to 4.5 on `--surface` only; there is no accent-on-`--surface-muted` pair, and the measured 4.15:1 on that fill is under AA for body-sized text, so body ink is the correct call and the inner comment (3125–3127) records it. |
| 5. No scaffold left behind | **CLOSED** | `grep htmx-request templates/` → no match; the only `htmx-request` hits in `static/` are the ticket-06 idiom selector (1400–1401). `static/compose.js` absent from the working-tree delta (6 tracked files, none is compose.js). No debug hook or forced-state class in the tests (the one `class="saved"` hit in `compose_css_test.go` is comment prose); no `*t07*` file anywhere in the repo. |
| 6. Nothing new broke | **CLOSED** | `::file-selector-button` declares `padding: 0; background: none; border: 0` (`app.css:3120–3124`) — no-double-frame intact, and `TestAppCSSComposeFileControlIsAControl` still pins it. `z-index`: exactly 4 (205, 2595, 2655, 2787). `@media (max-width: 48rem)`: 8 blocks, one breakpoint family (3227's is the same one pass 1 extended). `filter:`/`backdrop-filter` property absent (only comment prose). The diff touches no line before 3046 — tickets 01–06 invariants untouched; Angle B's pass-1 verification stands. No new colour token (no `--` definition in the diff; the three P2 edits are comment-only — the sole new declaration vs pass 1 is the `#compose-status > *` reset). |

## New concerns

- **P2 (minor, hardening only)** — the pin test's scan matches on the substring `margin: 0` (`compose_css_test.go:186`), so a future rule like `#compose-status > p { margin: 0 0 var(--space-1) }` or `{ margin: 0; margin-top: … }` would pass the string check while still giving the child a margin. Contrived, but if the pin is meant to be airtight, parse the margin declarations (or assert the declaration block contains no margin other than exactly `margin: 0`). Not blocking.
- No other new issues introduced by the fix pass.

## Verdict

**APPROVE.** All findings from both reviews are closed; the 15px figure and the pass's
self-correction are coherent and evidenced; no scaffold remains. **Ticket 07 may be
set to `resolved`** (the two out-of-scope notes — Angle B Finding 4 selector
duplication, Angle A Finding 2 unpinned placement override — were explicitly left
alone and are not blockers).
````

Verdict: APPROVE.
1 P1 CLOSED, 2 P2 CLOSED, honest re-measurement CLOSED, scaffold CLOSED, invariants CLOSED.
15px figure: coherent and control-backed; the self-correction (buttons above slot, Δ 0 was true pre-fix) is coherent.
No scaffold remains: no `htmx-request` in templates, compose.js untouched, probe outside the repo.
One new minor concern: the pin test's substring `margin: 0` check could pass a margin-regaining rule like `margin: 0 0 var(--space-1)` — P2 hardening, not blocking.
Ticket 07 may be set to `resolved`.
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-07-followup.md`