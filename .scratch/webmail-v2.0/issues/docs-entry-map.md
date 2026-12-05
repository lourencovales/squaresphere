# One entry map, three tiers, and the corpus trimmed to them

**Status:** resolved
**Type:** task
**Blocked by:** changelog-absorbs-release-notes

**Decision (grill, 2026-12-05).** Three tiers: operator (minimal, current),
agent (authoritative), history (append-only). One map, `docs/README.md`.

## Symptom

There is no `docs/README.md`. `README.md`'s Docs table lists 10 of ~20 documents.
`docs/agents/domain.md` is upstream boilerplate (its examples are
`ADR-0007 (event-sourced orders)` and `src/billing`; it asks for a
`GLOSSARY-MAP.md` that does not exist). `docs/blueprint-review.md` has no inbound
links and marks itself superseded. `docs/plugins.md` designs a plugin system that
does not exist. `docs/frontend.md` carries per-version boundary sections that
ADRs already record.

## Done means

- `docs/README.md` states the three tiers, lists every document once with one
  line each, and names the owner tier. GLOSSARY is tier 2; `docs/research/` is
  tier 3 (verbatim evidence, never maintained).
- `README.md`'s `## Docs` table shrinks to a front door pointing at
  `docs/README.md`.
- `docs/blueprint-review.md` and `docs/plugins.md` are deleted (ADR-0004 carries
  the plugin decision).
- `docs/frontend.md` keeps only the rules that govern today's client.
- `docs/agents/` collapses to one guide holding the `.scratch` conventions and a
  pointer to `engineering-lessons.md`; the boilerplate and the
  self-referential label table go.
