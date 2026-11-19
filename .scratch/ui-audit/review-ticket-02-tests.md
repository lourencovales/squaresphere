## Review

**Reply (≤20 lines):**
- **Verdict: APPROVED.** 7/7 criteria PASS (3 P2 report-only notes). Diff verified: HEAD is exactly `ae86976`, so the working-tree delta == the ticket diff; `static/app.css` left to Reviewer B (read only to confirm the kept error rule).
- **Assertions pin the primitive:** PASS — `cssRule`/`phoneRule` match selectors exactly (`"\n.field {\n"`), so `.field` reads only the primitive rule; the render seam fails on *any* second class token on a field row (page_shell_field_internal_test.go:97-100), so a re-added surface rule under a new class name cannot slip through markup.
- **Token soundness:** PASS — `fieldClassSelector` requires needle `.<class>` followed by a delimiter; `-` is not a delimiter, so `.settings-field-error` is skipped, and the leading dot makes `.my-compose-field-x` unmatchable. Render side splits class attributes by whitespace (whole tokens).
- **Assertions weakened?** None dishonestly — every removed assertion pinned a rule this ticket deletes, and each has a replacement in the same change (full inventory in the artifact). One coverage gap (P2): the login input's `width: 100%`/"no padding override" checks have no test successor.
- **`.settings-field-error`:** survived both halves — `templates/partials/settings.html:84,107` (two nodes, both `role="alert"`), and `static/app.css:1279` still styles it (grouped with `.settings-error`, rule unchanged).
- **Label/id associations:** survived — every changed line is a class-attribute rename only; all `<label for>`/`id` pairs untouched, including `for="event-notes"` re-asserted in calendar_grammar_internal_test.go:55.
- **Top findings (all P2):** (1) no test now pins that the login input fills the capped panel after `.login-field input` deletion; (2) `cssRule` returns the *first* `.field` rule, so a later duplicate `.field` selector could reintroduce a label column undetected — pin `strings.Count(css, "\n.field {\n") == 1`; (3) `TestAppCSSComposeHasNoLabelColumn` uses bare substring `strings.Contains(section, ".compose-field")` instead of `fieldClassSelector` (false-alarm asymmetry, not a false pass).
- **Stale references:** none — the seven retired names exist in `internal/server` only inside the new absence-check tests, zero in templates, zero in `static/app.css`.
- **Artifact path:** `/home/claude/webmail/.scratch/ui-audit/review-ticket-02-tests.md` (returned below; no write-capable tool in this session).

---

```
# Review — ticket 02, Angle A (Go test seam + template class lists)

Scope: `git diff ae86976 -- internal/server templates` (verified: HEAD = ae869763d…, so the
working-tree delta reviewed by watchdog_diff IS the checkpoint diff). `static/app.css` read only to
confirm check 4; its review belongs to Reviewer B. Nothing was run (no `go test`), nothing edited.

## Verdict table

| # | Criterion | Verdict |
|---|---|---|
| 1 | New assertions actually pin the primitive | PASS (2 P2 notes below) |
| 2 | Absence checks are whole-token / boundary aware | PASS |
| 3 | No existing assertion weakened or deleted to make tests pass | PASS (inventory below; 1 P2 gap) |
| 4 | `.settings-field-error` exists in template AND still styled | PASS |
| 5 | Templates: renames complete, no retired class, no dual-class row, label/id intact | PASS |
| 6 | ARIA/live regions preserved | PASS |
| 7 | No stale references to retired classes | PASS |

## Findings

*(ordered by severity; no P0/P1)*

- **P2 — login input width no longer pinned by any test.**
  Location: `internal/server/compose_login_grammar_css_test.go` (TestAppCSSLoginPanelComposesFromTheGrammar,
  removed block). Evidence: the deleted assertions `".login-field input"` does not carry `padding`
  and does carry `width: 100%` have no successor — the pass notes correctly argue the flex column
  stretches the control, but that property is now asserted only by rendered-pixel evidence
  (`## Rendered`, login-390x844 width 324px), which is not a test. Smallest fix: one line in
  `TestAppCSSFieldIsOnePrimitive` or the login grammar test asserting the login input rule carries no
  `padding` override (the width fill is structural to flex; asserting it is optional).

