All evidence is in hand. Writing the closure artifact.

````markdown
# Ticket 10 — closure check on the adversarial findings

Scope: the seven closure items only. Evidence: `internal/server/page_shell_css_test.go`,
`internal/server/login_css_test.go`, `internal/server/routes.go:103`, `static/app.css`,
`templates/partials/{help,error}.html`, `templates/base.html`, `.scratch/ui-audit/ticket-10-followup.md`
(§1–§3, §6 red probes). Read-only; nothing run.

| # | Item | Status | Evidence |
|---|------|--------|----------|
| 1 | `/help` and the error page covered | **CLOSED** | Both are rows of `shellRoutes()` (`page_shell_css_test.go:855-882`) with their own `heading` (`<h1 id="help-title">`, `<h1>Something went wrong</h1>`) and `titleRule` (`.help h1`, `.error h1`); `checkHeading:1028-1030` fails when the rule does not consume `var(--text-title)`. Both exemptions carry printed reasons (help: prose column, the 72ch measure is its container; error: one alert section, page *and* pane, a panel would be a box inside a box), and `checkPanel:936-944` fails an empty exemption and asserts the wrapper wears no `panel` token. Red-probed P17/P18/P23. |
| 2 | The product fix is the grammar's own solution | **CLOSED** — see below | `.help h1` / `.error h1` (`app.css:302-305, 314-317`) follow the four existing precedents `.login h1`, `.mail-toolbar h1`, `.search-toolbar h1`, `.calendar h1`; taking the `page` class was rejected on live evidence (two pins would lie). |
| 3 | The help change disturbs nothing | **CLOSED** | The `.help` rule is untouched (`app.css:290-294`: `max-width: 72ch; margin: 2rem auto; padding: 0 1rem`) and `TestAppCSSLimitsProseMeasure` (`login_css_test.go:68-81`) still pins it; the new rule touches only the h1's own margin and font-size, neither of which affects the horizontal measure. The route passes the shell gate with a deliberately different layout because its row declares the differences (no panel, no fields, no back link) as reasons, not as silence; the table count is pinned at 10 (`page_shell_css_test.go:812-822`). |
| 4 | Heading counting | **PARTIALLY CLOSED** | The declared heading is counted, not merely found: `strings.Count(body, r.heading) != 1` fails, and the `<h1`-element count fails a second, different `<h1>` — proven by P19/P20/P21. But the element-count guard misfires on one of the ten routes: `strings.Cut(r.heading, " ")` (`page_shell_css_test.go:1023`) cuts the *error* row's attributeless heading `<h1>Something went wrong</h1>` at its first space, yielding `<h1>Something` ≠ `<h1`, so the `<h1` count is silently skipped for `error` only. A second `<h1>` of different text added to `error.html` would pass today. It works for the other nine (their headings all start `<h1 `). Smallest fix, one line: `strings.HasPrefix(r.heading, "<h1 ") || strings.HasPrefix(r.heading, "<h1>")` in place of the Cut. |
| 5 | Per-route field completeness | **CLOSED** | `rows` is computed from the route's own template only (`checkFieldRows:963-966`), never from a corpus, so no other route's `.field` can keep a route green. The violation scan is scoped per route: `fieldClassViolations(templateClassTokensIn(routeTemplates(t, r.template)...))` (:968-970), where `routeTemplates` follows `{{template}}` includes transitively. The asymmetry is in the safe direction: a route whose field rows live entirely in an include fails `fields: true`. P24 fires; the corpus-wide test is retained as a second layer. |
| 6 | The `:root` inventory | **CLOSED** | `rootDeclarationAllowlist` freezes 55 declarations (color-scheme, 17 light + 17 dark palette pairs, glyph slot, radius, 4 measures, 4 rungs, 4 control steps, 4 pane tracks, title step, bulk bar), each with a family reason. `TestAppCSSRootDeclarationsAreInventoried` fails an unlisted `:root` declaration, an empty reason, a non-`:root` entry, and a stale entry; `TestRootDeclarationScanReportsWhatItClaims` proves `--anything: 3rem` reported and `--text-title` not; P27 fires on the real sheet. Existing `<root>` declarations are all inventoried (the reverse loop). |
| 7 | The ratchet's honesty comment | **CLOSED** | The `rawLengthAllowlist` comment (:452-470) states plainly: "a tripwire against a careless literal, not a defence against a determined author", names the actual holes (reasons machine-checked only for non-emptiness; `reasonTypeStep`/`reasonRung` copyable; vh/ch/% unread; frozen values not thereby good), and credits the `:root` inventory with closing only the laundering route. It undersells rather than oversells; the wording is concrete, not hedged. |

## The help fix

