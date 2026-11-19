## Review

- **F1 (P1):** CLOSED — all five rules verified in `static/app.css` (`.compose-grid`:2891 gapless, `.compose-format`:2902 rung, `.search-form`:384 gapless, grouped rule:422–426, `.search-more-body`:437 `0 var(--space-3)`, `.search-checks`:445). 1a: only `.compose-grid` children are `.field` rows, the now-runged `.compose-format`, and a `<datalist>` (display:none, no CSS rule) — no unaccounted child. 1b: none of `.search-more`/`.search-scope`/`.search-hint`/`.search-checks` also carries `.field` (search-page.html) — no stacking. 1c: `.search-more-body` children are `.field` rows and `.search-checks`, each with its own 12px bottom margin; only the inline wrap gap was kept. 1d: one authority per form, pinned by `TestAppCSSComposeRhythmFromTheLadder` (no-gap + rung) and new `TestAppCSSSearchFormSpacesItsRowsOnce`.
- **F1 measurement:** CLOSED — arithmetic checks out against `:root` (0.25/0.5/0.75rem = 4/8/12px; control 2.25rem=36px, touch 2.75rem=44px): 22+4+36+12=74, before +8=82, touch 82/90; the −8 delta matches the removed gap exactly and 390-vs-1440 differ by exactly the control-height delta.
- **Primitive singularity:** CLOSED — `strings.Count(css, "\n.field {\n") == 1` present (page_shell_css_test.go:241–243) with the verbatim claimed probe message; fails on any second literal `.field {` block.
- **Login coverage:** CLOSED — `TestAppCSSLoginFieldsTakeTheSharedControlBox` (compose_login_grammar_css_test.go:139) forbids *any* login-section `input` selector (stronger than the deleted check) and pins the column-stretch fill mechanism.
- **NoLabelColumn tightened:** CLOSED — now `fieldClassSelector(section, …)` for both names (:289–293), boundary-aware per Angle A's weakness.
- **No regressions:** z-index exactly 4 (10/2/5/100); banned properties 0; `.field` selectors exactly 6, none restating the primitive; all seven retired classes 0 hits. Tests not run (no shell) — supervisor gate: `go test ./internal/server/ ./...`.
- **Merge verdict: OK** — Status may be set to `resolved`.

---

```markdown
# Review — ticket 02 fix pass closure check (F1 + three P2s)

Bounded re-verification only; nothing re-reviewed beyond the five items. Read: the three
audit artifacts, `static/app.css` changed regions, `page_shell_css_test.go`,
`compose_login_grammar_css_test.go`, `mail_layout_css_test.go`, `search-page.html`,
`compose.html`. Tests were not run (no shell in this VM).

| # | Item | Status | Evidence / remaining problem |
|---|---|---|---|
| 1 | F1 (P1) vertical rhythm reconciled | CLOSED | All six rule changes present: `.compose-grid { display: grid }` gapless (app.css:2891), `.compose-format { margin: 0 0 var(--space-3) }` (:2902), `.search-form` gapless (:384), grouped `.search-form > .search-more / .search-scope / .search-hint { margin: 0 0 var(--space-3) }` (:422–426), `.search-more-body { gap: 0 var(--space-3) }` (:437), `.search-checks { margin: 0 0 var(--space-3) }` (:445). (a) `.compose-grid`'s only children are `.field` rows, the now-runged `.compose-format`, and a `<datalist>` (display:none, unstyled) — no child lost spacing. (b) None of the four grouped/margined elements also carries `.field` (search-page.html: `details.search-more`, `fieldset.search-scope`, `p.search-hint`, `p.search-checks`), so no margin stacking. (c) `.search-more-body`'s children are five `.field` rows plus `.search-checks`, each spacing itself by its own `--space-3` bottom margin; only the inline wrap gap (`0 var(--space-3)`) is kept — nothing relied on the lost 8px row gap, which had only stacked on those margins. (d) One spacing authority per form, test-pinned: `.compose-grid` must state no gap (compose_login_grammar_css_test.go:61–66), `.search-form` must state no gap and every non-field block the rung (TestAppCSSSearchFormSpacesItsRowsOnce, mail_layout_css_test.go:182–207). |
| 2 | F1 measurement honest | CLOSED | Stated arithmetic is internally consistent and grounded in `:root` (app.css:74–79): `--space-1` 0.25rem=4px, `--space-2` 0.5rem=8px, `--space-3` 0.75rem=12px, `--control-height` 2.25rem=36px, `--control-height-touch` 2.75rem=44px. After-pitch 22+4+36+12=74 ✓; before = same + the 8px gap = 82 ✓; at 390: 22+4+44+12=82, before 90 ✓. The −8px delta equals the removed gap at both widths, and the two predictions differ by exactly the control-height delta (44−36=8). The 22px label line box is a rendering figure not checkable here, but it cancels in the deltas and is the same term in both predictions. No number fails to add up. |
| 3 | P2 primitive singularity | CLOSED | page_shell_css_test.go:241–243 asserts `strings.Count(css, "\n.field {\n") != 1` → "app.css declares the .field row %d times, want exactly 1". Meaningful: any second literal `.field {` block makes the count 2 and fails. The claimed red-probe message matches the code's error string verbatim. (Report-only nit: the count is literal, so a differently spelled duplicate like `.field ,` would not trip it — consistent with the sheet's exact-newline rule convention; not a closure gap.) |
| 4 | P2 login coverage restored | CLOSED | `TestAppCSSLoginFieldsTakeTheSharedControlBox` + `loginCSSSection` (compose_login_grammar_css_test.go:134–167). It fails on ANY selector in the login surface section that targets `input` — strictly stronger than the deleted `.login-field input` no-padding-override check — and asserts `flex-direction: column` on `.field`, pinning the fill mechanism Angle A called structural (its "assert the width fill" was marked optional). |
| 5 | P2 NoLabelColumn tightened | CLOSED | page_shell_css_test.go:289–293 now uses `fieldClassSelector(section, "compose-field"/"compose-field-wide")` — the boundary-aware scan — replacing Angle A's bare `strings.Contains(section, ".compose-field")`; a `.compose-fields`-style suffix can no longer trip it. |

## Regressions

None found. Cheap greps on `static/app.css`: `z-index` exactly 4 (:177→10, :2440→2, :2486→5,
:2623→100); `box-shadow`, `transition`, `@keyframes`, `backdrop-filter`, `!important` — 0 hits;
`.field` selectors exactly 6 (:208, :219, :226, :407, :1442, :3052) and none restates the
primitive (flex/min-width, scroll-margin-bottom, phone column guard); all seven retired
classes (incl. `filters-field`) — 0 hits. Test changes move the right way: the compose rhythm
test now pins no-gap + the `.compose-format` rung, and the new search test pins the one-rhythm
shape. Caveat: tests were not run here (no shell); the fix pass's gate table reports all green.

## Verdict

**APPROVE** — all five items CLOSED, no regressions. Ticket 02 may be set to `resolved`.
```

Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-02-followup.md` (returned above; no write-capable tool in this session).