- **P2 — a later duplicate `.field` selector could reintroduce the label column undetected.**
  Location: `internal/server/login_css_test.go:27` (`cssRule`) + `internal/server/page_shell_css_test.go:223`.
  Evidence: `cssRule` returns the *first* exact-`\n.field {\n` rule only (app.css:208); `fieldClassSelector`
  checks only the seven retired names; `TestAppCSSComposeHasNoLabelColumn` bounds the compose section
  (banner at app.css:2850 → mobile shell at 3011) only. A second `.field { display: grid;
  grid-template-columns: 7rem minmax(0, 1fr) }` dropped in, e.g., the shared or search section would
  compose into the rows and fail no test. Smallest fix: assert
  `strings.Count(css, "\n.field {\n") == 1` inside `TestAppCSSFieldIsOnePrimitive`.

- **P2 — `TestAppCSSComposeHasNoLabelColumn` checks `.compose-field` by bare substring, not by
  `fieldClassSelector` (soundness asymmetry).**
  Location: `internal/server/page_shell_css_test.go:281-286`. Evidence: `strings.Contains(section,
  ".compose-field")` would also fire on a suffix like `.compose-fields` (false alarm, not a false
  pass — the check cannot be defeated, only over-triggered; app.css currently contains none of the
  seven names anywhere). Smallest fix: reuse `fieldClassSelector(section, "compose-field")` /
  the `--wide` variant for symmetry with the sheet-wide check.

## Weakened or removed assertions

Every removal is an assertion on a rule this ticket deletes, each with replacement coverage landing
in the same change. Full inventory:

1. `internal/server/account_pages_css_test.go:102-106` (old) — `.contact-field` stacked-row block
   (display:flex / flex-direction / gap) removed; replaced by a `.contacts-search label`
   `font-size: 0.9rem` assertion. Row stacking now covered by `TestAppCSSFieldIsOnePrimitive` +
   the render seam. No net loss.
2. `internal/server/calendar_grammar_css_test.go` — `.calendar-field` four grid declarations,
   `.calendar-field-wide` `minmax(0, 1fr)`, and the phone `.calendar-field` collapse check removed;
   replaced by `calendarCSSSection` absence checks (no `7rem` token, no `.calendar-field[-wide]`
   selector) and `phoneRule(".field")` in the compose test. The phone stacking of *calendar* rows is
   no longer asserted per-surface — acceptable, the primitive's phone rule covers all rows.
3. `internal/server/compose_login_grammar_css_test.go` (TestAppCSSComposeSitsOnTheFormMeasure) —
   the per-row width loop narrowed to `.compose-grid` (`.compose-field`, `.compose-field-wide` dropped)
   and the 7rem/wide grid assertions dropped; replaced by `TestAppCSSComposeHasNoLabelColumn`, which
   asserts the absence directly.
4. Same file (TestAppCSSComposeRhythmFromTheLadder) — the two `.compose-field*` gap rows dropped;
   the phone check changed from `gap: var(--space-1)` on phone `.compose-field` to
   `flex-direction: column` on phone `.field`. Phone gap is inherited from the base rule, which the
   primitive test pins. No net loss.
5. Same file (TestAppCSSLoginPanelComposesFromTheGrammar) — `.login-field` gap/margin block and the
   `.login-field input` padding/width checks removed; the gap/margin properties are pinned on `.field`
   by the primitive test; the input width/padding checks have **no** successor → Finding P2 #1.
6. `internal/server/compose_css_test.go:45-46` (TestAppCSSStylesComposeSurface) — `"grid-template-columns"`
   and `".compose-field-wide"` dropped from the compose-section want-list (both pinned deleted rules);
   their absence is now asserted by `TestAppCSSComposeHasNoLabelColumn`. The other entries stand.
7. `internal/server/compose_internal_test.go` — helper `composeRowTag` deleted;
   `TestComposeFormGridHooks` rewired to `fieldRowTag`/`classTokens` (To/Cc/Bcc plain `.field`,
   not wide; Subject/Body `.field--wide`; `rows="12"` kept). Assertions preserved in token form,
   strictly stronger (whole tokens, not substrings).

No assertion was deleted for any rule that still exists. Nothing was weakened to make a new test pass.

## Supporting evidence per check