**It is the grammar's own solution, not a special case.** `base.html` has no `.page` element — it
wraps `{{.Body}}` in a bare `<main id="main">` (base.html:28-30), so every surface supplies its own
wrapper. Four surfaces already in the pinned list are not the page column and name the shared step
directly: `.login h1`, `.mail-toolbar h1`, `.search-toolbar h1`, `.calendar h1`. `.help h1` and
`.error h1` are the fifth and sixth instances of that existing pattern: *a surface that is not the
page column names the step itself; the page column owns `.page h1`*.

The alternative the task asked about — giving help the `page` class — is demonstrably worse, on
three counts: (a) `TestHelpPageRendersProseContainer` (`login_css_test.go:122`) pins the literal
`class="help"`, so `class="help page"` fails a pre-existing assertion; (b) `.page`
(`app.css:1590-1593`) sits **after** `.help` (`app.css:290`) in the sheet at equal specificity, so
its `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` would silently override the `72ch`
prose measure `TestAppCSSLimitsProseMeasure` pins — both tests would stay green while the rendered
page lost the measure they describe, which is precisely the pin-lying failure mode this phase
exists to stop; (c) `error.html` cannot take the page column at all — the same template is the
fragment swapped into a pane, where a centred page column is a box inside a box.

**It ages well.** The rule a future author reaches for is now demonstrated twice more: a prose or
alert surface writes `.surface h1 { margin: 0 0 var(--space-3); font-size: var(--text-title); }` and
gets a row in the route table; a page-column surface takes the `page` class and inherits `.page h1`.
The one asymmetry — `.page h1` zeroes the heading margin while `.help h1`/`.error h1` use
`--space-3` — is explained in the sheet (`app.css:296-301`, 299-300): on a prose column the
paragraph's margin follows the heading, so the ladder step replaces the UA default instead of
adding to it. That is a documented reason, not a drift.

## Verdict

**APPROVE WITH FIXES.** The P1 that forced the pass — `/help` registered, unlisted, unsized — is
genuinely closed, and the product change it forced is right. One narrow P2-class defect remains in
the new mechanism itself: the second-`<h1>` element count is silently skipped for the `error` row
because `strings.Cut(r.heading, " ")` returns `<h1>Something` for an attributeless heading
(`page_shell_css_test.go:1023`); fix is one line (prefix test for `<h1 ` / `<h1>` instead of the
Cut). Everything else in the adversarial table is closed or was accepted as an open-by-design
limit at review time.

**Ticket 10 may be set to `resolved` after the one-line `checkHeading` tag fix lands** — it is a
defect in the exact assertion item 4 verifies, so resolve with the fix in the same change, not with
it open. If the worker defers it, record it as the single named follow-up instead.
````

## Review
- **Correct:** all seven closure items verified from source; six CLOSED with evidence (route rows at `page_shell_css_test.go:855-882`, per-route field scan via `routeTemplates`, 55-entry `:root` inventory with both-ways scan proof, honesty comment that undersells rather than oversells).
- **Finding (P2):** the second-`<h1>` element-count guard is silently skipped for the `error` row — `strings.Cut(r.heading, " ")` on `<h1>Something went wrong</h1>` yields `<h1>Something` ≠ `<h1` (`page_shell_css_test.go:1023`), so a second `<h1>` of different text in `error.html` passes today; works for the other nine routes. Smallest fix: prefix test `strings.HasPrefix(r.heading, "<h1 ") || strings.HasPrefix(r.heading, "<h1>")`.
- **Merge verdict:** APPROVE WITH FIXES — ticket 10 may be set to `resolved` once that one-line fix lands.

REPLY: **APPROVE WITH FIXES.** (1) `/help`+error covered: CLOSED. (2) Help fix judged: the grammar's own solution — fifth/sixth instance of the existing "surface names the step directly" pattern (`.login h1` et al.); the `page` class would break `TestHelpPageRendersProseContainer` and let `.page`'s later same-specificity rule override the pinned 72ch measure, making two live pins lie; error can't take it (pane fragment). Ages well. (3) Measure undisturbed, differently-shaped route passes via reasoned exemptions: CLOSED. (4) Heading counting: PARTIALLY CLOSED — counting is real (P19/P20/P21), but the element-count guard misfires on error's attributeless heading (`Cut` → `<h1>Something`), so a second `<h1>` there passes; one-line fix. (5) Per-route field scan: CLOSED. (6) `:root` inventory: CLOSED, `--anything: 3rem` fails. (7) Honesty comment: CLOSED, does not oversell — it names its own loopholes. Status: resolvable **after** the one-line `checkHeading` fix (or record as the single named follow-up). Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-10-closure-adversarial.md`