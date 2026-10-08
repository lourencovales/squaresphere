# Spec: Webmail v0.1

The spec for this effort is the **plan of record**: `docs/blueprint.json` (read `docs/BLUEPRINT.md` for the rendered version). It carries the objective, the 8 phases, per-task acceptance criteria, file targets, dependencies, and runnable verification gates.

Supporting decisions are recorded as ADRs in `docs/adr/` and the domain vocabulary in `GLOSSARY.md`. Primary-source research for the plan is in `docs/research/`.

## Tickets

Implementation tickets are one file per slice under `issues/`, numbered in dependency order. Any ticket whose `Blocked by` tickets are all complete is on the frontier and can be worked in parallel.

**Non-blocking for the v0.1 tag:** `41` (plugin seams), `42` (benchmarks) may trail the tag; `37` (UX polish) is likewise non-blocking. Everything else up to `40` gates the tag.

## Review gate

Every implemented ticket is independently reviewed by the `reviewer` subagent (a different model) against its acceptance criteria before it is considered done; findings are fixed by a follow-up `worker` pass and re-verified. See the "Working agreements" section in `AGENTS.md`.
All Go code follows the `use-modern-go` skill for the module's target version (Go 1.27). See the "Working agreements" section in `AGENTS.md`.