1. **Pinning.** `cssRule` (login_css_test.go:27) matches `"\n" + sel + " {\n"` exactly, so
   `cssRule(".field")` cannot be satisfied by `.field--wide`/`.field label`/`.search-more-body .field`;
   `TestAppCSSFieldIsOnePrimitive` requires the five declarations (page_shell_css_test.go:223-231),
   `.field label` color/size, and `.field--wide { max-width: none }`. Markup side, the seam fails on
   *any* second class token on a field row (page_shell_field_internal_test.go:97-100), so a surface
   cannot smuggle its own field-layout class back in. A re-added margin/gap/label-size rule under a
   retired name fails; under a brand-new non-row class it would not be caught by the CSS test —
   accepted per ticket wording (report-only, related to P2 #2).
   `TestAppCSSComposeHasNoLabelColumn` fails on a returned `7rem` *token* inside the compose section
   (`sectionStatesLength` keeps `.`/`-` so `0.7rem` ≠ `7rem`).
2. **Token soundness.** `fieldClassSelector` (page_shell_css_test.go:188-204): needle `.<class>`;
   match accepted only when the next byte ∈ `" \t\n,{:.(>+~*["`. `-` is not a delimiter, so
   `.settings-field-error` is skipped and the scan advances past the needle; the leading dot means
   `.my-compose-field-x` never matches `.compose-field`; suffixes (`.compose-fields`,
   `.login-fieldset`) are skipped. Render side: `renderedClassTokens` (field test :129-145) splits
   `class="…"` values by whitespace, so `settings-field-error` is one token and never equals
   `settings-field`. Implementation is a hand-rolled scan, **not** a regex and **not**
   `strings.Contains` — sound as specified.
3. See `## Weakened or removed assertions`.
4. `.settings-field-error`: `templates/partials/settings.html:84` and `:107` — both nodes present,
   each `role="alert"` with an `id` (`identity-{{.ID}}-error`, `identity-new-error`); the render seam
   counts exactly 2 (`page_shell_field_internal_test.go:110-120`). Styled: `static/app.css:1279`,
   grouped with `.message-error/.search-error/.settings-error` (`color: var(--danger);
   font-weight: 600`), rule unchanged by this diff.
5. Templates: grep of `templates/**` for all seven retired names + `settings-field[^-]` → zero hits
   besides the kept `.settings-field-error`. Renames in
   login(4)/settings(11)/contacts(3)/filters(1)/search-page(6)/compose(7)/calendar(11) rows; the
   `compose-field-body` row became `class="field field--wide"` (compose.html:50) with the textarea
   rule moved to `.compose textarea` per the pass notes (app.css side — Reviewer B's lane). No row
   carries both `.field` and a retired class (retired classes do not exist in templates). Every
   `<label for>`/`id` pair is untouched — every changed line in the templates diff is a
   class-attribute-only rename; `calendar_grammar_internal_test.go:53-56` still pins
   `<div class="field field--wide">\n<label for="event-notes">`.
6. ARIA: `role="alert"` on login error (login.html:4, unchanged context), settings error nodes, and
   compose/contacts error nodes all intact; `aria-describedby="search-text-hint"` on
   `#search-text` intact (search-page.html, unchanged context line); `role="status"` nodes
   (base.html:30,41; compose.html:68,80; contacts.html:5; remote banner) untouched; `aria-current`
   lives outside the touched files. The diff contains no line that removes or edits any
   aria/role attribute — class renames only.
7. Stale references: grep of `internal/server` for the seven names → only
   `page_shell_css_test.go:175-181` and `page_shell_field_internal_test.go:116-118` (the absence
   checks themselves, plus `.compose-field`/`.calendar-field` selector-absence lists in
   page_shell_css_test.go:281 and calendar_grammar_css_test.go:43). `static/app.css` → zero hits.
   `templates/**` → zero hits besides the kept error class. No deleted-helper stragglers
   (`composeRowTag` referenced nowhere).

## Verdict

**APPROVED** — merge-ready. The three P2 items are hardening suggestions for a follow-up pass,
none blocks: the ticket's acceptance criteria are met as written, the kept `.settings-field-error`
exception is honoured in both halves of the gate, and no label/`id` or ARIA relationship regressed.
```