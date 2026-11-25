# Engineering lessons — a cumulative log (started at v1.10)

Originally written for the v1.10 UI-composition phase and kept as a running log: later
versions append lessons and close items rather than starting a new file, so the incidents stay
readable beside the check that caught them next time.

**v1.10.** Twelve tickets, thirteen commits (`50f6856..1e5ca91`). The diagnosis: the repo had a
test-pinned token and palette layer and **no structural layer**, so every surface could invent its
own heading, panel, field layout and footer, and nothing failed. Ticket 10 built the positive gate
that makes the primitives non-optional.

Read this before you implement a ticket that cites a number, write a gate, or record a claim. Trail:
`.scratch/webmail-v1.10/issues/` (per-ticket `## Comments`) and `.scratch/ui-audit/` (pass reports,
two-angle reviews, closure checks, final sweep).

## Lessons

### 1. Re-derive a ticket's numbers against the render

**Claim.** A ticket's numbers are hypotheses. **Incident.** Five tickets this phase asked for a
result their own stated mechanism could not produce: ticket 05's ≥150px subject lane applied to a
`.message-row` rule the app never renders (bulk selection is always on, so the rendered row measures
124px — `review-ticket-05-css.md`); ticket 06's grouped `border-color` hover rule, which would have
made `.btn-primary` a no-op because its rest border is already `--accent`; ticket 09's `1.5rem`
`max-height` that can never bind (one row is 22.4px) and its "+N more" affordance for a clip that
happened only on desktop; ticket 10's first `declaredValue` parse, weaker than the `strings.Contains`
it replaced. All in `.scratch/ui-audit/`. **Check.** Re-derive each number against the render or the
cascade; if it does not add up, stop and report — that is the job.

### 2. Treat an audit as a hypothesis set, not a fact set

**Claim.** A claim is worth the evidence type behind it, and no more. **Incident.** Six of ten
"confirmed" desktop claims were refuted by pixels in `.scratch/ui-audit/visual-desktop.md` (shots in
`phase0-shots/`): Activate/Delete *did* render identically, the calendar dot *was* baseline-centred,
empty states *were* panelled, field labels were the same 11px cap everywhere. Later, measurement
overturned one refutation — `.filters-delete` (ticket 08) really was a bare 45.7×22.5 link.
**Check.** Name the evidence type for every claim (source read vs measurement), and have the reviewer
attack it rather than confirm it.

### 3. Negative assertions are why drift accumulated

**Claim.** Saying what a rule must not do leaves every surface free to omit the grammar and stay
green. **Incident.** Every pre-existing CSS test in `internal/server/` was negative ("this rule has no
box-shadow"); nothing said what every surface *must* do, so three page titles grew to three sizes and
anchors lost their hover (tickets 01, 06) with the suite green. Ticket 10's
`TestEveryRouteRendersTheShellPrimitives` (`internal/server/page_shell_css_test.go`) is the first
positive gate. **Check.** Every primitive gets a positive gate, and every new assertion is seen
failing before it counts.

### 4. Ask what the fix hides

**Claim.** A fix can contain the defect it removes, or a worse one it does not name. **Incident.**
Four times this phase: ticket 07's reserved status track grew anyway, the swapped-in `<p>` keeping its
UA margins (`review-ticket-07-css.md`); ticket 09's `max-height` cap never bound; ticket 09's next
pass bounded the calendar row by silently hiding 16 of a busy day's 18 events
(`ticket-09-followup.md`); ticket 08's filters load-failure path discarded the user's typed script
(`.scratch/webmail-v1.10/issues/08-filters-coherence.md`). **Check.** After fixing X, ask "can X still
happen through this fix?" and "what does this fix hide, delete, or stop measuring?".

### 5. Measure the axis you changed and the one you did not

**Claim.** A fix changes a box, and a box has two axes. **Incident.** Ticket 02 unified eight compose
labels onto one edge and doubled the vertical rhythm, because the `.field` primitive carried a bottom
margin while the containers already had a `gap`
(`.scratch/webmail-v1.10/issues/02-field-primitive.md`). Nothing horizontal showed it. **Check.**
State which axis the fix touches, then measure both axes and report both.

### 6. Judgement and execution are different agents

**Claim.** A reviewer's verdict is judgement; only a run is proof. **Incident.** Reviewers in this
session have no shell: twice a "gate green" claim was recorded without exit codes, and twice a
reviewer approved work it could not run (`review-ticket-09-css.md` says so in as many words; the fix
pattern is `gate-evidence.md`, every command with its exit code). **Check.** Every green claim carries
the command and its exit code.

### 7. Some environment facts silently invalidate evidence

**Claim.** A measurement taken through a broken environment is not evidence, and it reads exactly
like a defect. **Incident.** Root `go test ./...` **expunges `test1`'s INBOX**; `curl /mail` reports
zero rows against a healthy mailbox, the row list coming from the envelope cache that reconciles on
the first long-poll; ad-hoc `chromedp` probes deadlock an agent shell because killing the wrapper
leaves the child holding stdout. Each cost a full run. **Check.** The traps are in
`docs/dev-environment.md`: re-seed and verify over IMAP, never read a zero-row result as an empty
mailbox. *(Superseded for the INBOX half, 2026-11-25: `2c24e57` moved the integration corpus into
its own `FixtureCorpus` folder, so the mandated full suite no longer empties INBOX — re-seeding is
for a fresh checkout or an experiment, not after every run. The `curl /mail` trap and the probe
deadlock stand.)*

### 8. Supersede records; never rewrite them

**Claim.** A record states what was believed at the time; correcting it in place destroys the only
account of how the error survived. **Incident.** `title` does not produce a tooltip on touch, and a
raggedness figure was 36px, not "up to 1rem"
(`.scratch/webmail-v1.10/issues/05-row-legibility-phone.md`). Both corrections were appended below
the original, which stands. Three date errors also landed this phase, each written from memory.
**Check.** Append a dated correction, never edit an earlier belief, and take dates from the clock.

### 9. Exemptions are where gates rot

**Claim.** An exemption is a hole with a reason attached, and nothing re-reads the reason.
**Incident.** Login, mail and calendar are exempt from the `panel` assertion for real reasons, printed
in `.scratch/webmail-v1.10/issues/10-positive-structural-gate.md` — but nothing forces those reasons
to be re-read when a surface changes, and the exemption guard only inspected a wrapper's first class
attribute (the documented `checkPanel` limit there). **Check.** An exemption needs a printed argument,
and the gate re-reads it whenever the surface moves.

### 10. A duplicated enumeration rots in the copy nobody tests

**Claim.** Two copies of one fact is one tested fact and one rotting one. **Incident.** The same
type-size list lived in `DESIGN.md` **and** in the gitignored
`.pi/skills/design/baseline-ui/SKILL.md`, and both omitted `0.9rem` (then `0.875rem`) independently;
the skill also prescribed empty-state classes ticket 06 had deleted
(`.scratch/webmail-v1.10/issues/11-docs-blueprint-ci.md`). **Check.** One source of truth per fact;
other copies point at it rather than restate it.

### 11. State the limits of your own evidence

**Claim.** An artifact's most useful lines are the ones naming what it did not check. **Incident.**
The `NOT MEASURED` sections did the work in most pass reports (e.g.
`.scratch/ui-audit/ticket-05-pass.md`), and the ticket 10 ratchet's own comment — "a tripwire against
a careless literal, not a defence against a determined author" (`rawLengthAllowlist`,
`internal/server/page_shell_css_test.go`) — pre-empted the review that would have found the holes.
**Check.** End every artifact with what it did not measure and how it was verified instead.

