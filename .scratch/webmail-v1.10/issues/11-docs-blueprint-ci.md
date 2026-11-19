# 11: Documentation, blueprint and CI bookkeeping

**Status:** open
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
`.gitea/workflows/ci.yaml`.

## Comments

- No passes yet.
