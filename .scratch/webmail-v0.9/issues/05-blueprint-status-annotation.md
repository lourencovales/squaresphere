# 05: Blueprint MVP status annotation

**Type:** task
**Blocked by:** —
**Status:** open

## Context

`docs/blueprint.json` is the plan of record. Phases `1`–`8` — the original
37-task MVP plan — carry **no `status` field on any task**
(`{"id","title","description","acceptance_criteria","file_targets","dependencies"}`),
unlike the version phases, whose tasks carry `status: "shipped"` / `"deferred"` /
`"inherent"`. So the canonical plan never records that the MVP shipped, and a
reader (or an agent) cannot tell a done phase from an unstarted one.

The v0.8 reconciliation (ticket 06) swept only the *version* phases, which is why
this survived.

## Work

- **Verify, do not assume.** For each of the 37 tasks in phases 1–8, confirm the
  capability exists (a named file, handler, or test) **before** giving it a
  status. A task that cannot be verified stays unannotated, or is annotated
  `deferred` with the reason — never marked shipped on faith.
- Use the vocabulary already in the file (`shipped`, `deferred`, `inherent`); do
  not invent a new one.
- Add the `v0.9-1` phase for this effort's work, in the same shape as the other
  version phases.
- Re-render `docs/BLUEPRINT.md` with `scripts/render-blueprint.py` and confirm
  the rendered output matches.
- Fix the **stale pointer in `AGENTS.md`**: the working agreements say work status
  lives in `.scratch/webmail-v0.1/issues/`, but current work is version-scoped
  (`.scratch/webmail-v0.9/issues/`). Make it point at the convention, not one
  frozen effort.

## Acceptance criteria

- Phases 1–8 tasks carry a status that matches the code, and any deliberate
  omission is explained in the resolution.
- `v0.9-1` exists and lists this effort's tickets with their statuses.
- `docs/BLUEPRINT.md` is regenerated and consistent with the JSON.
- `AGENTS.md` no longer points at a stale effort directory.

## Verification

- `python3 -c "import json; json.load(open('docs/blueprint.json'))"` parses;
  re-running `scripts/render-blueprint.py` produces no further diff.
- Spot-check a sample of the annotations against the tree (the ticket must say
  which).
- Independent `reviewer` pass.

## Resolution

_(pending)_
