# 06: close v1.3 — plan of record, changelog, release notes, DESIGN

**Type:** task
**Status:** resolved
**Blocked by:** `01`, `02`, `03`, `04`, `05`
**Read first:** [`../spec.md`](../spec.md), [`../brief.md`](../brief.md#definition-of-done-for-the-version)

## Context

The version is not closed by merging the last lane. The blueprint, the generated render, the
changelog, the release notes and `DESIGN.md` are the artefacts a later reader uses to tell a
decision from an oversight. They are written once, after every ticket's review findings are
fixed and re-verified.

## Work

1. **Blueprint** (`docs/blueprint.json`): phase `v1.3-1` tasks `v1.3-1.1` … `v1.3-1.6` move
   from `in_progress`/`open` to `shipped`; each task's description records what actually
   shipped, including any decision that moved during implementation. Run
   `scripts/render-blueprint.py` and commit the regenerated `docs/BLUEPRINT.md` — never edit
   it by hand.
2. **Plan status**: update `.scratch/webmail-v1.3/plan.md` with the merge commits and review
   outcomes, and mark each ticket file `Status: resolved` only after its review findings are
   fixed and re-verified.
3. **CHANGELOG**: a `v1.3` entry, user-visible first: surfaces, measure, reminder-consent
   move, month default. Note the accepted limitations (no in-iframe measure, no drag-and-drop
   attachments, CalDAV colours untouched).
4. **Release notes** (`docs/release-notes-v1.3.md`): what changed on each surface, the one
   behaviour change users will notice (month is the default; reminders move to settings), and
   the upgrade note that reminders now require enabling from Settings.
5. **DESIGN.md**: update the layout/type/measure sections for the login panel, the `72ch`
   prose and message measures, and the reminder location. Do not change the palette tables —
   the contrast gate's `DESIGN.md` drift check must stay green.
6. **Final gate** on the merged branch: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
   `go vet ./...`, `go test ./...`; confirm the contrast gate, the accessibility tests and the
   browser smoke evidence for every surface.
7. **Do not tag.** Pushing a `v*` tag fires the release workflow; that is the maintainer's
   call, recorded in the ticket's closing comment.

## Acceptance criteria

1. Every `v1.3-1.x` task is `shipped` with a description matching the merged code.
2. `BLUEPRINT.md` is the renderer's output (no drift), and `git status` is clean after it.
3. The changelog and release notes name every user-visible change and every accepted
   limitation; no secret or dev credential appears in either.
4. `DESIGN.md` describes the shipped measures and the reminder location, and the drift check
   passes.
5. The full gate is green on the merged branch, and the six ticket files are `resolved` with
   their review evidence.
