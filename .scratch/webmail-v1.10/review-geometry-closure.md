## Review

**Limitation (labelled, affects confidence not the verdicts):** I have no shell tool, so `git show 42a2a74` was **not** run. `watchdog_diff` shows a clean tracked tree (only untracked scratch/capture files), so what I reviewed is the working-tree content of the three named files; I could not independently confirm that `HEAD == 42a2a74`. Everything below rests on that assumption.

### Finding-by-finding

1. **P1 wrong-target false pass — FIXED.** `target()` (`cmd/geometry/main.go:184-197`) returns an error when neither `-base` (default `""`, `main.go:172`) nor `WEBMAIL_SMOKE_BASE` is set; `main()` calls `fail(2, …)` before credentials or capture (`main.go:182-184`), so both `-check` and `-update` refuse. Guidance names the command to run and explains why (go:embed, green-about-wrong-tree). `compare()` now takes `base` (`main.go:594`) and the summary prints "measured against <base>" beside the baseline's own provenance (`main.go:668-670`). A mismatch prints a 5-line `WARN:` block before the metric lines (`main.go:596-605`). **Prominence judgement: adequate.** On a green run the block is blank-line-isolated above the 110 `✓` lines and the final summary repeats both bases, so a human reading the tail still sees the mismatch. Residual note: exit code is unchanged (warn, not fail, per the earlier ruling), so automation that reads only exit status still misses it — the summary line is the fallback for that reader.
2. **P2 loose selector — FIXED.** `route` now carries `section` per route (`main.go:155-162`, `#main > section.mail/.calendar/.contacts/.settings/.compose` at `main.go:168-180`); `metricsJS(rt.section)` splices that selector in (`main.go:386-389`) instead of `document.querySelector('#main > section')`. A non-matching selector yields `contentLeft = nil`, each probe errors on `r.ContentLeft == nil` (e.g. `main.go:466`, `main.go:497`, `main.go:515`), and the error names `r.Section`, which echoes the actual selector (`raw.Section`, `main.go:381`). The error path routes to `fail(2, "measurement failed: …")` (`main.go:218-220`) — loud, exit 2, no neighbour measurement.
3. **P2 README provenance — FIXED.** README (`README.md:216-218`) now says "The viewport set is not part of it: every metric carries its own `viewport`", which matches the `provenance` struct (`main.go:114-121`, no viewports field) and the baseline. No other README statement I read is now false except the intro paragraph, see stale-instruction finding below.
4. **P2 sticky footer — FIXED and genuinely non-vacuous.** `mail.footer-gap` = `innerHeight − (footer.top + footer.height − scrollY)` (`main.go:454-457`) after `window.scrollTo(0, 600)` with a settle (`main.go:262-269`, `mailScroll = 600`, `main.go:69`). The `scrollY <= 0` guard (`main.go:447-449`) errors → exit 2, so a silently failed scroll cannot pass. **600px is short enough at all three viewports:** the followup's red proof against a `position: static` footer reads −999.0 / −1029.5 / −973.5 at 1440/390/768, which back-solves to document bottoms ≈2499 / 2473.5 / 2473.5 — i.e. a static footer sits ~970–1030px *below* the viewport bottom at scroll 600 everywhere, so coincidence with the viewport bottom is ~1000px away, not marginal. Values pinned 0 ±2 at 3 viewports × 2 themes (baseline lines 331-389). Red proof fails only the 6 new entries, green reverts.
5. **P2 determinism wording — FIXED.** README "Reproducibility, honestly" (`README.md:248-262`) states the byte-identical result as a measurement "on this machine, against the same server", lists the structural defences (400ms settle, awaited `document.fonts.ready`, 0.1px rounding), states the no-`@font-face` fact, and explicitly disclaims stronger guarantees ("a run under a different font stack, a slower machine or a Chrome change is not guaranteed…"). The overflow paragraph (`README.md:157-160`) is honestly reworded. Nothing overclaims.

### Also judged

