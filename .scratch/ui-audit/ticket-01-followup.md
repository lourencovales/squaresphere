# Ticket 01 — follow-up pass (four P2 review findings)

Status: **resolved** — all four P2 notes closed, gate green, ticket file updated.

## Work list source

- `.scratch/ui-audit/review-ticket-01-tests.md` (Angle A: APPROVED with notes,
  5 PASS / 1 FAIL=P2-only / 1 NOT VERIFIED — the reviewer had no exec tool).
- `.scratch/ui-audit/review-ticket-01-css.md` (Angle B: APPROVED, 9/9, no
  findings caused by the diff).

## Deferred (assigned, but not separately selectable)

- Nothing deferred: all four fixes landed.
- `tools/browser-smoke/**`, `DESIGN.md`, `docs/**`, other issue files: untouched
  per boundary.

## Completed

1. **The deviation fix is now pinned** — `TestPageShellTemplatesNameThePanel`
   (`internal/server/page_shell_css_test.go`). The `partials/search-page.html`
   source must contain no `mail-toolbar` substring, so reverting the bar to
   `class="mail-toolbar search-toolbar"` now fails.
2. **Search joining the page column is now constrained** —
   `TestAppCSSSearchPageComposesFormBesideResults`
   (`internal/server/mail_layout_css_test.go`). `.search-page` must state
   `max-width: calc(var(--measure-form) * 2 + var(--pane-gap))` and
   `margin-inline: auto`. The pre-existing indirect guard ("consumes
   `var(--measure-`") did pass a reverted, uncapped grid; this does not.
3. **Calendar joining the page column, and its phone inset, are now constrained**
   — `TestAppCSSCalendarIsInsetWithoutDoublePadding`
   (`internal/server/calendar_grammar_css_test.go`). Same two want-strings on
   `#main > .calendar:not(.confirm-delete)`, plus
   `phoneRule(t, css, "#main > .calendar:not(.confirm-delete)")` must contain
   `padding: var(--space-2)` — mirroring the search page's phone pin at
   `mail_layout_css_test.go:126-131`.
4. **Stale prose fixed** — `templates/partials/search-page.html:3-4`: "an app bar
   with the way back to the mailbox" → "the way back to the mailbox as the page's
   first row". Comment only; no markup change.

No existing assertion was weakened or deleted. `static/app.css` was **not**
edited (a byte-identical restore after the red cycle was verified with `cmp`).

## Evidence: red-then-green cycle

All four reverts applied together in one working-tree mutation (two page-column
declaration pairs removed, the calendar phone inset removed, `mail-toolbar`
re-added to the search header), then:

```
--- FAIL: TestAppCSSCalendarIsInsetWithoutDoublePadding
    the calendar page is not the page column; missing "max-width: calc(var(--measure-form) * 2 + var(--pane-gap))"
    the calendar page is not the page column; missing "margin-inline: auto"
    the phone calendar page does not take the phone's one inset
--- FAIL: TestAppCSSSearchPageComposesFormBesideResults
    .search-page is not the page column; missing "max-width: calc(var(--measure-form) * 2 + var(--pane-gap))"
    .search-page is not the page column; missing "margin-inline: auto"
--- FAIL: TestPageShellTemplatesNameThePanel
    the search page's bar carries .mail-toolbar, so its heading sits in a panel and is inset twice
```

Restored from backups (`cmp` clean on both files), then:

```
--- PASS: TestAppCSSCalendarIsInsetWithoutDoublePadding
--- PASS: TestAppCSSSearchPageComposesFormBesideResults
--- PASS: TestPageShellTemplatesNameThePanel
ok  git.assilvestrar.club/lourenco/webmail/internal/server  0.026s
```

## Open questions

- None blocking. Angle A's criterion 7 (`go test ./internal/server/` run by the
  reviewer) is still structurally unverified by the reviewer itself; it is
  covered here by the green gate.

## Next step

Reviewed change is ready for the `reviewer` to re-verify against the ticket's
acceptance criteria; ticket 01 is `Status: resolved`.
