# Version identifier and issue-file format for the new UI-composition phase

Evidence gathered read-only. Artifact written to the authoritative run path; the
same content is the answer to the parent.

---

## 1. Next version: **v1.10** → directory `.scratch/webmail-v1.10/`

### The naming rule the repo actually follows

| Artifact | Rule | Evidence |
|---|---|---|
| `.scratch/` dir | `webmail-v<release-version>`, one dir per version including patches | `webmail-v0.4.1`, `webmail-v1.7.1`, `webmail-v1.7.2`, `webmail-v1.7.3` alongside `webmail-v1.8`, `webmail-v1.9` |
| blueprint phase `id` | `v<release-version>-<n>`, `n` from 1 | `.scratch/webmail-v1.8/` ↔ phase `v1.8-1` (docs/blueprint.json, last element); likewise `v0.2-1`…`v1.8-1`. Only the v0.1 era uses bare `1`…`8`. |
| blueprint task `id` | `<phase-id>.<k>` | `v1.8-1.1`, `v1.8-1.2`, `v1.8-1.3` |
| issue file | `.scratch/<dir>/issues/<NN>-<slug>.md`, numbering from `01` | docs/agents/issue-tracker.md:9 |

### Where the version cursor actually is

- Tags stop at `v1.7` (`git tag --sort=v:refname` tail: … `v1.6`, `v1.7`; no `v1.8`, no `v1.9`).
- CHANGELOG.md:7 top entry is `## [v1.7.1] - 2026-11-04`; no `## [v1.8]` or `## [v1.9]` heading anywhere in the file.
- docs/blueprint.json: the phases array has 35 entries and **ends at `v1.8-1` ("Post-v1.7 screenshot review fixes"), status `shipped`**. There is no `v1.9-*` phase — that is existing drift, not a numbering signal.
- `.scratch/webmail-v1.9/spec.md:75` `## Phase outcome (post-implementation)` records the phase as finished ("All seven tickets implemented, reviewed … and resolved"), and the last commit is `50f6856 v1.9: close the phase - outcome and follow-ups recorded`.

So v1.8 and v1.9 are **implemented but unreleased** (no tag, no changelog), and v1.9's directory is *closed*.

### The decision

The next phase is a new **minor** version, **v1.10**:

- directory `.scratch/webmail-v1.10/`
- blueprint phase id `v1.10-1`, tasks `v1.10-1.1`, `v1.10-1.2`, …
- patch dirs (`v1.7.1`, `v1.7.2`, `v1.7.3`, `v0.4.1`) are reserved for narrow corrections against an already-shipped line; a UI-composition phase is not that. Note the strongest single data point: v1.8 was *itself* a pure fix phase ("post-v1.7 screenshot review fixes") and still took a new minor directory `webmail-v1.8`, **not** `webmail-v1.7.4`.
- Do **not** reuse `v1.9` or open `v1.9.1`: `webmail-v1.9/spec.md` is closed and its outcome section already lists follow-up candidates, so new composition work is a new release line by the repo's own convention.

**Caveat for the parent (the only ambiguity):** because v1.8/v1.9 are untagged, the release that ships them is undecided. If the maintainer intends the UI-composition work to *become* v1.9's content, it would belong in the existing `webmail-v1.9/` dir — but that contradicts the closed spec and the one-dir-per-version rule. `v1.10` is the derived answer; this is the single point worth confirming with the maintainer before dispatch.

---

## 2. The literal issue-file template (verbatim shape from `.scratch/webmail-v1.9/issues/`)

```markdown
# NN: <Sentence-case title, em dash for the sub-clause>

**Status:** open
**Type:** task
**Blocked by:** (none)

<1–3 paragraphs: the defect or the intent, plus where the evidence lives —
relative markdown links inside this phase dir, e.g.
[`../parcel-analysis.md`](../parcel-analysis.md) §4.2.>

## <Body heading: Design | Changes | Fixes | Decision to record (ADR-NNNN)>

- <bullet detail; name the mechanism, not the vibe>

## Acceptance

- <verifiable criterion naming the test, helper or file that pins it>
- <rendered/visual criterion where the change is visual>
- Existing tests pass; `go build ./...`, `go vet ./...`, `go test ./...` green.

## Files likely touched

`internal/server/<file>.go`, `templates/partials/<file>.html`,
`static/app.css`, tests.

## Comments

- <append-only; one bullet block per implement pass / review pass, naming the
  subagent, the TDD red tests, the gate result and the review verdict.>
```