- **Metric count 104 → 110 — SOUND.** The full name census of `geometry-baseline.json` is exactly the old metric set plus `mail.footer-gap` ×6 (1440/768/390 × dark/light, values 0, tol 2): no entry dropped, renamed, or re-toleranced. Arithmetic: mail 8 named metrics ×6 = 48, calendar 6+2, compose 6+6, contacts/settings 6+6, `overflow.horizontal` 30 = 110 ✓. Nothing else moved (followup: 104/104 values reproduced; red proofs touch only footer-gap and the mutated calendar cell).
- **Provenance `:8081` — correct** (baseline lines 1-9: base `http://127.0.0.1:8081`, chrome 155.0.8059.39, commit `c287cef` — the same capture-before-commit parent-commit pattern accepted in the previous review).
- **Stale instruction found (P2, report-only).** The README intro (`README.md:12-17`) still says "Every command … address the app at `http://127.0.0.1:8080` (override with `-base` or `WEBMAIL_SMOKE_BASE`)". For `cmd/geometry` that is now false: there is no default and override is required. The geometry sections correct it later, but a reader of the intro alone is told the wrong thing. Smallest fix: scope that sentence to smoke/diag/shots or add "(geometry has no default — see the baseline section)". The earlier record `geometry-lane.md:15` also still documents the old `:8080` default and shows `-check` against `:8082` — that is a dated review record and `geometry-lane-followup.md` states it supersedes it, but `geometry-lane.md` itself carries no superseded pointer; note-only.
- **No weakening.** Tolerances unchanged (`tolEdge 2, tolOverflow 0`, `main.go:80-90`); guards unchanged or strengthened (min-rows, nil-element checks, `scrollY` guard *added*); the bare-command and combined-flags refusals (`main.go:180-186`) are new fences, not removed ones. Baseline values carried over identical, so green was earned, not arranged.

### Merge verdict: OK — lane closed with findings

All five findings fixed; one new P2 (README intro paragraph, above).

---

```
VERDICT: CLOSED WITH FINDINGS
1. P1 wrong-target false pass: FIXED — exit-2 refusal for both -check/-update, base printed in summary, WARN block on mismatch (prominent enough; note automation reading only exit code still misses it).
2. P2 loose selector: FIXED — per-route section selector, missing section fails exit 2 with the selector named.
3. P2 README provenance: FIXED — "viewport set" claim corrected to per-metric viewport, matches the struct.
4. P2 sticky footer: FIXED — non-vacuous (600px is ~1000px short of document bottom at all three viewports per the red proof), scrollY==0 guard errors exit 2.
5. P2 determinism wording: FIXED — evidence vs structural claims separated, nothing overclaimed.
Metric count: 110 verified — six additions are all mail.footer-gap; no dropped/renamed/re-toleranced entry.
Stale instruction: README.md:12-17 intro still says every tool defaults to :8080 — false for geometry (no default); scope the sentence. geometry-lane.md:15 keeps the old default text but is superseded by geometry-lane-followup.md (no pointer on the old record itself).
Future reader note: the WARN block is warn-not-fail by design; only the summary tail names both bases, so exit-code-only automation can still go green on a foreign build.
Limitation: no shell tool, git show 42a2a74 not run; reviewed the clean working tree assumed to equal 42a2a74 — labelled, does not change verdicts.
```

--- ARTIFACT (runtime will persist to `/home/claude/webmail/.scratch/webmail-v1.10/review-geometry-closure.md`) ---

