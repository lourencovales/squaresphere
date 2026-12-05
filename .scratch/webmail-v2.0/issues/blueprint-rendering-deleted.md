# docs/BLUEPRINT.md and its renderer are deleted

**Status:** resolved
**Type:** task
**Blocked by:** doc-tests-deleted

**Decision (grill, 2026-12-05).** `docs/blueprint.json` stays as the machine-
readable plan and is frozen after v2.0. No committed rendering, no renderer.

## Symptom

`docs/BLUEPRINT.md` is 3,699 lines generated from `docs/blueprint.json`. It is
kept in step by `TestBlueprintMDMatchesJSON`, has no human editor, and its phases
1-8 (the original MVP) carry no status. Deleting the test without deleting the
file leaves a 3,699-line artefact nothing updates.

## Done means

- `docs/BLUEPRINT.md`, `scripts/render-blueprint.py` and
  `internal/server/blueprint_test.go` are deleted.
- `AGENTS.md` says `docs/blueprint.json` is the plan of record, frozen once v2.0
  tags, and no longer claims a rendering exists.
- `docs/README.md` files the JSON as history (see `docs-entry-map.md`).
- No document links to `docs/BLUEPRINT.md`.
