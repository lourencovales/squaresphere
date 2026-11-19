## Review — ticket 08, handler side (`internal/server/filters.go`, its tests, `templates/partials/filters.html`)

| Check | Verdict |
| --- | --- |
| 1. `Loaded` set correctly on every rendering handler | PASS (per-path table in Findings preamble; one P2: stale `Error` survives a successful write) |
| 2. Failed save followed by failed reload — submitted text | **FAIL (P1)** — text is silently discarded |
| 3. Extra `Load` per write bounded / cached connection | PASS (with a note: two dials on a dead store) |
| 4. Error branch accessibility (`role="alert"`, Retry) | PASS |
| 5. States mutually exclusive in the template | PASS (with an empty-account observation) |
| 6. Test quality (`TestFiltersRendersOneState` et al.) | PASS with gaps (write-path failure untested) |
| 7. `filters-usable-fixture-*.png` provenance | PASS with note (documented in pass/ticket, missing from the shots index) |

## Findings

**Check 1 — per-path enumeration of `Loaded`.** `reloadFilters` (filters.go:416-436) is the only writer of `Loaded`; it is reached from `filtersView` (filters.go:400), which every rendering handler uses.

| Handler | `Loaded` set? | Can it be true with a stale/empty list? | Branch matches reality? |
| --- | --- | --- | --- |
| `handleFilters` GET (:137) | yes, via `filtersView` | no — one snapshot fills list, extensions, content | yes |
| `handleFilterScript` | yes, same path | no | yes |
| `handleFilterSave` (:150) | yes via `beginFilterWrite`; save-failure path keeps `Loaded=true` with the *current* pre-write list and the submitted text — correct; success path re-loads (:180) — correct | no | yes (except the dead no-store error, P2 below) |
| `handleFilterCheck` (:183) | yes | no — check never mutates | yes |
| `handleFilterActivate` (:211) | yes; failure keeps accurate pre-write list; success re-loads | no | yes, but see P2-1 |
| `handleFilterDelete` (:318) | yes; success re-loads with `selected=""` | no | yes |
| `handleFilterBuild` (:347) | yes; no store mutation | no | yes |
| `handleFilterDeleteConfirm` (:266) | yes via `showEditor`→`filtersView`; load failure → error branch | no | yes |

"True while empty" happens legitimately: a store that answers with zero scripts renders `(no scripts yet)` under `Loaded=true`, which is accurate, not the old lie.

**P1 — failed initial load + failed write silently discards the submitted script.** `beginFilterWrite` (filters.go:393) does not check what the load returned: on `Load` failure it returns a page with `Loaded=false` and the load error (:422), and the write handlers proceed anyway. If the write also fails — exactly the "store went down while I had the editor open, I clicked Check & save" case — `page.Error` is overwritten with the write error and the page renders the `!Loaded` branch (partials/filters.html:9-11), which contains **no textarea**. The submitted body sits in `page.Script` (set at filters.go:159/:189/:356) and is never rendered; there is no redirect or flash either. `Retry` then issues a fresh GET whose load fails again — the draft is gone for good. Note the pass's claim is *almost* right: a save failure does **not** trigger a reload (the early return at :178 renders before `reloadFilters`), so save-failure-with-good-load preserves the text (pinned by `TestFilterSaveCompileErrorSurfaced`, `TestFilterSaveReportsAPlainStoreFailure`). The loss is confined to load-failure + write-failure, and the pass's residual note admits the behaviour for builder clicks but not for save/check, where the cost is highest. Smallest fix consistent with the policy: in the `!Loaded` branch, additionally render the name+textarea form echoed from the submission beneath the Retry, so the draft stays fixable; and add a write-path test with `loadErr` set.

**P2-1 — stale "could not be reached" error survives a successful write.** With a failed load in `beginFilterWrite`, a subsequently *successful* Activate/Delete still runs `reloadFilters`, whose success branch (filters.go:426-435) never clears `page.Error`. The editor then renders the old transport error beside the "Script activated." notice. Fix: reset `page.Error = ""` in the success branch — safe, because every path that sets a write error renders without calling `reloadFilters`.

**P2-2 — write path makes two store calls, and on a dead store two dials.** Healthy case: `beginFilterWrite`'s `Load` + post-write `reloadFilters` = two round trips over the cached connection — verified: `PoolFilterStore` borrows via `Manager.Do` (pool_filters.go:27, manager.go:40), which reuses the cached client and dials only when absent/dead; no nested reload, no loop. Failing store: the handlers do not short-circuit on `Loaded=false`, so a dead store takes Load + write = two dials per write request (one before this change). Bounded, but worth an explicit decision; short-circuiting trades away the "store recovered mid-request" success path.

