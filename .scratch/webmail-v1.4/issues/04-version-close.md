# 04: close v1.4 — blueprint, ADR correction, changelog, release notes, DESIGN

**Type:** task
**Status:** resolved
**Blocked by:** `01`, `02`, `03`
**Read first:** [`../spec.md`](../spec.md), [`../brief.md`](../brief.md#definition-of-done-for-the-version),
[`../webmail-v1.3/issues/06-version-close.md`](../../webmail-v1.3/issues/06-version-close.md)
(the same close, one version earlier)

## Context

The version is not closed by merging the last lane. The blueprint, the generated render, the
ADR correction, the changelog, the release notes and `DESIGN.md` are what a later reader uses
to tell a decision from an oversight — and ADR-0016 still says the icons deliberately stay
blue, which becomes false the moment ticket `02` lands.

## Work

1. **Blueprint** (`docs/blueprint.json`):
   - Add phase `v1.4-1`, "Phase D: branding chrome and the carried cleanups", with tasks
     `v1.4-1.1` … `v1.4-1.4` mirroring the four tickets. Move each to `shipped` with a
     description that records what actually shipped, including any decision that moved during
     implementation.
   - Correct the stale `v1.0-2.1` task: `.scratch/webmail-v1.0/issues/10-security-followups.md`
     is `resolved` and every finding in it is fixed with a test or accepted with a reason, so
     the task moves to `shipped` with a description saying so.
   - Leave `v1.0-1.3` unset and say why in its description: its part 3, the external human
     security review, is still outstanding and no agent may claim it. Do not invent a status
     the vocabulary does not have.
   - Run `scripts/render-blueprint.py` and commit the regenerated `docs/BLUEPRINT.md`; never
     edit the render by hand.
2. **ADR-0016** (`docs/adr/0016-ui-design-direction.md`): correct decision 8 and the
   follow-ups row so they record that the branding ticket shipped — dual `theme-color`, a
   dark-value manifest, and a recoloured mark on the original geometry. Keep the original
   deferral sentence as history and add the resolution beside it; do not rewrite the decision
   as though it had always been done.
3. **`DESIGN.md`**: add the chrome to the document — the two `theme-color` values and their
   source tokens, the manifest's single-value limitation, the icon palette, and the maskable
   safe zone. Do not change the palette tables or anything the drift check reads; the
   `## Themes` values must stay byte-identical.
4. **`CHANGELOG.md`**: a `## [v1.4] - <date>` entry, user-visible first. Name the tab/PWA
   chrome, the splash, the icon palette, the settings focus clearance, and the blueprint status
   correction if a reader would care. Record the accepted limitation that the manifest cannot
   follow the OS theme.
5. **`docs/release-notes-v1.4.md`**: what a user sees (no more blue tab strip, the icon on the
   home screen, no field trapped under a Save), what an operator needs (nothing — no config,
   no migration, no protocol change), and the one limitation.
6. **Plan and spec status**: update `.scratch/webmail-v1.4/plan.md` with the merge commits and
   review outcomes and mark every ticket file `Status: resolved` only after its review findings
   are fixed and re-verified; set `spec.md`'s status to resolved.
7. **Final gate** on the merged branch: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
   `go vet ./...`, `go test ./...`; confirm the v1.2 contrast gate, `TestDesignMDMatchesAppCSS`
   and the accessibility tests are green.
8. **Do not tag.** Pushing a `v*` tag fires the release workflow; that is the maintainer's
   call, recorded in the ticket's closing comment.

## Acceptance criteria

1. The `v1.4-1.x` phase exists with every task `shipped` and a description matching the merged
   code, and `BLUEPRINT.md` is the renderer's output (no drift; `git status` clean after it).
2. `v1.0-2.1` is `shipped` with a description that matches its resolved issue file;
   `v1.0-1.3` still has no status and its description states the outstanding human review.
3. ADR-0016 records the branding outcome beside the deferral rather than replacing it, and
   `DESIGN.md` describes the chrome without touching the tokens the drift check reads.
4. The changelog and release notes name every user-visible change and the accepted limitation;
   neither contains a secret or a dev credential.
5. The full gate is green on the merged branch and the four ticket files are `resolved` with
   their review evidence.