### 12. Run the per-ticket loop that worked

**Claim.** The five-child loop caught what no single pass caught, because each child carried a
different kind of evidence. **Incident.** Per ticket: implement (TDD, red first) → two reviewers
partitioned by angle (server vs client, handler vs CSS) → a shell-capable verifier that runs the gate
and measures → a bounded closure review of only the raised findings → commit. Roughly five children
per ticket, logged ticket by ticket in `.scratch/ui-audit/`. The partition is what kept each prompt
finishable: an unbounded review here has historically timed out with no verdict. **Check.** Partition
by angle, give each an artefact and a read budget, and close on the raised findings only.

## Still open

**Closed since this log was written (2026-11-25).** Recorded here rather than deleted, because the
item above is what was true when the phase closed.

- **The design rules are versioned.** `ac94c2d` moved the prescriptive content into committed
  `DESIGN.md`, each rule naming the test that enforces it, and reduced
  `baseline-ui` to a pointer — no fact has two homes.
- **The blueprint render is guarded.** `e5e6d37` added `TestBlueprintMDMatchesJSON`, which fails
  `go test ./...` when `docs/BLUEPRINT.md` is stale against `docs/blueprint.json`.
- **The suite no longer empties INBOX.** `2c24e57` isolated `tests/integration` in its own
  `FixtureCorpus` folder, and `a01f290` restored the INBOX-scoped, marker-filtered reset under test;
  the re-seed protocol lesson 7 prescribed is now deleted from the docs, not obeyed.
- **Rendered geometry has a guard.** `c287cef` added `tools/browser-smoke/cmd/geometry` with a
  committed 110-metric baseline, `-check`/`-update` and a mandatory explicit `-base`. It closes the
  *pixels* item only halfway: it compares numbers, not images, and stays outside CI.

Still open:

- No hover or focus state has ever been rendered — the capture harness sends no pointer or key
  events, so those claims are rule-presence plus computed contrast.
- Rendered pixels have no automated guard: `tools/browser-smoke` is outside CI by design, and the
  geometry lane measures boxes rather than composited output.
- The phone subject-origin drift it causes is recorded, not fixed: the always-on selection column
  was paid by `bc86ac5`, but the subject origin still moves 0/16/36px with the glyph cell.
- v1.8, v1.9 and v1.10 are in `CHANGELOG.md` now, backfilled from the committed history; they stay
  **untagged** by maintainer decision, and `.gitea/workflows/release.yaml` will publish an empty
  release if a tag is ever pushed ahead of its section.

All of these, with levers and done-criteria: `.scratch/webmail-v1.10/backlog.md`.
