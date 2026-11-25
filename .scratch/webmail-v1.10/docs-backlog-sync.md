# Docs + backlog sync after the `bc86ac5` review — 2026-11-19

Scope: documentation only. No code, CSS, template, handler, test, script, blueprint or
workflow file was touched.

## Task 1 — the false sentence

`DESIGN.md`'s message-row grammar (the "Selection checkbox and action bar" bullet) said a
phone had **"no way to select a row"**. False: `static/keyboard.js:127-133` still dispatches
`webmail:selection-toggle` at ≤48rem, `static/selection.js:159-165` answers it with
`box.click()` on the `display: none` checkbox (a synthetic click does not need rendering),
and `sync()` (`static/selection.js:91-102`) unhides the docked bar and announces the count.

Replacement sentence, applied in place (the bullet's surrounding prose is unchanged):

> Below `48rem` the column is not rendered — the box is `display: none`, so it leaves the tab
> order and the accessibility tree — so a phone has **no pointer affordance** for selecting a
> row, and the 28px the column cost went to the subject, which is the line a phone reads the
> list by (`TestAppCSSPhoneRowSpendsNoTrackOnSelection`). A hardware keyboard can still
> toggle a row with `x`; the docked bar then unhides and reports the count.

`grep -n 'no way to select' DESIGN.md` → no match (exit 1).

## Task 2 — the untested path, recorded

`.scratch/webmail-v1.10/backlog.md` §5 now carries an **"Accepted gap, recorded 2026-11-19:
the keyboard path is real and untested"** paragraph, with the evidence chain
`keyboard.js:127-133` → `selection.js:159-165` (programmatic click on a hidden box) →
`selection.js:91-102` (`el.hidden = false`, `#announce-polite`), the statement that no test
covers `webmail:selection-toggle`, the reason it is accepted rather than closed (this tree
has no JS test harness), and the remaining per-row-feedback gap (`.message-row.selected`
at `static/app.css:850` is the j/k cursor, not the checkbox state). No test was written.

## Task 3 — status changes, each against the tree

| Item | Change | Evidence |
| --- | --- | --- |
| §1 fixture isolation | open → **resolved** (`2c24e57` + `a01f290`) | `tests/integration/fixtures_test.go:42` `fixturesFolder = "FixtureCorpus"`, passed to both scripts; `TestFixtureCorpusResetLeavesInboxCorpus` at `fixtures_test.go:143` asserts INBOX count survives the suite's own reset; `TestFixtureResetDefaultInboxKeepsNonCorpusMail` at `fixtures_test.go:187`; re-seed protocol deleted with dated corrections at `docs/dev-environment.md:247-272` and `docs/frontend.md:302-312` |
| §2 design rules | unchanged (already resolved) | — |
| §3 tagging | unchanged, decision + `release.yaml` warning intact | — |
| §4 blueprint guard | open → **resolved** (`e5e6d37`), with the unobserved CI run and unverified runner `python3` noted | `internal/server/blueprint_test.go:18` `TestBlueprintMDMatchesJSON`; `.gitea/workflows/ci.yaml:47-51` `paths-ignore` = `.scratch/**` only (rationale in `ci.yaml:20-33`) |
| §5 phone row geometry | title already said "selection column resolved, drift open"; now names `bc86ac5`, states **32px not 28px** and the 156/120 + 137/153/173 figures, and records the accepted keyboard-path gap | `static/app.css:2189-2211`, `TestAppCSSPhoneRowSpendsNoTrackOnSelection`; `.scratch/webmail-v1.10/row-geometry-phone.md:83-107` |
| §6 pixel lane | unchanged (still open) | — |

Intro paragraph of the backlog was corrected too: it used to say only item 2 was fixed after
the phase; it now names items 1, 2, 4 and item 5's selection column as closed afterwards and
says what stays open (drift, tagging decision, pixel lane).

## Validation run

- `go test ./internal/server -run 'TestBlueprintMDMatchesJSON|TestAppCSSPhoneRowSpendsNoTrackOnSelection' -count=1` → ok
- `go test ./internal/server -run 'TestDesignMDMatchesAppCSS' -count=1` → ok
- `git diff --stat` → `.scratch/webmail-v1.10/backlog.md` + `DESIGN.md` only

## Not claimed

- The CI workflow was never observed firing on a blueprint-only push (no route to the
  runner log from here), and `python3` on `linux-amd64` is unverified — the test fails loudly
  if absent, so a missing interpreter breaks CI rather than passing it.
- No JS test covers `webmail:selection-toggle`; that gap is recorded, not closed.