**P2-3 — dead error assignments.** filters.go:165, 191, 218, 330 set `page.Error = "Filter editing is unavailable."`, but with no store the template renders the `filters-unavailable` branch and never reads `.Error`. Unreachable message; delete the assignments or fold into the notice.

**P2-4 — test gaps.** `TestFiltersRendersOneState` (filters_internal_test.go:158) does assert the *handler's output* via `handleFilters` with real templates, and its `assertAbsent` would fail against the old four-way page (the six fragments plus the then-missing `>Retry<`). Gaps: (a) no write-path test sets `loadErr`, so the P1 path is untested; (b) the `unavailable` subtest does not assert absence of `filters-error`/`Retry` (asymmetric with the other two); (c) no test pins that a successful write's re-render carries the fresh list — the stated purpose of the `beginFilterWrite` change.

**Check 7 — fixture captures.** Documented as synthesised in pass §3 ("a static fixture of the handler's render … **not** a served page — stated as such") and in the ticket's state-policy comments. However, `ticket-08-shots/index.md` lists only the 8 served captures and omits the two `filters-usable-fixture-*.png` entirely, so the artefact directory itself carries an undocumented-looking capture. Fix: two lines in `index.md` marking them static fixtures.

**Check 5 observation (not a defect).** With `Loaded=true` on an empty account, a failed save can co-render the compile error beside `(no scripts yet)`, `placeholder="vacation"` and "none advertised" — structurally reachable, but truthful (store answered; account really empty; error refers to the save). The ticket's design bullet ("no error notice can appear beside a script-name affordance") and its state-policy comment ("the error notice still renders inside the editor for a write failure") contradict each other; the implementation follows the state-policy comment. Flagging only so the maintainer knows the design bullet is not literally held.

Check 4 details: the error paragraph carries `role="alert"` (partials/filters.html:9); Retry is a real `<a class="btn-secondary" href="/filters" hx-get="/filters/script" …>` — keyboard reachable, works without JS via the `href`, and a plain reload of `/filters` re-runs the load, so Retry is not the only recovery. The `{{if not .Available}} / {{else if not .Loaded}} / {{else}}` chain is Go template's exclusive if/else — the picker, name field, `Server SIEVE:` cap, builder and `(no scripts yet)` option all live only inside the final `{{else}}`, so the four original contradictions are structurally impossible whenever `!Loaded`, not merely not rendered this time.

## Verdict

**CHANGES REQUESTED** — one P1 (silent loss of the submitted script on load-failure + write-failure) must be fixed or explicitly signed off before this counts as done; the P2s are small, listed corrections.

---

**Reviewer reply (≤18 lines)**
- Verdict: CHANGES REQUESTED. Checks: 5 PASS, 1 FAIL (check 2), 1 PASS-with-notes x2; findings: 1×P1, 5×P2.
- Every write path sets `Loaded` correctly — it is written only by `reloadFilters`, reached from `beginFilterWrite`/`filtersView` on all six handlers; no path renders the editor with a stale list (empty-with-`Loaded=true` only when the store genuinely answers zero scripts).
- Failed save + failed reload: a save failure does NOT trigger a reload (early return at filters.go:178), so text survives when the load was good. The lossy path is load-fail + write-fail: the `!Loaded` branch has no textarea, so the submitted script is silently discarded (no echo, no flash) — P1.
- Four contradictions: structurally impossible for `!Loaded` — the exclusive if/else-if/else chain keeps picker, `(no scripts yet)`, `placeholder="vacation"` and `Server SIEVE:` inside the `Loaded` branch only. (Empty-account failed-save co-renders error + `(no scripts yet)` truthfully; noted as an observation.)
- Fixture captures: documented as synthesised in pass §3 and the ticket comments, but `ticket-08-shots/index.md` omits them — P2.
- Three most serious: (P1) submitted script lost on load-fail + write-fail; (P2) stale "could not be reached" error survives a successful write (reloadFilters success branch never clears `page.Error`); (P2) no write-path test with `loadErr`, so the P1 behaviour is currently encoded untested.
- Suggested command for the follow-up worker: `go test -count=1 ./internal/server/`.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-08-handler.md`