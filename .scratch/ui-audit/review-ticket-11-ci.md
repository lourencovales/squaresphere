All checks verified. Here is the complete artifact:

```markdown
# Review — ticket 11, CI change and recorded operational traps

Reviewed: `.gitea/workflows/ci.yaml` (full diff vs HEAD via watchdog: one deleted line + the
header comment, nothing else), `docs/dev-environment.md` gotchas, `docs/frontend.md` check
paragraph, `.pi/skills/design/baseline-ui/SKILL.md`, `.scratch/webmail-v1.10/issues/10-*`
(date line), against the ticket, `ticket-11-pass.md` §C/§D and the audit artefacts. Read-only;
nothing run or edited.

## Verdict table

| # | Check | Verdict |
|---|-------|---------|
| 1 | Change achieves its purpose (`paths-ignore` semantics) | **PASS** |
| 2 | `docs/**` still ignored — coherent? | **PASS** (with a P2 note) |
| 3 | Cost of removing `**.md` | **PASS** |
| 4 | Nothing else weakened | **PASS** |
| 5 | Both operational traps accurate and actionable | **PASS** |
| 6 | Skill correction complete | **FAIL** |
| 7 | Ticket-10 date correction | **PASS** |

## Findings

**1. P1 — `SKILL.md`'s empty-state bullet names classes ticket 06 deleted.**
`.pi/skills/design/baseline-ui/SKILL.md:169-170` still says "MUST give empty states one clear
next action (`.message-empty`, `.search-empty`, `.folder-empty`, `.calendar-unavailable`)". This
phase renamed them: `static/app.css:237` has one `.empty-state` rule, and all eight partials now
render `class="panel empty-state"` (message-list, folder-list, search, calendar, contacts,
realtime); `grep` finds no `message-empty`/`search-empty`/`folder-empty` in `app.css` or
`templates/`. Only `.calendar-unavailable` (`app.css:2902`) survives from the list. Smallest fix:
rewrite the bullet to name the one `.empty-state` idiom plus the two unavailable-state slots
(`.calendar-unavailable`, `.filters-unavailable`). The pass claims the empty-state idiom was
documented in DESIGN.md but left the skill's stale enumeration behind — so check 6's "no other
claim in that skill is now contradicted" fails.

**2. P2 — `SKILL.md`'s type-size list still omits `0.875rem`.** The corrected list
(`SKILL.md:91-96`) claims "the sizes already in `app.css`" are `0.7 / 0.75 / 0.8 / 0.85 / 0.9 /
1 / 1.1` (+ kbd `0.85em`, subject `1.15rem`), but the sheet also declares `font-size:
0.875rem` on `.offline-banner` (`app.css:2979`). A pre-existing size, so not caused by this
phase, but the enumeration is presented as exhaustive and is not. Smallest fix: add
`0.875rem (offline banner)` to the list. (Cross-check for the DESIGN.md reviewer: the same
omission is in DESIGN.md's nine-step enumeration.)

**3. P2 — trap (i) wording: "fixture teardown" is one reset inside the fixtures test, not a
suite-wide teardown.** `tests/integration/fixtures_test.go` performs the expunge in the test
body ("resets and asserts the fixture messages are expunged", :50, :114); other integration
files explicitly avoid touching INBOX (`send_test.go:4`, `idle_test.go:11`). The operational
conclusion (a full `go test ./...` leaves `test1`'s INBOX empty; re-seed and verify over IMAP)
is correct and the entry says exactly what to do, but the mechanism is misdescribed by one
word. Envelope-cache claim verified: the row list is cache-served and the arm-time reconcile on
the first `/mail/updates` long poll is pinned by `TestRealtimeReconcilesOnArm`
(`server/realtime_internal_test.go:114`). Optional fix: "the fixtures test's final reset
expunges `test1`'s INBOX".

**4. P2 — `docs/**`-only commits still skip CI, and nothing guards the blueprint render.**
Verified: no Go file reads anything under `docs/` — every hit is a comment citation or a skip
message; `scripts/render-blueprint.py` is not part of `go test`. So the remaining ignore set is
coherent today, and `docs/**` should **not** be narrowed now (narrowing buys nothing the suite
reads). Residual risk, pre-existing and unchanged: an edit to `docs/blueprint.json` without
regenerating `docs/BLUEPRINT.md` runs no gate. If that ever gets a render-consistency test,
`docs/**` must come out of `paths-ignore` at the same time — record that pairing wherever the
test is introduced.

## Check details

- **Check 1 — PASS.** `paths-ignore` is a negation over changed paths: the job is skipped only
  when *every* changed path matches an ignore pattern. (a) A `DESIGN.md`-only commit: DESIGN.md
  matches neither `.scratch/**` nor `docs/**` → **the job runs**, and `TestDesignMDMatchesAppCSS`
  now executes. (b) A `.scratch/**`-only commit: every path matches `.scratch/**` → **still
  skips**, as the acceptance requires. (c) A mixed commit (`DESIGN.md` + any ignored path): not
  all paths are ignored → **runs**. Both `push` and `pull_request` share the `&noncode`/`*noncode`
  anchor, so PRs get the same fix. The header comment states the reason with the test citation.
- **Check 2 — PASS** (see finding 4).
- **Check 3 — PASS.** The job does **not** run `tests/integration`: the runner has no services
  and `dev_env_test.go:83` skips when the dev stack is absent, so the ~48s integration run from
  the pass's local gate is not part of a CI doc-commit run. The real cost is gofmt, cgo-free
  build, vet, `-race` unit tests + coverage, and the shrinkage gate — a hermetic, cache-warm
  run. The ticket budgets exactly this ("a cache-warm test run"); acceptable. On the narrower
  alternative: `paths-ignore` has no negation, and in `paths` an exclusion pattern cannot be
  re-included, so "ignore `**.md` except `DESIGN.md`" is not expressible in either filter. The
  only true narrowing would be a separate workflow with `paths: ['DESIGN.md',
  'static/app.css']` running just the seam test — not worth a second job today.
- **Check 4 — PASS.** The working-tree delta touches exactly eight files; `ci.yaml`'s diff is
  the one deleted glob plus the comment. No `paths:` filter added, no `continue-on-error`
  anywhere in the file, no change to `go test` invocations, permissions, caching, `needs`/`if`
  or `release.yaml`. No code change can now be skipped that wasn't before — the change only
  widens what runs.
- **Check 5 — PASS.** Both traps sit in `docs/dev-environment.md` → `### Gotchas for the next
  agent` (the pre-existing section), state cause and remedy, and `docs/frontend.md:296-304`
  cross-links them with a two-rule summary so the frontend reader meets them. Trap (ii) matches
  the pass's recorded observation (two deadlocks 4+ min; `timeout` kills the wrapper, not the
  child) and gives the harness path plus a concrete mitigation. One wording nit (finding 3).
- **Check 6 — FAIL** (findings 1–2). The type-scale list fix itself is in (`0.9rem` present;
  `0.7`/`0.75`/`0.8`/`0.85`/`1`/`1.1` verified against `app.css` font-size values; `0.9rem`
  correctly glossed "every field label" — `.field label`, `app.css:276`, plus the four other
  field rules), but the skill is still contradicted by the empty-state rename and the
  `0.875rem` size. Hover/disabled: the skill makes no claim this phase refutes;
  `letter-spacing` — the skill's "NEVER modify unless explicitly requested" now coexists with
  the `.mode-badge` exception documented in DESIGN.md, worth a one-word "except the documented
  `.mode-badge`", not blocking.
- **Check 7 — PASS.** `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md:327`:
  `2026-10-06` → `2026-11-19`, one line, the watchdog diff of the file shows no other hunk.
  Date agrees with the pass record (host clock 2026-11-19).

## Verdict

**CHANGES REQUESTED** — the CI change, the traps, the docs cross-link and the date fix are
approved as-is; the request is confined to finishing the skill correction it started: rename
the dead empty-state classes (P1) and add the `0.875rem` size (P2). Two P2 wording/notes
(finding 3, finding 4) are optional.
```

---

Reply (verdict summary):

- **Verdict: CHANGES REQUESTED** — 6/7 PASS, 1/7 FAIL (skill correction incomplete).
- **DESIGN.md-only commit now runs CI:** yes — `paths-ignore` skips only when *every* changed path is ignored; DESIGN.md matches neither remaining glob.
- **`.scratch`-only commit still skips:** yes; a DESIGN.md + docs/.scratch mixed commit also runs.
- **Narrow `docs/**` too?** No — nothing under `docs/` is read by `go test`; but record that narrowing becomes mandatory if a blueprint render-consistency test is ever added (currently nothing guards `blueprint.json` → `BLUEPRINT.md` regeneration; P2).
- **Cost judgement:** acceptable — `tests/integration` does not run on the runner (no services, skipped by `dev_env_test.go`), so a doc-only commit pays a hermetic gofmt/build/vet/`-race`-unit run; "ignore `**.md` except DESIGN.md" is not expressible in either filter, so this is the correct mechanism.
- **Traps accurate and actionable:** yes, both verified against code (`fixtures_test.go` final reset; `TestRealtimeReconcilesOnArm` for the cache-reconcile claim; chromedp deadlock matches pass artifacts); one P2 wording nit — the expunge is the fixtures test's in-body reset, not a "fixture teardown", and not every integration test does it.
- **Skill correction complete?** No: type list itself is in, but the empty-state bullet still names `.message-empty`/`.search-empty`/`.folder-empty`, all renamed to `.empty-state` by ticket 06 (P1), and the size list omits the sheet's `0.875rem` on `.offline-banner` (`app.css:2979`, P2).
- **Top three findings:** (1) P1 stale empty-state class names in `SKILL.md:169-170`; (2) P2 missing `0.875rem` from the exhaustive size enumeration; (3) P2 "fixture teardown" mischaracterisation in the INBOX gotcha.
- **Artifact path:** `/home/claude/webmail/.scratch/ui-audit/review-ticket-11-ci.md`