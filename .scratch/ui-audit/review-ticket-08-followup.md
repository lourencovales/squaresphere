All nine items verified against source. Final artifact below.

---

# Ticket 08 fix pass — closure re-verification

Reviewer scope: read-only closure check of the follow-up pass against `review-ticket-08-handler.md` (1 P1 + 5 P2) and `review-ticket-08-css.md`. Verified in `internal/server/filters.go`, `templates/partials/filters.html`, `internal/server/filters_internal_test.go`, `static/app.css` (filters region + invariants). Read-only; nothing run.

| # | Item | Status | Evidence |
| --- | --- | --- | --- |
| 1 | P1 — submitted text preserved | **CLOSED** | `beginFilterWrite` echoes `content` into `page.Script` and sets `Submitted` (filters.go:413-417); on `!page.Loaded` it sets `page.Selected = submittedName` (name echo, :419-425) and renders before returning `false` — the write is never dialed. The branch is reached identically from save/check/build (all three delegate to `beginFilterWrite`; build's own `page.Script` re-assignments at :356-360 sit after the early return and never run in the draft path). The draft `<textarea>` (filters.html:20) renders `{{.Script}}` with the submitted text, a real name input, CSRF hidden field, and a plain `method="post" action="/filters/save"` "Save again" form — recoverable with no JS. Nothing after the echo can drop the text: `Submitted` is only read when `!Loaded`, and with content `""` there is nothing to lose (no draft form, `Retry` alone suffices). |
| 2 | Draft branch is one truthful state | **CLOSED** — yes, single truthful state | The `{{if .Submitted}}` draft block sits entirely inside the exclusive `{{else if not .Loaded}}` chain (filters.html:9-24); picker, `(no scripts yet)`, `placeholder="vacation"`, `Server SIEVE:` cap and rules builder live only in the final `{{else}}` (filters.html:27-160). Structurally impossible to co-render. The new test also asserts all six editor fragments are absent from the draft render. |
| 3 | P1 tested red | **CLOSED** — would fail on revert | `TestFilterWritesKeepTheSubmittedScriptWithAnUnreadableStore` (filters_internal_test.go:338-407) covers save/check/build and asserts presence of the draft hint, `action="/filters/save"`, `value="work"`, the submitted `keep;\nstop;\n`, `>Save again<`, and absence of all six editor fragments; `loadCalls == 1` and `saveCalls==0 && activated==[] && delete==[]`. Against the old code every presence assertion fails (the `!Loaded` branch had no textarea), `loadCalls` is 2 (begin-load + post-write `reloadFilters`), and the fake store records 1 save — the exact P1. Judged from the assertions, not the pass's §4 claim. |
| 4 | P2-1 stale error cleared | **CLOSED** — safety argument verified, not just asserted | `reloadFilters`' success branch sets `page.Error = ""` with the invariant in a comment (filters.go:456-459). I re-read every handler: save (name-missing, Save error), check (Check error), activate (Activate error), delete (name-missing, Delete error) and build (generate/unknown action) each `renderFilters` and `return` before any `reloadFilters` — the claim holds in the code. Pinned by `TestReloadFiltersClearsAStaleError` (:415-436) and the no-`filters-error` assertion in `TestFilterActivateAndDelete` (:494-500). |
| 5 | P2-2 short-circuit | **CLOSED** | `beginFilterWrite` returns `false` on `!Loaded` after rendering, so a dead store costs one dial (`loadCalls == 1` asserted). Trade-off recorded twice: pass §2 row 2 ("a store that recovers mid-request is not saved through that request; the user clicks Save again, which cannot lose the text") and the function's doc comment. The "Save again" form re-POSTs the echoed name+content, so retry cannot lose the draft. |
| 6 | P2-3 dead assignments deleted | **CLOSED** | Grep for "Filter editing is unavailable" in `internal/server/`: zero matches (the string survives only in the template's `filters-unavailable` branch). All four sites save/check/activate/delete now render that branch as the only no-store message; `true` from `beginFilterWrite` implies a wired, loaded store per the doc comment. |
| 7 | P2-4 test gaps | **CLOSED** | (a) write-path with `loadErr` covered in all three subtests. (b) The `unavailable` subtest (filters_internal_test.go:185-188) now asserts `filters-error` and `>Retry<` are absent. (c) `TestReloadFiltersClearsAStaleError` pins the reset *and* the fresh list. Honesty confirmed: pass §4 item 4 states the new absences "cannot go red against the previous markup … a tightened assertion, not a behaviour change". |
| 8 | `.filters-delete` boxed | **CLOSED** | Template: `<a class="filters-delete btn-secondary" …>` (filters.html:45). Styled solely by the existing `.filters a.btn-secondary` rule (app.css:1897-1907) from existing tokens (`--surface-muted`, `--border-control`, `--radius`, `--text`) — no new colour, radius or selector; a shared `min-height` override in the 48rem query (app.css:1954-1957). Measurements documented: 45.7×22.5/y183.1 bare → 71.7×36/y176.4 in pass §3, and the bare 45.7×22.5 in the app.css comment; pinned by `TestFiltersActionsAndRowsShareOneControlColumn` (:238-241). |
| 9 | No regressions | **CLOSED** | Invariants re-grepped: `z-index` appears exactly 4× (10/2/5/100, none new); all 8 width queries are `@media (max-width: 48rem)` (one breakpoint family); `filter:` absent (only "filter" in a comment, app.css:992); no `box-shadow`/`transition`/`@keyframes`/`backdrop-filter`/`!important` anywhere in app.css; `.filters a.btn-secondary` introduces no colour token or radius. Wins re-measured and documented in pass §3 (922/922 @1440, 348/348 @390, 0px If/Then columns, boxed Revert/Retry/Delete, whole placeholders). Working-tree delta touches only ticket-08 files (`filters.go`, template, tests, app.css, ticket issue comment, `account_pages_css_test.go` already part of the pass) — tickets 01–07 surfaces untouched. |

## New concerns

None. (Noted, not a concern: the draft branch's pixels are unmeasured — pass §6 states so honestly; its markup is test-pinned, and neither the served app nor a fixture can produce load-failure + submission.)

## Verdict

**APPROVE.** One P1 and five P2s closed; the P1 fix renders the draft branch as a single truthful state with the submitted text intact and would fail every way on revert. Ticket 08 may be set to `resolved`.

---

**Reviewer reply (≤15 lines)**
- Verdict: **APPROVE** — all nine items **CLOSED**.
- 1 P1 text-preserved: CLOSED. 2 one-truthful-state draft branch: CLOSED (yes, single truthful state — no picker/(no scripts yet)/`placeholder="vacation"`/SIEVE cap/builder; exclusive if/else chain). 3 P1 test red-on-revert: CLOSED (yes — presence, `loadCalls==1`, no store write all fail against the old code).
- 4 stale-error clear with code-verified safety argument: CLOSED. 5 short-circuit + recorded trade-off: CLOSED. 6 four dead assignments deleted: CLOSED. 7 test gaps a/b/c + honesty note: CLOSED.
- 8 `.filters-delete` boxed via `btn-secondary`, existing rule, no new tokens, measurements documented: CLOSED.
- 9 no regressions: CLOSED — z-index exactly 4, one 48rem family, `filter:` absent, no banned properties, no new colour/radius, tickets 01–07 untouched.
- New concern: none.
- Ticket 08 may be set to `resolved`.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-08-followup.md`