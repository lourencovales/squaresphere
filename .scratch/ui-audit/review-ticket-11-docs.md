All checks complete. Composing the review artifact.

## Review

```
## Review
- Correct: 8+ drift-table rows verified true against static/app.css (1, 2, 3, 4, 7, 8, 10, 11, 12); all cited tests exist; colors: block and ## Colors section untouched (first diff hunk at old line 106); all 19 new task dependencies mirror the issue files' **Blocked by:** lines; both new phases render faithfully in BLUEPRINT.md
- Finding: P1 — Typography claims "every size the sheet declares"; 0.875rem (offline banner, app.css:2979) is omitted
- Finding: P2 — task v1.10-1.11's file_targets add 3 files not in ticket 11's ## Files likely touched
- Merge verdict: OK with notes for the blueprint; CHANGES REQUESTED for the DESIGN.md P1
```

```markdown
# Review — ticket 11 documentation work (DESIGN.md + blueprint)

Scope: DESIGN.md diff vs HEAD (Components/Typography/Layout/Shapes/Themes prose),
docs/blueprint.json (v1.9-1, v1.10-1), docs/BLUEPRINT.md (generated), checked
against static/app.css, the twelve v1.10 issue files and the pass record.
CI change is another reviewer's lane and is not reviewed here.

## Verdict table

| Check | Verdict |
| --- | --- |
| 1. Spot-check the 12-row drift table | **FAIL** — 9 of 12 rows verified true with plausible line cites; drift 9's "nine sizes" is false (0.875rem omitted) |
| 2. `colors:` block untouched | **PASS** — diff's first hunk is old line 106 (`## Themes` prose); `colors:` (lines 6–24) and `## Colors` (48–82) byte-unchanged; no token renamed/added |
| 3. Recorded vs invented policy | **PASS** — every new paragraph describes sheet/handler behaviour and names a pinning test that exists (16/16 checked) |
| 4. Blueprint shape & dependencies | **PASS** — new phases use exactly the v1.8-1 key order; tasks carry the seven fields in order; all 19 dependencies exist and mirror `**Blocked by:**`; append is +478/−0 (verified) |
| 5. Status vocabulary | **PASS (note)** — `in-progress` is *not* used elsewhere (file uses shipped/unsupported/inherent/deferred); mapping to issue statuses is otherwise consistent |
| 6. BLUEPRINT.md generated | **PASS** — both new phases render (lines 2664, 2784) and correspond field-for-field to the JSON; no hand-edit detectable; re-render byte-identity itself NOT VERIFIED (no shell) |
| 7. Honesty | **PASS** — CHANGELOG gap, untagged releases, stale v1.9 issue 07 all recorded not fixed; claimed fixes verified (ticket-10 date, .pi skill list, governance.md correctly flagged absent) |

Spot-checks performed (all true against the sheet): drift 1 `minmax(0, 5.5rem)`/`minmax(0, 4.5rem)` (:2178/:2184/:2192, and `minmax(0, 4.5rem)` is indeed the search-results lane, correctly recorded); drift 2 one `auto` glyph cell below 48rem, `display: contents` above (:801); drift 3 `.message-row + .message-row` hairline (:2212); drift 4 `.message-snippet` muted + `--space-3` (:823); drift 7 radius census (`var(--radius)` ×28, `999px` ×4, `50%` ×2, `0` ×3, `kbd` 4px :1483); drift 8 sole `letter-spacing: 0.08em` (:3078); drift 10 `--glyph-slot`/`--radius`/`--text-title` declared once in light `:root` (:45/:51/:92, dark media query :95); drift 11 compose `.compose { max-width: var(--measure-form) }`, all rows `.field` (:3245, :3271); drift 12 sticky footer (:3005), body flex column (:125), `#main { flex: 1 0 auto }` (:183).

## Findings

1. **P1 — DESIGN.md Typography: the type-scale list is not exhaustive, but claims to be.**
   DESIGN.md (Typography): "the list above is every size the sheet declares" and
   "A new step is a design change, not a detail". The sheet declares a tenth step:
   `.offline-banner { font-size: 0.875rem }` (static/app.css:2979). The pass's drift-9
   row ("nine sizes actually declared") and the .pi skill correction
   (`.pi/skills/design/baseline-ui/SKILL.md:91-96`, working-tree only, gitignored) both
   repeat the omission. Smallest fix: add `0.875rem` — the offline banner — to the
   Typography enumeration and to the SKILL.md list (same one-line edit in both).
2. **P2 — blueprint task `v1.10-1.11`'s `file_targets` do not mirror ticket 11's
   `## Files likely touched`.** Ticket 11 lists `DESIGN.md`, `docs/blueprint.json`,
   `docs/BLUEPRINT.md`, `.gitea/workflows/ci.yaml`; the task also lists `CHANGELOG.md`
   (deliberately *not* edited by the pass), `docs/dev-environment.md` and
   `docs/frontend.md` (both actually edited). Ticket 11's own acceptance requires
   `file_targets` to match `## Files likely touched`. Smallest fix: bring one side to
   the other — the four-file list, or ticket 11's section updated to the real edit set.
3. **P2 (note) — `in-progress` is a new status value** introduced by this pass
   (blueprint.json:3508, :3750 are its only occurrences). The pass discloses this and
   maps it correctly (tickets 01–10, 12 are `resolved` → `shipped`; 11 `open` →
   `in-progress`), so it is acceptable; it should be stated in ticket 11's record so
   the extension is deliberate, and it must flip to `shipped` at close.
4. **NOT VERIFIED (no shell):** the pass's md5 self-checks, `git tag` state (claimed to
   stop at v1.7), and the renderer's second-run byte-identity; the CI run link the pass
   itself flags as unsatisfiable in this VM. Everything above was verified by reading
   the working tree and the working-tree diff instead.

## Verdict

**CHANGES REQUESTED** — one P1 (the exhaustive type-scale claim is false by one step,
`0.875rem`) and two P2s; everything else checked out, and the six-plus spot-checked
drifts, the `colors:` block and the blueprint's shape/dependencies are sound.
```

Reply summary:

- Verdict: **CHANGES REQUESTED** — 5 PASS, 1 FAIL, 1 PASS-with-note, 1 PASS (partial NOT VERIFIED).
- Spot-checked drifts: all nine examined rows true against the sheet; drift 9's "nine sizes" list is false by one step.
- `colors:` block: untouched, confirmed by diff (first hunk at old line 106).
- No new DESIGN.md paragraph describes unenforced intent — every one names a pinning test that exists and matches the sheet/Go code.
- Blueprint shape/dependencies: sound — v1.8-1 key order preserved, 7 task fields in order, all 19 dependencies exist and mirror `**Blocked by:**`; append is +478/−0.
- Top findings: (P1) Typography claims its size list is exhaustive but omits `0.875rem` (offline banner, app.css:2979), echoed in the .pi skill; (P2) task `v1.10-1.11`'s `file_targets` don't mirror ticket 11's `## Files likely touched`; (P2) `in-progress` is new status vocabulary, undisclosed in the ticket.
- Artifact: `/home/claude/webmail/.scratch/ui-audit/review-ticket-11-docs.md`