## Review — Ticket 10 test rigour (new content in `internal/server/page_shell_css_test.go` from the `cssDeclaration` type onward, plus the `compose_css_test.go` pin)

```
## Review
- Correct: TestRawLengthScanReportsWhatItClaims (page_shell_css_test.go:1079) is a genuine
  two-direction proof of the scanner: five `want=nil` cases (unitless zero, `1px`, `50%`/`100dvh`/
  `72ch`, the `@media` condition, `:root`, the inventoried `.field label`/`.search-chip` triples)
  fail if the scanner over-reports, and four `want≠nil` cases (injected `0.4rem`, signed `-2px`,
  unlisted `999px`) fail if it under-reports. The ratchet cannot pass by reporting everything or
  nothing. The digit-tail guard (`statesRawLength`, :401) correctly reads `999px` once and not as
  `99px`, and reads `-2px` as one signed literal. `cssDeclarations` correctly skips nested `:root`
  blocks (app.css:96, :2203 are inside at-rules; the stack top is the innermost selector) and the
  `@`-prelude guard keeps `48rem` out of the values. `declaredValue` handles all four real forms:
  `margin: 0` → ("0", true); `margin: 0 0 var(--space-1)` → fails both the reset and the child
  loop (P12 verified plausible against the format strings); `margin: 0px` → fails (stricter than
  the old substring, which passed it); no `margin` → ("", false), which fails the reset check and
  passes the child loop. The relaxation is correct: `#compose-status > *` (app.css:3343,
  ID specificity 1-0-0) zeroes every child that states no margin of its own, and any ID-scoped
  child rule is textually caught by the `#compose-status ` filter. Red probes P8/P9/P10/P11/P13/P16
  all trace to live code paths whose format strings match the quoted messages; P12 fires both
  messages because the reset selector `#compose-status > *` itself contains `#compose-status `.
  Failure messages throughout name the defect and its consequence ("…so a swapped-in paragraph's
  UA margin collapses through the slot and grows the reserved track"); no bare value without a
  why. Go quality: `strings.Lines`, range-over-int, `slices` — all ≤ Go 1.27; map iterations
  (rawLengthAllowlist, rules, templateClassTokens) only produce order-independent errors; no
  time/random/flake source; `t.Context()` correctly unneeded; `gofmt -l` reported clean.
  Templates the tables name exist (`partials/{login,mail,search-page,compose,calendar,settings,
  contacts,filters}.html`), wrappers carry their class on one line, and mail.html has no
  `class="field"` (consistent with its `noFields` reason).

- Finding: P1 — the new child-margin check *regresses* against longhand spellings.
  Location: `page_shell_css_test.go` `declaredValue` (~:1160) used in
  `compose_css_test.go:188` (`declaredValue(decls, "margin")`).
  Evidence: it reads only the `margin` property, but the sheet's in-house style already writes
  vertical margins as longhands (`margin-bottom: var(--space-3)` app.css:361,
  `margin-top: var(--space-2)` app.css:663, `margin-inline:` app.css:181). The old substring form
  flagged a child rule stating `margin-top: var(--space-1)` (no "margin: 0" substring); the new
  form returns `ok=false` and passes it — the reserved track can grow again through exactly the
  mutation the pin exists to stop, so "strictly stronger" does not hold.
  Fix (smallest): in the child loop, treat any vertical margin spelling as the margin — e.g.
  check the property set {"margin", "margin-top", "margin-bottom", "margin-block-start",
  "margin-block-end"} (or prefix-match "margin" and accept the stricter false positives on
  margin-left/right), reporting the found property's value.

- Finding: P1 — `TestEveryRouteRendersTheShellPrimitives` passes silently on an empty table.
  Location: `shellRoutes()` / the test at page_shell_css_test.go:646.
  Evidence: the loop is the only consumer of `shellRoutes()`; emptying it (or a botched merge
  deleting rows) compiles and passes with zero subtests, and the file deliberately has no
  "every template is in the table" counterpoint to notice.
  Fix: at the top of the test, `routes := shellRoutes(); if len(routes) == 0 { t.Fatal("the
  shell route table is empty; the positive gate has nothing to assert") }` — optionally pin the
  expected count (8) so silent row deletion fails too.

- Finding: P2 — `templateClassTokens` has no zero-match guard. If both `fs.Glob` patterns
  (`*.html`, `partials/*.html`) matched nothing, the real-sheet half of
  `TestTemplateFieldClassesAreThePrimitive` would no-op while its fail-path table still passed.
  Indirectly guarded today (`readTemplate` fatals on the named partials elsewhere in the file),
  but the test itself cannot say the scan saw anything. Fix: fail when `len(names) == 0`.

- Finding: P2 — the ratchet never proves its inventory still matches the sheet. Nothing asserts
  a `rawLengthAllowlist` entry corresponds to a served declaration, so a stale entry (or a parse
  change that stops matching values) rots silently; and if `cssDeclarations` ever returned
  nothing for the served sheet, `TestAppCSSRawLengthsAreAllowlisted` would pass vacuously
  (soundness today is intact — a stale key excuses nothing, since the key carries
  selector+property+value). Fix (one loop): for every allowlist key, require a matching
  declaration among `cssDeclarations(servedStylesheet(t))`; this also makes an empty/failed parse
  fail loudly, killing both traps at once.

- Finding: P2 — `checkPanel`'s exemption side reads only the first line of the template
  (`templateWrapper`) and its first class attribute; an opening tag wrapped onto two lines would
  evade the "wrapper carries .panel as well as its exemption" check (login alone has the blanket
  `strings.Contains(body, "panel")` from the pre-existing panel test). Report-only: today every
  wrapper's class sits on one line, so the check is live, not vacuous.

- Finding: P2 — asymmetry: `checkPanel` fails a row that sets both `panel` and `exempt`, but
  `checkFieldRows` has no mirror for a row setting both `fields: true` and `noFields` (the
  `noFields` text would be silently ignored). One-line addition.

- Finding: P2 (cosmetic) — when a heading is missing, `checkBackLink`'s last case also fires
  (`back > strings.Index(body, r.heading)` with Index = -1), printing a spurious placement error
  beside the real one. Guard with `heading >= 0`.

- Report-only notes (flagged for the adversarial gate reviewer, not worked here):
  `rawLengthPattern` is case-sensitive though CSS units are case-insensitive, so `0.4REM` would
  slip past (and `1e2px` scientific notation is unread); the class scan reads only
  double-quoted `class="…"` attributes (no single-quoted or unquoted forms exist in the tree
  today, and the pass states the limit); the child-loop's selector-text filter misses a
  same-or-higher-specificity rule from another ID (e.g. `#main p { margin: … }`) — pre-existing
  scope, not a regression.

- Merge verdict: CHANGES REQUESTED
```

## Verdict

**CHANGES REQUESTED** — two P1s (margin-longhand regression in the reserved-slot loop; no empty-table guard on `shellRoutes`), both one-line fixes; the pass-path test genuinely protects the ratchet and `declaredValue` is sound for every form it claims, but "strictly stronger than the old substring" does not hold for longhand spellings.

---

**Reply (summary):**

Verdict: CHANGES REQUESTED. Checks: 3/7 FAIL (assertions-fail: FAIL, zero-iteration: FAIL, pass-path test: PASS, declaredValue strictness: FAIL, messages: PASS, probe plausibility: PASS, Go quality: PASS).
Vacuous/zero-iteration-prone: `TestEveryRouteRendersTheShellPrimitives` passes silently if `shellRoutes()` is emptied (no guard); `templateClassTokens` no-ops if both globs match zero files; `TestAppCSSRawLengthsAreAllowlisted` would pass vacuously if `cssDeclarations` returned nothing for the served sheet (mitigated only by other tests).
Pass-path test: yes — genuinely protects the ratchet; both over- and under-reporting are proved with explicit `want` keys.
`declaredValue`: handles all four real forms correctly; the no-margin relaxation is correct given the ID-specificity `#compose-status > *` reset; but it is *not* strictly stronger — it regresses against longhand spellings (`margin-top:`/`margin-block:`), which the old substring form flagged.
Three most serious findings: (P1) child-slot loop misses vertical margin longhands the sheet already uses — reserved track can grow again; (P1) empty `shellRoutes()` table passes silently — add a count guard; (P2) ratchet never proves its 163 inventory entries still match the served sheet — a reverse check kills both inventory rot and the empty-parse trap.
Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-10-rigor.md` (full content above; runtime will persist it).