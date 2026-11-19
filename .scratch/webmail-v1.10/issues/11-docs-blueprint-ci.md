# 11: Documentation, blueprint and CI bookkeeping

**Status:** resolved
**Type:** task
**Blocked by:** 01, 02, 03, 04, 05, 06, 07, 08, 09

The plan of record and the documents it generates stop describing the app as
v1.10 leaves it. DESIGN.md's Components section still says the status footer is
"the last in-flow element on every page", that the message row has "no row
separators" and two `1.25rem` glyph slots, and that "compose uses a `7rem` label
column" — each contradicted by 01, 02, 03 and 05. Its Typography section names no
title step, and it documents nine drifts the phase resolved. Separately,
`docs/blueprint.json` stops at phase `v1.8-1` although
`.scratch/webmail-v1.9/` closed, and the CI path filter skips exactly the file the
test suite machine-reads.

This ticket is bookkeeping at close: it describes what 01–09 did, it does not
re-decide it, and it adds no code.

## Design

- **DESIGN.md, Components and Typography only.** Rewrite the affected components
  in place: `Panel` gains the one `.panel` rule; a new `Field` component is the
  primitive from 02; the message row's track list and the "no row separators"
  sentence match 05; `Status footer` matches 03's pinned footer; `Toolbar` and
  the page-shell sentences match 01's title step and gutters; the empty-state and
  hover/disabled idioms from 06 are recorded. Each rewrite names the test that
  pins it, as the rest of the file does.
- **The `colors:` block is not touched.** `TestDesignMDMatchesAppCSS`
  (`internal/server/assets_test.go:144`) hand-parses DESIGN.md's `colors:`
  mapping and requires a value-exact bijection with the dark `:root` block, so a
  line edited there fails the gate. The diff of this ticket must contain no
  change inside the Colours section.
- **Blueprint: backfill and add.** `docs/blueprint.json` gains the missing
  `v1.9-1` phase (the directory is closed and shipped) and a `v1.10-1` phase with
  one task per ticket, preserving the file's exact key order and shape —
  phase `id`/`title`/`status`/`description`/`tasks`/`verification_gates`, task
  `id`/`title`/`status`/`description`/`acceptance_criteria`/`file_targets`/
  `dependencies`, ids `v1.10-1.1`…`v1.10-1.12`, `dependencies` mirroring each
  issue's `**Blocked by:**`. `docs/BLUEPRINT.md` is regenerated, never edited:
  `python3 scripts/render-blueprint.py`.
- **CI: a document-only commit must run the job.** `.gitea/workflows/ci.yaml`
  ignores `**.md`, `.scratch/**` and `docs/**` on both push and pull_request, so
  a commit that edits only DESIGN.md skips the test job — the one file whose
  content `TestDesignMDMatchesAppCSS` validates. The fix is to drop the `**.md`
  glob (keeping `.scratch/**` and `docs/**`), so a markdown-only commit runs the
  suite; the job's cost on a docs commit is a cache-warm test run.
- **Flagged unknown.** The audit's `governance.md`, which
  [`../spec.md`](../spec.md) cites as the source of "the CI `paths-ignore` hole",
  is not in this checkout (`ls .scratch/ui-audit/` shows only
  `version-and-format.md`, `visual-desktop.md`, `visual-phone.md` and
  `phase0-shots/`). This ticket therefore states the hole from the two artifacts
  it can read — `.gitea/workflows/ci.yaml:37-43` and
  `internal/server/assets_test.go:144` — and records that the audit's own wording
  was unavailable. If the maintainer's intended hole is a different one, it is
  named before this lands.

## Acceptance

- `go test ./internal/server -run TestDesignMDMatchesAppCSS` passes, and
  `git diff DESIGN.md` contains no hunk inside the Colours section (`## Colors`
  to `## Themes`).
- DESIGN.md's Components section names `.panel`, `.field` and the title step, and
  its Status-footer, Message-row and compose sentences match what 01, 02, 03 and
  05 landed. Checked against the code, not by prose review: each renamed class
  and value in DESIGN.md also exists in `static/app.css` (a grep of the served
  sheet for the class is recorded in `## Comments`).
