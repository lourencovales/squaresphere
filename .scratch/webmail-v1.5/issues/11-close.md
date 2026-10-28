# 11: close v1.5

**Type:** task
**Status:** ready-for-agent
**Blocked by:** 01, 02, 03, 04, 05, 06, 07, 08, 09, 10
**Read first:** [`../spec.md`](../spec.md), `docs/adr/0017-v1.5-interaction-model.md`, `docs/compatibility.md`

## Context

The v1.5 tickets add list-header, selection, MOVE, attention folders, and search
surfaces. The close is where the plan of record, the design language, the
compatibility statement, and the release notes stop describing v1.4.

## Work

### Blueprint and statuses

- Add `status: "shipped"` to every `v1.5-1.x` task whose ticket is resolved and
  whose review is complete; leave a task without a status if it is incomplete or
  ungraded.
- Regenerate `docs/BLUEPRINT.md` with `scripts/render-blueprint.py`; do not hand
  edit the generated file.
- Mark the v1.5 spec and map as resolved; keep the grill decisions.

### Documentation

- `DESIGN.md`: add the new components without touching the frontmatter colours
  or the contrast table — list header, count, filter chips, "Earlier" divider,
  selection bar, help dialog, status footer, sender links. State that no token
  was added and no shadow or second accent was introduced.
- `docs/frontend.md`: record the selection script and the htmx-4 boundary —
  what is a fragment, what is native, what the one small script owns. Explain why
  the realtime OOB swap preserves selection by UID.
- `docs/compatibility.md`: record the additive routes (`/mail/bulk/*`,
  `/mail/attention`), the new nullable `user_settings` column, and the unchanged
  delete semantics. If the search page changes `/mail/search`'s rendering,
  record that the route and parameters are unchanged.
- `docs/adr/0017-v1.5-interaction-model.md`: correct any decision the
  implementation had to change, in a "Corrections from implementation" section;
  do not rewrite the original decision to match the code.
- `CHANGELOG.md`: one entry naming the list header, quick filter, density,
  divider, selection/action bar, keyboard additions, footer, MOVE, attention
  folders, search page, and sender context. Name the accepted limitations:
  MOVE-only, no undo, auto-created folders, body search requires a folder.
- `docs/release-notes-v1.5.md`: the short version, what an operator must do
  (nothing; no migration beyond the settings column, which the migrate binary
  applies), the accepted limitations, and the test story.

### Final gate

- `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`, `go test ./...`.
- Browser smoke at 1440×900 and 390×844 across the new surfaces.
- Independent `reviewer` pass per ticket is already recorded; the close verifies
  every ticket has one and every finding is fixed or explicitly accepted.
- No secret, credential, or browser tooling enters the root module.

## Do not

- Do not tag the release; tagging is the maintainer's call and fires the release
  workflow.
- Do not change a token, the palette, or `DESIGN.md`'s frontmatter.
- Do not claim thread support, Trash, undo, or a focus page.
- Do not leave a `v1.5-1.x` task marked shipped if its ticket is unresolved.

## Acceptance criteria

- Every `v1.5-1.x` status matches its ticket and review; `BLUEPRINT.md` is
  regenerated and drift-free.
- `DESIGN.md` documents the new components without touching the colour contract;
  the drift check passes.
- `docs/compatibility.md` lists every additive route/column and states that
  delete semantics are unchanged.
- ADR-0017 records implementation corrections, if any.
- CHANGELOG and release notes cover every user-visible change and every accepted
  limitation; no secret appears.
- Full gate green on the merged branch.
- The spec and map are marked resolved; the research brief remains the evidence.

## Verification notes

Run the renderer and `git diff --exit-code docs/BLUEPRINT.md` after regenerating
to prove no hand edit. Run the full gate and the browser smoke. Spot-check that
every ticket issue has a reviewer note or a linked review record.
