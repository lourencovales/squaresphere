# 11: close v1.5

**Type:** task
**Status:** resolved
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

## Evidence

**Statuses.** Every `v1.5-1.1`–`v1.5-1.11` task in `docs/blueprint.json` carries
`status: "shipped"`, and each description ends with a `Shipped:` sentence
describing what merged, taken from the code rather than the ticket. Every one of
tickets 01–10 is `resolved` in this directory with a review record: 01, 02, 03
and 04 have an explicit "Review fix" section and a focused re-review PASS, 05–10
are single-pass PASS with their P2 notes either closed or recorded. No ticket
was marked shipped on an unreviewed change.

**Blueprint render.** `docs/BLUEPRINT.md` was regenerated with
`python3 scripts/render-blueprint.py` and not edited by hand: two consecutive
runs produced the identical sha256 (`517e8242…ed6b`), and `git diff` on the file
is eleven one-line description changes and nothing else. The renderer does not
write statuses into the Markdown, which is why the statuses are proven from the
JSON and the shipped sentences from the diff.

**Docs.** `DESIGN.md` gained the list header, quick filter and chips, Earlier
divider, selection checkbox and action bar, help dialog, status footer, search
page and chips, and sender links as components, plus one Layout paragraph on the
`--bulk-bar-height` reserve and one clarifying sentence on the layering stack; a
closing subsection states that v1.5 adds no token, no shadow, no second accent
and no layer, and the frontmatter, `## Themes` and contrast table are untouched
(`TestDesignMDMatchesAppCSS` and `TestAppCSSTokenContrast` pass unchanged).
`docs/frontend.md` records the fragment/native/script boundary, what
`static/selection.js` owns, and why the realtime OOB swap preserves the set by
UID. `docs/compatibility.md` lists the five additive routes, the one rendering
change with unchanged path and parameters, the `list_density` column and its two
migrations, states that delete semantics are unchanged, and points at
`docs/deployment.md` §8 for the forward-only downgrade. ADR-0017 gained a
"Corrections from implementation" section (modal-first `Esc`, no focus page and
no scaffolding for one, `action=flag|unflag`, `which` in the attention URL, the
declared `--bulk-bar-height`, the cached MOVE probe against the extra
destination LIST, and the accepted no-undo / CSRF-token-in-a-GET-confirm notes)
beside the original decision, which is untouched. `CHANGELOG.md` has one `[v1.5]`
entry naming every surface and every accepted limitation;
`docs/release-notes-v1.5.md` adds the short version, the operator steps, the
limitations and the test story. The spec and map are marked resolved with the
D1–D31 record kept verbatim.

**Gate (this tree).** `gofmt -l .` clean; `CGO_ENABLED=0 go build ./...`; `go vet
./...`; `go test ./... -count=1` green (including `tests/integration` against the
dev Dovecot); `go test ./internal/storage/conformance -run
'TestConformance(SQLite|Postgres)' -count=1` green against the dev DSN; the
nested `tools/browser-smoke` module builds and vets. No secret, credential or
browser dependency entered the root module (`go.mod` unchanged).

**Browser smoke.** The stale `:8080` dev instance (started 2026-10-26 from a
deleted v1.3 worktree) was replaced with this branch's build, the dev account was
seeded, and `go run ./cmd/smoke` ran for the first time on a v1.5 tree: 17 PASS,
1 SKIP (`FRAME-REBIND`, expected), 1 FAIL — `SEARCH`. The cause is the probe, not
the page: a plain `GET /mail/search` now renders its results container with the
"Enter a search term." prompt, so the check's first evaluation after the click
reads the pre-submit document. Server-side the same query is correct (`GET
/mail/search?folder=INBOX&subject=Fixture` renders 50 rows and 3 chips), and the
same check with a 2.5s wait after the submit — in a throwaway copy of the tool,
not committed — reports `query "Fixture" rendered 50 message row(s) with 1
removable criteria chip(s); … body term under All folders refused`. Follow-up:
give the probe a navigation wait. A throwaway geometry probe (also not committed)
then exercised the new surfaces at 1440×900 and 390×844 with no failure: header
count and three chips; `?` dialog 544px/358px wide; bar visible with `1 selected`,
destination select and two attention controls, hidden again by Clear; bar
`sticky` at 1440 and `fixed` flush with the viewport bottom at 390 (80px =
`--bulk-bar-height`) with the list and the footer each reserving 80px so the last
row clears it; search page 50 rows and a removable chip; `From this sender` and
`Add to contacts` in the message header; no horizontal overflow at either width.

**Report-only findings for the reviewer.** (1) A first visit to `/mail/search`
renders "Enter a search term." inside a `role="alert"` node, so an untouched page
announces an alert; the wording is intentional and tested
(`TestSearchNoCriteriaPrompts`), but the alert role may deserve a second look.
(2) The smoke probe's missing post-submit wait (above) will fail the next agent's
gate run. Neither was changed here: this ticket is docs and statuses only.


## Close review

The close artefacts were reviewed once. The reviewer found no blocker and no
major: all eleven v1.5 tasks are shipped with code-derived descriptions, every
ticket has review evidence, the blueprint render is the JSON description diff
only, DESIGN/frontend/compatibility/ADR corrections match the code, and the
CHANGELOG/release notes name every surface and limitation. Three minor notes were
addressed: the "five bindings" wording became seven (and ADR-0017 records D8's
arithmetic slip), and `docs/compatibility.md` now names the quick filter's
additive query parameters on the existing `GET /mail/messages` route. The
`role="alert"` first-visit search prompt and the browser-smoke probe's missing
post-submit wait remain recorded follow-ups, not close blockers.