- `python3 scripts/render-blueprint.py` exits 0, and running it twice leaves
  `docs/BLUEPRINT.md` byte-identical (`git diff --exit-code docs/BLUEPRINT.md`
  after the second run).
- `docs/blueprint.json` parses, contains phases `v1.9-1` and `v1.10-1`, and
  `v1.10-1` has exactly twelve tasks whose `dependencies` match the twelve
  issues' `**Blocked by:**` lines and whose `file_targets` match their
  `## Files likely touched`. No key outside the established shape is added.
- CI: a commit touching only `DESIGN.md` starts the `test` job — the run link is
  pasted in `## Comments` — and a commit touching only `.scratch/` still skips
  it. `release.yaml` is unchanged (it deliberately has no path filter).
- `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`DESIGN.md`, `docs/blueprint.json`, `docs/BLUEPRINT.md` (generated),
`.gitea/workflows/ci.yaml`, `docs/dev-environment.md`, `docs/frontend.md`,
`docs/coverage.md`.

(`docs/dev-environment.md`, `docs/frontend.md` and `docs/coverage.md` are the
operational traps and their cross-link, plus the unguarded-blueprint-render note;
`CHANGELOG.md` is deliberately not edited — see the pass record.)

## Comments

### Pass 1 — 2026-11-19 (worker, implementation + gate; full evidence in [`../../ui-audit/ticket-11-pass.md`](../../ui-audit/ticket-11-pass.md))

**A. DESIGN.md, Components/Typography/Layout/Shapes only — no hunk between `## Colors` and `## Themes`.**
Each drift below was re-verified against `static/app.css` rather than taken from the task list; one
entry in that list was wrong and is called out.

| # | Documented before | Truth in the sheet | Where it landed |
| --- | --- | --- | --- |
| 1 | sender lanes shed to `minmax(5rem, 8rem)` below 48rem | `minmax(0, 5.5rem)` on `.message-row` / `[data-bulk]` (`app.css:2178,2184`), `minmax(0, 4.5rem)` in `.search-results` (`:2192`) — v1.10 ticket 05 widened it from v1.9 ticket 07's `4.5rem` | Message row |
| 2 | two `1.25rem` glyph slots at every width | one `auto` `.message-glyphs` cell below 48rem (`display: contents` above it) | Message row |
| 3 | "There are no row separators" (unqualified) | `.message-row + .message-row { border-top: 1px solid var(--border) }` in the 48rem query (`:2212`) | Message row |
| 4 | sentence did not exist | `.message-snippet` — muted, `margin-left: var(--space-3)` (`:823`) | Message row |
| 5 | component did not exist | the whole mode bar: `.mode-bar`, `.mode-group`, `.mode-badge`, `.mode-hint`, `.mode-commands` (`:3034-3140`) | new Mode bar bullet |
| 6 | "No component overrides it" | `.grid-event:focus-visible` (accent, 1px offset, `:2817`), the calendar hover group (`.calendar-cell .cell-date:hover` … , `:2833`), plus the `#main:focus` and `.confirm-delete h2:focus` suppressions | Focus ring |
| 7 | "a single corner radius, the only radius in the system" | five values: `var(--radius)` ×28, `999px` ×4 (pills), `50%` ×2 (dots), `0` ×3 (bands), and `4px` on `kbd` (`:1482`) | Shapes |
| 8 | "spacing between letters is never adjusted by hand" | `.mode-badge { letter-spacing: 0.08em }` (`:3078`) | Typography |
| 9 | prose admitted only "one body scale … one step larger" | nine sizes actually declared: `0.7`, `0.75`, `0.8`, `0.85`, `0.9`, `1`, `1.1` (`--text-title`), `1.15` rem, plus `kbd`'s `0.85em` | Typography |
| 10 | "Every token is declared in both palettes" | true of **colour** tokens only; the grammar, `--glyph-slot`, `--radius` and `--text-title` are declared once in the light `:root` | Themes |
| 11 | "compose uses a `7rem` label column" | no label column: `.compose { max-width: var(--measure-form) }`, every row `.field`/`.field--wide` (`:3223-3273`) | Layout → Measures |
| 12 | the footer was "the last in-flow element"; the shell paragraph described a growing `#main` only | `body` is a viewport-height flex column, `#main` its stretching row, `.app-footer { position: sticky; bottom: 0 }` (`:125-135`, `:3005`) | Layout → shell, Status footer |