```markdown
# Review: geometry lane — closure of the five findings on `42a2a74`

Reviewer: reviewer subagent, fresh context, 2026-11-19. Bounded to the five findings in
`review-geometry-lane.md` plus the three named closure questions. Files read:
`cmd/geometry/main.go`, `geometry-baseline.json` (provenance + metric census + footer-gap
entries), `README.md`, `geometry-lane-followup.md`, `geometry-lane.md`, `review-geometry-lane.md`.

**Limitation (labelled):** no shell tool available, so `git show 42a2a74` was not run.
`watchdog_diff` shows a clean tracked tree (only untracked scratch/capture files), so the
reviewed content is the working tree, assumed equal to `42a2a74`; HEAD could not be
independently confirmed. No server touched, no capture run, no edits (read-only boundary).

## Findings, one line each

1. **P1 wrong-target false pass — FIXED.** `target()` (`main.go:184-197`) errors when neither
   `-base` (flag default `""`, `main.go:172`) nor `WEBMAIL_SMOKE_BASE` is set; `main()` calls
   `fail(2, …)` before credentials or capture (`main.go:182-184`), covering both `-check` and
   `-update`; guidance names the command and the go:embed reason. `compare()` takes the
   effective `base` (`main.go:594`) and the summary prints "measured against <base>" beside
   the baseline's provenance (`main.go:668-670`); a mismatch prints a blank-line-isolated 5-line
   `WARN:` block before the metric lines (`main.go:596-605`). Prominence: adequate — the
   summary tail repeats both bases, so a human reading the end of a green run still sees it.
   Residual note: warn-not-fail (per the earlier ruling), so automation reading only the exit
   code can still go green on a foreign build.
2. **P2 loose selector — FIXED.** `route.section` per route (`main.go:155-180`),
   `metricsJS(rt.section)` splices it (`main.go:386-389`); a non-matching selector yields
   `contentLeft = nil`, the probe errors naming `r.Section` (the echoed selector,
   `main.go:381`), and capture failure routes to `fail(2, …)` (`main.go:218-220`). No
   neighbour measurement path remains.
3. **P2 README provenance — FIXED.** "The viewport set is not part of it: every metric carries
   its own `viewport`" (`README.md:216-218`) matches the struct (`main.go:114-121`).
4. **P2 sticky footer — FIXED, non-vacuous.** `mail.footer-gap` =
   `innerHeight − (footer.top + footer.height − scrollY)` (`main.go:454-457`) after
   `scrollTo(0, 600)` + settle (`main.go:262-269`); `r.ScrollY <= 0` errors → exit 2
   (`main.go:447-449`). 600px is short at all three viewports: the static-footer red proof
   reads −999.0 / −1029.5 / −973.5 at 1440/390/768, back-solving to document bottoms ≈2499 /
   2473.5 / 2473.5 — a static footer sits ~970–1030px below the viewport bottom at scroll
   600, so coincidence is ~1000px away, not marginal. Pinned 0 ±2 at 3 viewports × 2 themes
   (baseline lines 331-389); red proof fails only the 6 new entries, reverts green.
5. **P2 determinism wording — FIXED.** "Reproducibility, honestly" (`README.md:248-262`)
   states the byte-identical runs as a measurement on this machine, lists the structural
   defences (400ms settle, awaited `document.fonts.ready`, 0.1px rounding), the no-`@font-face`
   fact, and explicitly disclaims stronger guarantees; the overflow paragraph
   (`README.md:157-160`) is honestly reworded. Nothing overclaims.

## Closure questions

- **Metric count 104 → 110 — sound.** Full name census of `geometry-baseline.json`: old set
  plus `mail.footer-gap` ×6 (1440/768/390 × dark/light, value 0, tol 2). No entry dropped,
  renamed, or re-toleranced. Arithmetic: mail 8 named ×6 = 48, calendar 6+2, compose 6+6,
  contacts/settings 6+6, `overflow.horizontal` 30 = 110 ✓. Followup: 104/104 values
  reproduced against `:8081`, only note changes on the 12 `page.content-left` entries.
- **Provenance `:8081`** (`baseline lines 1-9`): correct, chrome 155.0.8059.39, commit
  `c287cef` (parent-commit capture-before-commit pattern, same as previously accepted).
- **Stale instruction (P2, report-only):** README intro `README.md:12-17` still says "Every
  command … address the app at `http://127.0.0.1:8080` (override with `-base` or
  `WEBMAIL_SMOKE_BASE`)" — false for `cmd/geometry`, which has no default and requires a
  target. Smallest fix: scope that sentence to smoke/diag/shots. The earlier record
  `geometry-lane.md:15` still documents the old `:8080` default; it is dated history and
  `geometry-lane-followup.md` states it supersedes it, but `geometry-lane.md` itself carries
  no superseded pointer (note-only).
- **No weakening:** tolerances unchanged (`tolEdge 2`, `tolOverflow 0`, `main.go:80-90`);
  guards unchanged or strengthened (`scrollY` guard added; bare-command and
  combined-flags refusals are new fences); baseline values carried over identical, so the
  green run was earned, not arranged.

## Verdict

CLOSED WITH FINDINGS — all five findings fixed; one new P2 (README intro paragraph claims a
`:8080` default "every command" no longer has for geometry); no tolerance weakened, no guard
removed, no coverage lost.
```