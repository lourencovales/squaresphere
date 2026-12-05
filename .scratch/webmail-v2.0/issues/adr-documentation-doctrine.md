# ADR-0027 records the documentation doctrine

**Status:** resolved
**Type:** task
**Blocked by:** docs-entry-map

**Decision (grill, 2026-12-05).** A durable decision gets a record, not just an
edit: the doctrine that removes six tests and a 3,699-line generated file earns
an ADR, and the working rule lives in `docs/README.md`.

## Done means

- `docs/adr/0027-documentation-is-generated-or-pruned.md` records: documentation
  is generated or pruned, never tested; the three tiers and their precedence; the
  `.scratch` collapse to one record per closed version.
- `docs/adr/README.md` gains its row in the same commit.
- The ADR names what it replaced — the six tests and the deleted artefacts — so a
  later reader can see why they are gone without reading git history.