Item 12 is the one the task list did not name and this pass judged in scope: v1.10 ticket 03 changed
the footer's positioning on every page, which is exactly the class of claim this ticket exists to
fix. It was fixed by editing the document only — the sheet is the reference.

**This phase's additions, now documented**: `--text-title` and the title step (Toolbar + account-page
column), `.panel` (one rule, login the recorded exception), `.field`/`.field--wide` with labels above
controls, `.empty-state` (panel box + inset), the `.page` column, the pinned footer, the two pointer
idioms plus the calendar's inset ring and the one `:disabled` rule, the global
`a[aria-current="page"]` rule, the month-cell cap with its `+N more` anchor, and filters' one
branch keyed on `Loaded`. Each rewrite names the test that pins it, as the rest of the file does.
Grep evidence that every class named exists in the served sheet (counts in
`ticket-11-pass.md`): `.panel` ×1, `.field--wide` ×1, `.field label` ×1, `.empty-state` ×1,
`.page {` ×6, `.app-footer` ×2, `a[aria-current="page"]` ×1, `a:hover` ×2, `.mode-bar` ×4,
`.mode-badge` ×1, `.message-snippet` ×1, `.message-row + .message-row` ×1, `button:disabled` ×1,
`.cell-more` ×3, `kbd {` ×1, `var(--text-title)` ×8.
`go test ./internal/server -run TestDesignMDMatchesAppCSS` → `ok … 0.011s`; the `colors:` block is
byte-identical (`git diff` hunks start at line 109, i.e. after `## Themes` at 82).

