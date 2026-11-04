# 06: Integration and close

**Type:** task
**Status:** resolved

## Work

Integrate the reviewed lanes, refresh `DESIGN.md` and `docs/frontend.md` with the shipped grammar, write the `CHANGELOG.md` section and release notes, update the blueprint and regenerate `docs/BLUEPRINT.md`, and run the full gate. The maintainer performs the final visual acceptance of the rendered whole and handles tag/push.

## Acceptance

- Tickets 01–05 resolved with review evidence (including screenshots).
- `gofmt`, build, vet, and full tests pass; nested browser-smoke module builds and vets.
- Documentation is drift-free; the maintainer's final eyeball accepts the rendered result.

## Blocked by

01, 02, 03, 04, 05

## Answer

Closed across commits 18ea836, e23dc14 and the review fixes: CHANGELOG `## [v1.7]` section and `docs/release-notes-v1.7.md` in the established forms (with the filters-confirm ManageSieve limitation recorded explicitly); DESIGN.md drift-swept against the shipped `static/app.css` (three stale statements fixed); `docs/frontend.md` gains the v1.7 boundary section; `docs/blueprint.json` v1.7 tasks marked shipped and `docs/BLUEPRINT.md` regenerated via `scripts/render-blueprint.py`. Tickets 01–05 are resolved with review evidence (each issue file's Answer records its reviewer verdict and screenshot location).

Independent reviewer pass (deepseek-v4.1-flash): **PASS** — every CSS value in the changelog/release notes matched the sheet, the 48rem single-width-query claim verified, blueprint JSON/MD regeneration consistent. Findings fixed in the follow-up commit: CHANGELOG's "every existing test unmodified" softened to behaviour tests (one CSS seam test legitimately moved to the token it reads), the template-reading test count corrected to five, `docs/frontend.md`'s seam-guarantee qualified to the grammar-enumerated surfaces. Verified additionally: the ticket-06 commits touch no `.scratch` files.

Full gate green on merged `v1.7` (gofmt, CGO_ENABLED=0 build, vet, `go test ./...` incl. integration after cleaning the shots tool's probe messages from the dev INBOX); `tools/browser-smoke` builds and vets. Final rendered evidence for the maintainer's eyeball: 96 screenshots at `/home/claude/webmail-shots/webmail-shots-final/` (12 surfaces × 4 viewports × 2 schemes) with programmatic `scrollWidth`-vs-viewport measurement — zero horizontal overflow; the app is live at http://127.0.0.1:8080 (built from merged v1.7). Remaining human steps: maintainer final visual acceptance, then tag and push.
