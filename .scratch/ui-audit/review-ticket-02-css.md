## Review (Angle B — `static/app.css`, ticket 02 `.field` primitive)

Method note (honest limitation): no shell in this VM, so `git diff ae86976 -- static/app.css` could not be run. Verified via the working-tree delta against reviewer HEAD (`watchdog_diff` scoped to `static/app.css`, 75+/125−), which contains exactly the described change and nothing else; the implementer states no commit/stash, so working tree = checkpoint + diff. Ancestry of `ae86976` not independently confirmed.

---

```
# Review — ticket 02, Angle B: static/app.css

Checkpoint: working tree vs HEAD, `static/app.css` only (75+/125−; no shell, so `git diff ae86976`
not run — working tree is the checkpoint+diff per the pass notes, which state no commit/stash).

## Verdict table

| # | Check | Result | Measured |
|---|---|---|---|
| 1 | `.field` genuinely one rule | PASS | 6 `.field` selectors total: `.field` (:208), `.field label` (:219), `.field--wide` (:226), `.search-more-body .field` (:406), `.settings .field` (:1436), phone `.field` (:3045). None restates margin/gap/label-size/max-width of the primitive. |
| 2 | Deletions lose behaviour | PASS w/ F1 | All margins/gaps/label sizes covered by `.field`/`.field label`; `width:100%` rules covered by column-flex stretch; `min-width:0` preserved for wrapped search fields (:408). One unaccounted interaction: F1 (margin vs container gap). |
| 3 | Token discipline | PASS | `.field`: `--space-1`, `--space-3`, `--measure-form`; label `--text-muted`. `0.9rem` is on the documented scale and pre-existed in 4 other rules (:1583, :1625, :1686, :1741) — not a new one-off (note F3). |
| 4 | Banned list | PASS | box-shadow 0, transition 0, @keyframes 0, backdrop-filter 0, !important 0, letter-spacing 1 (documented `.mode-badge` exception, :2713). |
| 5 | z-index | PASS | Exactly 4: 10 (:177 skip link), 2 (:2434), 5 (:2480), 100 (:2617). |
| 6 | One radius | PASS | 37 declarations: var(--radius) ×27, 999px ×4 (:479,:592,:1000,:1900), 50% ×2 (:667,:2116), 4px ×1 (kbd, :1376), 0 ×3 (:1968,:2714,:2738). No new value. |
| 7 | Phone rule fires | PASS (judged) | Cascade-inert by construction (base is already `column`) but deliberate: a stated guard + test anchor (`phoneRule(t, css, ".field")`), not an accident. See F2. |
| 8 | Tidy-up | PASS | No empty rules, no orphaned selectors, no `7rem` token (only 0.7rem dots :2114,:2413), retired names absent except the documented `.settings-field-error` (:1279); `search-checks`/`search-scope` sit outside `.field` rows (search-page.html:41,47) so the 0.8rem caption rule cannot collide with `.field label`'s 0.9rem. |
| 9 | DESIGN.md grammar | PASS | Tokens/ladder/measure/Do's-and-Don'ts all respected; line 198's stale `7rem` prose is ticket 11's lane. |

## Findings

- **F1 — P1 — unaccounted vertical-rhythm change on compose and search (calendar minor).**
  The deleted `.compose-field` and `.search-field` carried `margin: 0` *because* their
  containers set row rhythm: `.compose-grid { gap: var(--space-2) }` (app.css:~2884) and
  `.search-form { gap: var(--space-2) }` (app.css:~384). The primitive's
  `margin: 0 0 var(--space-3)` (app.css:212) now stacks on those gaps, so field-row spacing in
  both forms grows from one rung (0.5rem) to margin+gap (1.25rem), while the adjacent
  margin-less siblings (`.compose-format` fieldset, `.search-more`/`.search-scope`/`.search-hint`)
  keep 0.5rem — two rhythms inside one form, the exact drift class this ticket exists to end,
  now on the vertical axis. Calendar rows go 0.5rem → 0.75rem (`.calendar-form` is not a gap
  container). Not stated in the ticket or pass notes, not in the rendered measurements, and
  `TestAppCSSComposeRhythmFromTheLadder` dropped the rows that pinned the old rhythm (test
  detail is Reviewer A's lane; the CSS consequence is this one). Smallest fix: the parent makes
  and records one decision — accept the new spacing (then measure it on the compose/search
  captures and note it in the ticket), or reconcile it (drop the now-redundant container gap and
  give the margin-less siblings the primitive's rung, e.g. `.compose-format { margin: 0 0
  var(--space-3) }`).
- **F2 — P2 — phone `.field` rule (app.css:3041–3047) is cascade-inert**: the base rule is
  already `flex-direction: column`, so the declaration never changes rendering. Judged
  meaningful, not dead-by-accident: its comment states the guard intent and the acceptance test
  `phoneRule(t, css, ".field")` anchors it, so a future label column at phone width must delete
  a pinned assertion. No action.
- **F3 — P2 — skill/type-scale doc drift, out-of-file**: `.pi/skills/design/baseline-ui/SKILL.md:110`
  lists the sheet's sizes as 0.75/0.8/0.85/1/1.1 and omits 0.9rem, which the primitive makes the
  field-label step in five rules. 0.9rem already existed pre-diff, so this is not a new step —
  flag to the skill owner only.

## Verdict

**CHANGES REQUESTED** — one P1 (F1): the compose/search margin-vs-gap rhythm change is real,
diff-caused, visible in the existing captures, and neither recorded nor reconciled; everything
else is clean. Once F1 is decided (accept-and-record or reconcile), this lane is APPROVED.
```

---

Verdict: CHANGES REQUESTED (1×P1, 2×P2). `.field` is genuinely one rule — the three surviving selectors (`.search-more-body .field`, `.settings .field`, `.compose textarea`) are legitimate contextual adjustments, not renamed per-surface layout. z-index: exactly 4 (2/5/10/100). Banned: box-shadow/transition/@keyframes/backdrop-filter/`!important` all 0; letter-spacing 1 (documented `.mode-badge`). Label `0.9rem`: on the documented scale and pre-existing in 4 other rules — not a new one-off. Three most serious findings: (1) P1 — primitive margin stacks on `.compose-grid`/`.search-form` gaps, doubling row rhythm to 1.25rem with 0.5rem siblings beside it, unstated and unpinned; (2) P2 — phone `.field` rule is cascade-inert but a deliberate, test-anchored guard; (3) P2 — SKILL.md's type-scale list omits the now-canonical 0.9rem label step. Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-02-css.md`.