**B. Blueprint.** `docs/blueprint.json` went 35 → 37 phases: `v1.9-1` backfilled (shipped, seven
tasks, ids `v1.9-1.1`…`.7`, dependencies mirroring the issues' `**Blocked by:**`) and `v1.10-1`
added (twelve tasks `v1.10-1.1`…`.12`, same shape and key order as `v1.8-1`/`v1.7-1`; task keys
`id`/`title`/`status`/`description`/`acceptance_criteria`/`file_targets`/`dependencies`, phase keys
`id`/`title`/`status`/`description`/`tasks`/`verification_gates`). The append preserved the file's
own mixed indentation rather than re-serialising it (`git diff` is +478 lines, nothing rewritten).
**Statuses**: `v1.9-1` `shipped`; `v1.10-1` `in-progress` with `.1`–`.10` and `.12` `shipped` and
`.11` `in-progress` — this ticket is the open one, and the file's vocabulary has no `open`, so it
should flip to `shipped` when the reviewer resolves it. `python3 scripts/render-blueprint.py` exits 0
and a second run leaves `docs/BLUEPRINT.md` byte-identical (md5 `0300bf3e8002f928b4e2a2d050391073`
both times); `## Phase v1.9-1` (line 2664) and `## Phase v1.10-1` (2784) render.

**C. CI.** `.gitea/workflows/ci.yaml` `paths-ignore` lost exactly one line — the `'**.md'` glob —
and keeps `.scratch/**` and `docs/**`; the header comment now says why. So a `DESIGN.md`-only commit
runs `test`, while `.scratch/**`- and `docs/**`-only commits still skip it: no Go test reads either
directory (`grep -rn '"docs"\|BLUEPRINT' --include=*.go .` → no hits), whereas
`TestDesignMDMatchesAppCSS` reads `DESIGN.md` from the repository root. The remaining markdown at the
root (`README.md`, `GLOSSARY.md`, `CHANGELOG.md`) now runs CI too — the cache-warm cost the ticket
budgets. No job, step, runner or `release.yaml` was touched. The live run link cannot be produced
here: this VM has no Gitea runner and the tree must stay uncommitted, so the acceptance's "run link
is pasted" is the one criterion this pass cannot satisfy — it needs a push, which the boundary
forbids.

**D. Operational traps**, recorded where an agent looks: `docs/dev-environment.md`
`### Gotchas for the next agent` gained two entries — (i) `go test ./...` runs `tests/integration`,
which **expunges `test1`'s INBOX**, so every capture after a full run sees an empty mailbox; re-seed
`scripts/seed-mail.sh test1` and verify over IMAP, and `curl /mail` is not a valid check because the
row list comes from an envelope cache that reconciles on the page's first `/mail/updates` long poll;
(ii) an ad-hoc `chromedp` probe hangs the launching shell (two v1.10 runs deadlocked for 4+ minutes
because the probe printed an error and left stdout open, and `timeout` kills the wrapper, not the
child) — use `tools/browser-smoke`, or redirect output to a file, close stdin, and kill past ~3
minutes. `docs/frontend.md` `### How the rendered result is checked` gained a two-rule paragraph
pointing at that section, so the frontend reader meets the same traps.

**E. Small corrections.** `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md`: close-out
date `2026-10-06` → `2026-11-19` (host clock 2026-11-19). `.pi/skills/design/baseline-ui/SKILL.md`
type-size list now names `0.9rem` (the field-label step, five rules today, four before) and also
`0.7rem`, the `1.15rem` subject and `kbd`'s relative `0.85em`, so the list matches the sheet.
Note for the reviewer: `.pi/` is gitignored (`.gitignore:30`), so that correction is a working-tree
edit that will not appear in a commit or in `git diff` — the file is corrected, but `git status`
cannot show it.

**Recorded, not fixed — version bookkeeping drift.** `CHANGELOG.md` tops out at `## [v1.7.1] -
2026-11-04`; there is no `v1.8`, `v1.9` or `v1.10` section, although all three are implemented.
Tags stop at `v1.7`: neither `v1.8`, `v1.9` nor even `v1.7.1` is tagged. **No CHANGELOG entry was
added for this phase**, deliberately: a `## [vX.Y.Z]` heading is a release claim (the tag-only
workflow extracts it as the release body) and this phase is untagged with its last two tickets
still open, and an entry written now would have to sit above two silent gaps — that would be an
inaccurate record of the release sequence, not a late one. The maintainer's release decision is the
right place for it; the phase's content is recorded in `docs/blueprint.json` meanwhile. Related
drift, same class: `.scratch/webmail-v1.9/issues/07-smoke-fixes.md` still reads `**Status:** open`
while its own resolution block says "Ticket resolved" and the v1.9 spec's phase outcome counts all
seven tickets resolved — that is why `v1.9-1.7` is `shipped` in the blueprint. Not edited: another
version's issue file is outside this ticket's boundary.

**Backlog this phase deliberately leaves open** (recorded so it is not re-derived):

- *The always-present selection column.* `ViewList.Bulk` is always true, so every rendered phone row
  is the `[data-bulk]` row and pays 28px + a 4px gap for a checkbox most sessions never use
  (ticket 05, threshold re-derivation). Whether to hide it at phone width is a product decision.
- *The subject-origin drift that follows.* With the glyph cell `auto`, a list mixing bare, flag-only
  and both-glyph rows starts its subject at 0 / 16 / 36px — the trade ADR-0018's fixed origins make
  below the breakpoint. It is pinned, not fixed, and a `min-width` cap would re-spend the width the
  ticket won.
- *The ticket-10 gate's limits.* It reads structure, not pixels or computed styles: no rendered
  assertion, no hover/focus state (nothing in the v1.10 baseline contained one), and its route table
  and allowlists are hand-maintained — a new route or a new literal is a test edit, caught by review
  or by the gate's own completeness checks, not by the compiler.
- *Calendar event hover was closed in ticket 09*, not re-opened here: `.grid-event` and the
  underline-less calendar anchors answer the pointer with the inset accent ring
  (`TestAppCSSCalendarGridEventAnswersThePointer`).

**Gate** (all after the edits above, in this order): `gofmt -l .` → no output, exit 0;
`CGO_ENABLED=0 go build ./...` → 0; `go vet ./...` → 0; `go test -count=1 ./internal/server/` →
`ok … 4.781s`; `go test -count=1 ./...` → 0, `tests/integration ok 48.332s`. Immediately after:
`scripts/seed-mail.sh test1` → "appended 50 fixture messages"; IMAP implicit-TLS `SELECT INBOX` on
`mail.assilvestrar.club:993` → `OK MESSAGES = 50`. `/mail` was not curled. No file outside the
boundary was edited (`static/app.css`, templates, handlers, `scripts/**`, `go.mod`/`go.sum`,
`tools/browser-smoke/**` untouched); no commit, push, tag or stash; nothing staged; `:8080`
untouched. `**Status:**` left `open` for the reviewer.

### Close-out — 2026-11-19 (worker, review fixes + resolution)

Ticket resolved. Both reviews came back **CHANGES REQUESTED**; every finding is fixed below, then
the phase's gate was re-run in full and the phase's last checkpoint commit was taken.

**1. The artifacts.** [`../../ui-audit/ticket-11-pass.md`](../../ui-audit/ticket-11-pass.md) (pass
record), [`../../ui-audit/review-ticket-11-docs.md`](../../ui-audit/review-ticket-11-docs.md)
(CHANGES REQUESTED: P1 typography enumeration, P2 `file_targets`, P2 new-status note),
[`../../ui-audit/review-ticket-11-ci.md`](../../ui-audit/review-ticket-11-ci.md) (CHANGES REQUESTED:
P1 stale skill classes, plus three P2s).

**2. DESIGN.md drift work.** Twelve drifts verified against `static/app.css` — eleven from the
audit's list, one (**#12**, the footer's positioning) found by this pass and judged in scope because
v1.10 ticket 03 changed it on every page. One audit item was wrong and is recorded as wrong: the
`minmax(0, 4.5rem)` lane it attributed to the phone message row is the **search-results** lane
(`app.css:2192`); the message row reads `minmax(0, 5.5rem)` (`:2178`, `:2184`). The `colors:` block
and the `## Colors` section are byte-unchanged (`TestDesignMDMatchesAppCSS` still passes; the diff's
first hunk is after `## Themes`).
*Review fix (P1):* the Typography section claimed to list "every size the sheet declares" and omitted
`0.875rem` — the offline banner (`.offline-banner`, `app.css:2979`). Added, and the whole
enumeration re-derived from the sheet rather than trusted: `0.7`, `0.75`, `0.8`, `0.85`, `0.875`,
`0.9`, `1`, `1.1` (`--text-title`), `1.15` rem plus `kbd`'s relative `0.85em` and one
`font-size: inherit` on `.message-subject` (not a step). Those are all 11 distinct `font-size`
declarations in the sheet, so the completeness claim is now true.

