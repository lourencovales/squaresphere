All checks complete. Final review artifact below.

```markdown
# Review — ticket 01, Angle A (Go test seam + template class lists)

## Verdict table
| # | Criterion | Result |
|---|---|---|
| 1 | Changed tests pin the grammar (would fail on revert) | PASS |
| 2 | The three named co-edited tests target the shared rule | PASS |
| 3 | No deletion left behaviour unconstrained | FAIL (named below) |
| 4 | Login exemption honoured and documented | PASS |
| 5 | Template correctness (renames, doubles, ARIA) | PASS |
| 6 | No stale references (tests or handlers) | PASS |
| 7 | `go test ./internal/server/` executed by reviewer | NOT VERIFIED (no exec tool in this runtime) |

## Evidence per criterion
1. **PASS.** `TestAppCSSTitlesShareOneStep` (`internal/server/page_shell_css_test.go:9-27`) pins *exactly one* `--text-title:` on `:root` and token consumption in six title rules; `TestAppCSSPhoneKeepsTheTitleStep` (:30-36) is a strong negative on any phone `font-size:`; `TestAppCSSPanelIsOneRule` (:38-74) pins the four token declarations on `.panel`, bans `z-index:`/`position:` on it, and bans paint **and** padding restatement on `.search-form`, `.contact-form,.contacts-list`, the filters trio, and `.settings fieldset` (with the documented settings-`padding:` exemption). `TestPageShellPutsTheBackLinkAboveTheHeading` (:122-155) asserts order (back link before `<h1`) and bans the retired `search-back` string. All would fail on revert.
2. **PASS.** All three named tests were co-edited: `TestAppCSSSettingsSectionPanels` (`settings_css_test.go:29-44`, keeps `max-width: 30rem` + `padding:`, drops border/radius, adds banned `background:/border:/border-radius:`), and both `TestAppCSSContactsComposesFormBesideTheBook` (`account_pages_css_test.go:73-107`) and `TestAppCSSFiltersComposesPanelsWithinTheMeasure` (`account_pages_css_test.go:113-159`) now assert `min-width: 0` on the shared layout rule plus template class strings instead of the deleted paint block. No test still asserts a deleted per-surface paint block — verified by scanning every remaining `border-radius: var(--radius)` assertion (`bulk_css_test.go:66` `.bulk-actions`, `keyboard_css_test.go:54` `.keyboard-help-panel`, `login_css_test.go:54` `.login` — all untouched non-panel rules). No latent CI failure.
3. **FAIL** — see Unconstrained behaviour. No *deleted* behaviour lost coverage (paint is now pinned twice: CSS rule + template class); the gap is that two **added** behaviours have no test.
4. **PASS.** `templates/partials/login.html` unchanged: `class="login"` alone, no `panel` (whole file contains no "panel" substring, so the test's `strings.Contains(login, "panel")` guard at `page_shell_css_test.go:119` is exact). `TestAppCSSGivesLoginAPanel` (`login_css_test.go:45`) unchanged. Exemption documented in ticket Comments and in the test's `pageShellPartials` doc comment (`page_shell_css_test.go:80-88`); ticket 10 can record it without contradiction.
5. **PASS.** All renames complete: `search-back` survives nowhere in `templates/**` or `internal/server` handlers (only a deliberate absence-assertion in `page_shell_css_test.go:152`); `.search-empty` is a live, separate class (`templates/partials/search.html:5-6`, sheet `app.css:1265`), untouched. No element carries two class attributes; `panel` appears on exactly the six surfaces the ticket names plus `keyboard-help-panel` (a different token). ARIA preserved: `aria-labelledby="search-title"` on the section, `role="search" aria-label` on the form, `role="alert"/"status"` hooks untouched, `search-match` handler emission (`matches.go:124`) still styled (`app.css:498`).
6. **PASS.** No test or handler names a renamed class except the intentional negative; the sheet has no orphan `.search-back` rule (grep: only `.search-empty`/`.search-toolbar`/`.panel`).
7. **NOT VERIFIED.** This runtime has no shell/exec tool. Supervisor must run `go test ./internal/server/` and report the exit code. Static analysis found no assertion that should fail, and the implementer reports the package green.

## Findings
- **P2** — The deviation fix (search heading moved out of the toolbar) is not pinned. `TestAppCSSTitlesShareOneStep` (`internal/server/page_shell_css_test.go:24-27`) requires a `.search-toolbar h1` CSS rule, which would still pass if the template were reverted to `class="mail-toolbar search-toolbar"` (`templates/partials/search-page.html:11`) — the double-inset would return with every test green. Smallest fix: in `TestPageShellTemplatesNameThePanel`, add a banned-substring check that the search-page partial carries no `mail-toolbar`.
- **P2** — Search and calendar joining the page column is unconstrained: no test asserts `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` / `margin-inline: auto` on `.search-page` (`static/app.css:338-345`) or `#main > .calendar:not(.confirm-delete)` (`app.css:2070-2073`). The only indirect guard is `mail_layout_css_test.go:278-291` ("consumes `var(--measure-`"), which a reverted rule would pass. Smallest fix: extend `TestAppCSSCalendarIsInsetWithoutDoublePadding` / the search page test with the two want-strings.
- **P2** — The calendar's phone inset (`--space-2`, added this pass) has no `phoneRule` assertion; search's phone inset is pinned at `mail_layout_css_test.go:126-131` but no `phoneRule(t, css, …)` covers the calendar page inset (`calendar_grammar_css_test.go` and `calendar_narrow_css_test.go` checked).
- **P2** — Stale prose in `templates/partials/search-page.html:3`: the comment still reads "an app bar with the way back to the mailbox", but the back link is now the section's first row, outside the header. One-line comment edit.

## Unconstrained behaviour
- `.search-page` page-column measure + centring (revertable, tests green).
- `#main > .calendar:not(.confirm-delete)` page-column measure + centring (revertable, tests green).
- Calendar page's phone `--space-2` inset (no assertion).
- The search header not carrying `.mail-toolbar` (template-side revert undetected).
Nothing deleted lost coverage: the shared paint is pinned on both the CSS seam (`TestAppCSSPanelIsOneRule`) and the template seam (`TestPageShellTemplatesNameThePanel`, plus the co-edited account-pages/settings tests), so a regression requires defeating both.

## Verdict
**APPROVED** (with notes) — all P2 findings are small follow-up test/comment additions, none blocks merge. Files the implementer may touch in a follow-up: `internal/server/page_shell_css_test.go` (mail-toolbar absence guard), `internal/server/mail_layout_css_test.go` + `internal/server/calendar_grammar_css_test.go` (page-column measure + phone inset assertions), `templates/partials/search-page.html:3` (stale comment). Supervisor must still run `go test ./internal/server/` (criterion 7).
```

---

**Reply (≤20 lines):**

- **Verdict:** APPROVED (with notes) — 5 PASS, 1 FAIL (criterion 3, P2 only), 1 NOT VERIFIED.
- **`go test ./internal/server/`:** exit code NOT OBTAINABLE — this runtime has no exec tool; supervisor must run it (implementer reports green; static check found no assertion that should fail).
- **Top findings (all P2, non-blocking):**
  1. The deviation fix is unpinned: reverting `search-page.html:11` to `class="mail-toolbar search-toolbar"` passes every test — add a no-`mail-toolbar` guard to `TestPageShellTemplatesNameThePanel`.
  2. Search/calendar joining the page column (`app.css:338-345`, `app.css:2070-2073`) has no test assertion; revertable silently.
  3. Calendar's phone `--space-2` inset added this pass with no `phoneRule` assertion.
- Correct: all three named co-edits landed and no test still pins a deleted paint block (no latent CI failure); login exemption honoured, tested and documented; no orphan `search-back`/`search-empty` references; ARIA hooks intact.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-01-tests.md` (full content above; runtime persists it).