Field-by-field notes (allowed values, from observed files):

- **Line 1** — `# NN: Title`. `NN` is the zero-padded number matching the filename prefix (`01-adr-design-language.md` → `# 01: …`). docs/agents/issue-tracker.md:9 requires numbering from `01`, one file per ticket, never a combined tickets file.
- **`**Status:**`** — line 3 (or line 5 when the file follows a title paragraph; v1.9 uses line 3 consistently). Written **bold markdown**, not the plain `Status:` line the tracker doc sketches (docs/agents/issue-tracker.md:11). Observed values: `open` (10 files), `resolved` (→83+37+18), plus `claimed` (wayfinding vocabulary, docs/agents/issue-tracker.md:20), one `ready-for-human`, and the legacy v0.1 `done` (45 files, do not use). **New tickets: `open`.** Nothing in the repo writes `needs-triage`/`needs-info`/`ready-for-agent`/`wontfix` into a Status line — those are role strings from docs/agents/triage-labels.md used by skills; the only historical triage field is `**Triage:** ready-for-agent` in `.scratch/webmail-v1.0/issues/10-security-followups.md:6`.
- **`**Type:**`** — `task` (103+14 files), `research` (9), `prototype` (2), `grilling` (8); per docs/agents/issue-tracker.md:19. A composition ticket is `task`.
- **`**Blocked by:**`** — `(none)` or comma-separated numbers `02, 03` (v1.9/02–06). Omitted entirely in `.scratch/webmail-v1.8/issues/*` (only Status + Type there), so it is optional; keep it, it is what the frontier scan reads (docs/agents/issue-tracker.md:21).
- **Acceptance heading is exactly `## Acceptance`** in issue files; phase-level `spec.md` uses `## Verification` instead (`.scratch/webmail-v1.8/spec.md:36`).
- **`## Comments` is append-only** and the resolved issues show *two* such headings (one per pass — `.scratch/webmail-v1.9/issues/02-list-row-anatomy.md:64,135`); one heading per file is cleaner, the append discipline is what matters (docs/agents/issue-tracker.md:12).
- No YAML frontmatter anywhere in `.scratch/`; metadata is bold key/value lines.

---

## 3. Does a phase need both `spec.md` and `issues/`?

**Yes — both.** Every phase directory from v1.2 onward contains `spec.md` + `issues/` (`webmail-v1.2` … `webmail-v1.9`; `webmail-v0.4.1` is the one legacy dir with `issues/` and no spec). docs/agents/issue-tracker.md:7-9 makes them two distinct things:

- **`spec.md`** — phase-level, one per version: a `**Status:**` line, goal, source/evidence, scope decisions **including an explicit out-of-scope list**, a ticket table linking every issue file, and (appended at close) `## Phase outcome (post-implementation)`. `.scratch/webmail-v1.8/spec.md` uses `## In scope` / `## Out of scope` / `## Verification`; `.scratch/webmail-v1.9/spec.md` uses `## What parcel is, and why it looks better` / `## Scope decisions` / `## Tickets` (markdown table) / `## Phase outcome (post-implementation)`. The v1.9 heading list to mirror: `# v1.9: <title>`, then the sections above.
- **`issues/NN-slug.md`** — ticket-level: one implementable unit, why, its acceptance criteria, its file targets, its comment log. Acceptance criteria live here; the spec only summarises.

Optional extras seen and allowed: `plan.md` (v1.2–v1.4), `brief.md` (v1.2–v1.4), `map.md` (wayfinder, v1.5), evidence reports such as `parcel-analysis.md` (v1.9) and `browser-smoke-phase1/2.md` (v1.9).