**3. The CI fix.** `.gitea/workflows/ci.yaml` lost exactly one line — the `'**.md'` glob in
`paths-ignore` — and kept `.scratch/**` and `docs/**`. A filter is a negation over changed paths: the
job is skipped only when *every* changed path matches an ignore pattern, so a **`DESIGN.md`-only
commit now runs CI** and `TestDesignMDMatchesAppCSS` executes on the one file it guards, while a
`.scratch/**`-only commit still skips. "Ignore `**.md` except `DESIGN.md`" is **not expressible** in
either filter (`paths-ignore` has no negation, and an exclusion inside `paths` cannot be re-included),
so dropping the glob is the mechanism. The cost is small because `tests/integration` does not run on
the runner — no `services:` in Host mode, and `dev_env_test.go:83` skips without the dev stack — so a
doc commit pays a hermetic gofmt/build/vet/`-race`-unit run. `docs/**` stays ignored because nothing
in `go test` reads it (every Go reference to `docs/` is a comment or skip message). The
acceptance's "CI run link in `## Comments`" stays unsatisfiable in this VM — there is no Gitea
runner and the boundary forbids a push — so the semantics above are the evidence.

**4. The blueprint.** `docs/blueprint.json` went 35 → 37 phases: `v1.9-1` backfilled (`shipped`) and
`v1.10-1` added (twelve tasks, `v1.8-1`'s key order, the append adds lines and rewrites none). All 19
dependencies mirror the issues' `**Blocked by:**` lines. `v1.10-1.11` and the phase are now
`shipped` — the file has no `open` value, so `in-progress` was the open state and both flip at
resolution. `docs/BLUEPRINT.md` was **regenerated, never edited**: two consecutive
`python3 scripts/render-blueprint.py` runs both exit 0 and leave the file byte-identical (md5
`29bf5ef740a420485a560603ca596e6d`).
*Review fix (P2):* task `v1.10-1.11`'s `file_targets` did not match this ticket's `## Files likely
touched`. Corrected both sides to the real edit set: `CHANGELOG.md` is out (deliberately untouched),
`docs/dev-environment.md`, `docs/frontend.md` and `docs/coverage.md` are in.

**5. The operational traps.** Recorded in `docs/dev-environment.md`
(`### Gotchas for the next agent`) and cross-linked from `docs/frontend.md`: (i) a full
`go test ./...` empties `test1`'s INBOX, so re-seed and verify over IMAP (`curl /mail` is not a valid
check — the row list is envelope-cache-served and reconciles on the page's first `/mail/updates` long
poll); (ii) an ad-hoc `chromedp` probe deadlocks the launching shell (open stdout, and `timeout` kills
the wrapper rather than the child). *Review fix (P2):* trap (i) now attributes the expunge correctly
— `TestFixtureCorpusSeedAndReset` (`tests/integration/fixtures_test.go`) ends its own body by running
`scripts/reset-mail.sh test1`, which expunges the corpus messages carrying `X-Webmail-Corpus: v1` +
`X-Corpus-Case`; it is not a suite-wide fixture teardown, and no other integration test touches
INBOX.

