All evidence gathered. Writing the artifact.

## Review — ticket 04, follow-up closure check

Re-verified the fix pass against the six findings from Angle A (`.scratch/ui-audit/review-ticket-04-templates.md`) and Angle B (`.scratch/ui-audit/review-ticket-04-css.md`). Read: both review artifacts, `ticket-04-followup.md`, the ticket `## Comments` (`.scratch/webmail-v1.10/issues/04-phone-density.md`), `static/nav.js` (whole file), `static/app.css` (quota rules 614–630, phone query 1811–1975, invariants), the templates, and `internal/server/mail_density_css_test.go`. Read-only; nothing executed.

| Finding | Status | Evidence |
| --- | --- | --- |
| F1 — rotation trap (A, P1) | **CLOSED** | `nav.js`: `adjust()` is now `shape()` (nav.js:36–47) — narrow: `collapse()` unchanged (`data-open-by-user`/`data-filter-active` still win); wide: `delete details.dataset.openByUser; details.open = true`. Listener attached once at top level (nav.js:76 `narrow.addEventListener("change", shape)`), not per swap. Cannot fight a user at wide width: above the breakpoint `.list-filters > summary { display: none }` (app.css:1006), so there is no summary to click — and the `toggle` listener records an opening only while `narrow.matches` (nav.js:60), so the programmatic wide open cannot read back as intent. Pinned by `TestNavScriptFollowsTheBreakpointWhenTheWindowChanges` (mail_density_css_test.go:165), which requires the literal `addEventListener("change"` — removing the listener fails the test. |
| B-P1 — quota geometry | **CLOSED** | Base `.quota-bar { width: 100% }` kept (app.css:627–629); inside the 48rem query: `.folder-quota { flex: 0 0 auto; max-width: 100%; flex-direction: row; margin-top: 0 }` (app.css:1946–1955) and `.folder-quota .quota-bar { flex: 0 1 auto; width: auto; min-width: 0 }` (app.css:1964–1967). Specificity (0,2,0) overrides the base (0,1,0), so `width: auto` removes the cyclic percentage rather than moving it; `max-width: 100%` resolves against `.folder-pane`'s definite content box and bounds the segment; `min-width: 0` + `flex-shrink: 1` lets the meter give way instead of overflowing. Pinned by `TestAppCSSPhoneSizesTheQuotaBarFromTheRow` (:213), which also asserts the base stack keeps `100%` and the phone rule states no `100%`. Quota-present render not measurable — honestly recorded (see below). |
| F2 — `.search-filters` dead code | **CLOSED** | Full read of `nav.js`: no `search-filters` or `search-more` reference remains; the header comment names only the quick filter (nav.js:5–7). Ticket Pass paragraph now carries the correction in place ("This paragraph first cited `.search-filters`… removed from `nav.js` — see the last comment") plus follow-up comment item 3. `.search-more` deliberately untouched. `TestNavScriptManagesOnlyTheQuickFilter` (:188) bans the `search-filters` substring in the served JS — re-adding it fails. |
| F3 — load shift recorded | **CLOSED** | Ticket follow-up comment item 4: "first paint shows the criteria open (307px chrome…) and the script then collapses it to 200px: **~107px of layout shift on every phone load**", mitigation explicitly rejected with the reason. Number consistent: 307 − 200 = 107, matching the pass's measured open/closed pair. |
| F4 — settle re-centring | **CLOSED** | `shape()` no longer centres; `centerSelectedFolder()` runs at load (nav.js:71) and on settle only when `event.detail.newContent` passes `replacedTheFolders` (`matches("#folder-list")` or contains it — nav.js:56–59, 79–82). A quick-filter refinement settles `#message-list` alone, so no `#folder-list` node → no centring. `#folder-list` is a real id on the strip (`partials/folder-list.html:2`), so the guard matches an actual swap. Pinned by `TestNavScriptCentresTheFolderStripOnlyWhenASwapReplacedIt` (:244). |
| B-P2 — `~105px` wording | **CLOSED** | All three sites corrected: app.css:1005 ("measured 200px closed and 307px open at 390×844, i.e. ~107px"), `mail.html:56` (~107px, 200 vs 307), `TestAppCSSPhoneCollapsesTheFilterCriteria` doc comment (:57–58). No `105px` remains anywhere (grep). |

## Honesty items (both recorded in the ticket, not only the pass artifact)

- **Rotation NOT exercised in a browser** — recorded in the ticket's dedicated "Rotation caveat" comment (structural verification only; `browser-smoke` cannot resize a live page; "No browser rotation test is claimed"). No silent implication of a verified rotate.
- **Quota-present geometry NOT MEASURABLE** — recorded in ticket comment item 2 ("NOT MEASURABLE… No such screenshot is claimed; the geometry is pinned structurally") and restated in the test's own doc comment (mail_density_css_test.go:208–210). No screenshot fabricated.

## Regressions

None found.
- `z-index`: exactly 4 occurrences — 10, 2, 5, 100 (app.css:187, 2516, 2562, 2699). `box-shadow`, `transition`, `@keyframes`, `backdrop-filter`, `!important`: 0 occurrences. Exactly one `(max-width: 48rem)` query family — 8 occurrences, unchanged (1811, 1829, 2226, 2353, 2859, 2924, 3086, 3133).
- Tickets 01–03 rules intact: `#main { flex: 1 0 auto; width: 100% }` (159–164), `.panel` (203), `.field` (218), `--text-title` (92), `.app-footer` (2728).
- JS quality: with htmx absent, the `htmx:after:settle` listener simply never fires; `shape()` at load plus the `change` listener still shape the disclosure, so the file degrades correctly. No listener leak: both the `change` and settle listeners are registered once at top level, never per settle; the `toggle` listener is one delegated listener.

## Verdict

**APPROVE.** All six findings CLOSED, no regressions, and both honesty items are recorded in the ticket itself. **Ticket 04 may be set to `resolved`.** One standing note, already recorded in the ticket (not a silent implication): the letter of the "≥ 14 rows fully inside the 844px fold" acceptance is met only on the raw fold — the footer-bounded fold measures 13 rows (14th clipped 5px) — which Angle A flagged as the parent's ruling, not this closure check's.

---

**Reply:**

- **Verdict: APPROVE** — closure check, not a fresh review.
- F1 rotation trap: **CLOSED** (shape + one-time change listener; test fails if listener removed).
- B-P1 quota geometry: **CLOSED** (cycle removed via `width: auto` + `max-width: 100%`, not moved).
- F2 `.search-filters`: **CLOSED** (no reference remains in nav.js; re-adding fails the test).
- F3 load shift: **CLOSED as recorded** (~107px = 307−200, in ticket `## Comments`).
- F4 settle re-centring: **CLOSED** (gated on `newContent` containing `#folder-list`; id real in template).
- Wording note: **CLOSED** (all three sites now state 200 vs 307, ~107px; no `105px` remains).
- Regressions: **none** (z-index ×4, banned properties 0, one 48rem family, tickets 01–03 rules intact; JS works without htmx, no listener leak).
- Honesty items both recorded in the ticket, not only the pass artifact.
- **Status may be set to `resolved`**; standing note (already recorded): 14-row acceptance met on the raw fold, footer-bounded fold measures 13 — parent's ruling, not this check's.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-04-followup.md`