---

## 4. Must `docs/blueprint.json` gain a phase entry? **Yes.**

Every delivered version has exactly one phase object; the close ticket's own file targets name it — `v1.7-1.6` "Integration and close" is described as "update the blueprint" with `file_targets` `["DESIGN.md", "docs/frontend.md", "CHANGELOG.md", "docs/blueprint.json", "docs/BLUEPRINT.md"]`. `docs/BLUEPRINT.md` is generated (`scripts/render-blueprint.py:3-6`: "docs/blueprint.json is the plan of record … never edit it by hand") and must be regenerated, not hand-edited.

Two obligations:

1. Add `v1.10-1` for this phase (at close, matching how v1.8-1 records shipped work).
2. **Backfill the missing `v1.9-1`** — the blueprint currently stops at `v1.8-1` while `.scratch/webmail-v1.9/` is closed.

Real phase object, copied verbatim from docs/blueprint.json (last element, key order is `id`, `title`, `status`, `description`, `tasks`, `verification_gates`):

```json
{
  "id": "v1.8-1",
  "title": "Post-v1.7 screenshot review fixes",
  "status": "shipped",
  "description": "Resolve the three product defects found by the independent rendered-UI review of the v1.7-final screenshots: ... Template/CSS/server-render fixes only; the v1.7 layout grammar and both palettes are untouched.",
  "tasks": [
    {
      "id": "v1.8-1.1",
      "title": "Calendar narrow-width grid",
      "status": "shipped",
      "description": "Make the month/week grid readable at phone widths ... Ticket .scratch/webmail-v1.8/issues/01.",
      "acceptance_criteria": [
        "Phone-width month grid shows event time and title without clipping",
        "Desktop event-heavy cells wrap or truncate cleanly within the cell",
        "Table semantics and existing data-*/aria hooks preserved",
        "Agenda/day views and routes unchanged; tests pin the new presentation"
      ],
      "file_targets": [
        "static/app.css",
        "templates/partials/calendar.html",
        "DESIGN.md"
      ],
      "dependencies": []
    }
  ],
  "verification_gates": [
    {
      "description": "Formatting, build and vet",
      "command": "gofmt -l . && CGO_ENABLED=0 go build ./... && go vet ./..."
    },
    {
      "description": "Full test suite",
      "command": "go test ./..."
    },
    {
      "description": "Independent reviewer pass per ticket",
      "command": ""
    }
  ]
}
```

(Ellipses only inside the two `description` strings, which are multi-sentence prose in the real file; every key, type and ordering is exactly as in the file. Task objects carry exactly `id`, `title`, `status`, `description`, `acceptance_criteria`, `file_targets`, `dependencies`; phase objects carry exactly `id`, `title`, `status`, `description`, `tasks`, `verification_gates` — verified over all 35 phases.)

Observed `status` values across blueprint tasks: `shipped` (135), `inherent` (4), `unsupported` (2), `deferred` (1), and one `None`; phase-level `status` only appears from `v1.6-1` onward and is `shipped`. For new work use `in-progress`/`shipped` conservatively — the file has no precedent for an in-flight phase, so mirroring `shipped` at close is the only established pattern.

---

## Residual risks / open questions

1. **v1.10 vs folding into v1.9** — derived from the one-dir-per-version rule and the closed v1.9 spec; worth one maintainer confirmation because v1.8/v1.9 are untagged.
2. **`.scratch/webmail-v1.9/issues/07-smoke-fixes.md:3` says `**Status:** open`** even though commit `9166f62` ("ticket 07: reviewed and resolved") and its own `## Resolution` section say resolved, and `.scratch/webmail-v1.9/spec.md:77` claims all tickets resolved. Pre-existing drift; do not copy that file as the status exemplar when briefing the writer. Use `06-search-match-coloring.md` (clean `resolved`) as the model.
3. **Blueprint drift** — the missing `v1.9-1` phase must be added or the new `v1.10-1` will be the only entry newer than v1.8 while two versions exist on disk.