**6. The backlog this phase leaves open** (unchanged from the pass, restated so it survives):
the always-present 28px phone selection column (`ViewList.Bulk` is always true); the 0/16/36px
subject-origin drift in a mixed phone list (pinned, not fixed — a `min-width` cap would re-spend the
width ticket 05 won); and the ticket-10 gate's limits (structure not rendered pixels, no hover/focus
state, hand-maintained route rows and allowlists). Added: the blueprint render is **unguarded** —
nothing tests that `docs/blueprint.json` regenerates to the committed `docs/BLUEPRINT.md`, and the
renderer is not part of `go test`. Recorded in `docs/coverage.md` → `## Known thin spots` with the
pairing rule: if a render-consistency test is ever added, `docs/**` must leave `paths-ignore` in the
same change or the test never runs on the commit that breaks it.

**7. Version bookkeeping stays broken, recorded not fixed.** `CHANGELOG.md` still tops out at
`## [v1.7.1] - 2026-11-04`; v1.8, v1.9 and v1.10 have no `CHANGELOG` section and no tags. A phase
close is not a release, and a `## [vX.Y.Z]` heading is a release claim the tag-only workflow publishes
as its body, so none was written.

**8. Gate** (all after every edit above, in this order): `go test -count=1 ./internal/server/` → `ok …
4.770s`, exit 0; `go test -count=1 ./internal/server -run TestDesignMDMatchesAppCSS` → PASS, exit 0;
`gofmt -l .` → no output, exit 0; `CGO_ENABLED=0 go build ./...` → 0; `go vet ./...` → 0;
`go test -count=1 ./...` → 0 (`tests/integration ok 48.604s`); `python3 scripts/render-blueprint.py`
× 2 → 0 both, `docs/BLUEPRINT.md` byte-identical. Immediately after: `scripts/seed-mail.sh test1` →
"test1: appended 50 fixture messages"; IMAP `SELECT INBOX` → `OK MESSAGES = 50`. `/mail` was not
curled and nothing was served on `:8080`.
