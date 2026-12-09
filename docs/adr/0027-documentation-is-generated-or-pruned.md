# Documentation is generated or pruned, never tested

**Status:** accepted (v2.0). This ADR exists because the repository had drifted
into the opposite rule: seven test functions read markdown and asserted its text,
a 3,699-line file was generated and kept in step by a test, and `.scratch/`
grew to four times the size of `docs/` while being read by nobody. The decisions
below are what replaced that; the deleted artefacts are listed so a later reader
can see what is missing without excavating git history.

## Context

Three failure modes carried the cost:

1. **Documentation tests made prose a code change.** Adding a package to the
   README, an ADR to the index or a token to `DESIGN.md` meant editing a test.
   The gates also fought the documents: `TestEveryFrozenRouteIsRegistered` parsed
   a hand-written table by its exact shape, so a table gaining a column failed
   the build rather than the review.
2. **Duplication with no owner.** `CHANGELOG.md` and nineteen
   `docs/release-notes-v*.md` described the same releases with nothing saying
   which was the record; `AGENTS.md` and `docs/configuration.md` both carried the
   log-level policy; `docs/coverage.md` headed a 29-row table "Current picture"
   measured three releases earlier.
3. **No entry path.** There was no `docs/README.md`; the README's Docs table
   listed ten of twenty documents; `docs/agents/domain.md` was another project's
   boilerplate; `docs/blueprint-review.md` and `docs/release-notes-v1.7.1.md` had
   no inbound links at all.

## Decision

**A document is either generated from code or it is prose that review owns. No
test reads a document.**

- **Derived sections are generated.** `cmd/docsgen` emits the route inventory in
  `docs/compatibility.md` from `internal/server/routes.go`, and `DESIGN.md`'s
  token frontmatter from `static/app.css`. `./scripts/docs.sh` runs it, and a
  change that moves a route or a token runs it in the same commit. The
  repository has no Makefile and this decision does not add one.
- **Copies are deleted, not checked.** `docs/deployment.md` names
  `systemd/squaresphere.service` instead of inlining it.
- **Three tiers, with precedence.** *Operator* documentation (README, deployment,
  configuration, security) is minimal and current. *Agent* documentation
  (`AGENTS.md`, `DESIGN.md`, `GLOSSARY.md`, ADRs, compatibility) is authoritative
  and reviewed. *History* (`CHANGELOG.md`, the version records, research briefs)
  is append-only and never updated. `docs/README.md` states the tiers and lists
  every document once.
- **One record per release.** Release notes merge into `CHANGELOG.md`; an
  `<!-- /release-body -->` marker bounds what the release workflow extracts.
- **One record per closed phase.** `.scratch/` collapses to a templated record
  per closed version, with one heading per ticket so inbound links land. Full
  ticket bodies are not copied; git is the archive. A non-version effort
  directory (`ui-audit/`, `recon/`, `multi-account/`, the `aerion-*` scans) gets
  no record: it is deleted, and where a decision leans on it the evidence is
  inlined into the ADR first. The operator chose to delete those outright, so
  the ADR - not a record - is where their surviving content lives.
- **Numbers are dated.** A measurement names its commit, date and machine, and no
  document claims to show a current picture it did not measure.

## What this deleted

| Artefact | What replaced it |
| --- | --- |
| `TestReadmeLayoutListsEveryPackage` | nothing; the package block is prose |
| `TestADRIndexListsEveryDecision` | nothing; an unindexed ADR is a review finding |
| `TestDeploymentDocMatchesShippedUnit` | the doc points at the shipped unit |
| `TestEveryFrozenRouteIsRegistered`, `TestTheContractSelectorsAreRenderedExactlyOnce` | the generated route inventory |
| `TestBlueprintMDMatchesJSON`, with `docs/BLUEPRINT.md` and `scripts/render-blueprint.py` | `docs/blueprint.json` as frozen JSON after v2.0 |
| `TestDesignMDMatchesAppCSS` | `DESIGN.md`'s frontmatter generated from `app.css` |
| `docs/release-notes-v*.md` (19 files) | `CHANGELOG.md` sections |
| `.scratch/` version directories and non-version efforts | one record per phase, plus git |

## Considered Options

- **Keep the tests and generate nothing.** Rejected: it makes every documentation
  edit a code change, and the gates encode prose shape rather than a contract.
- **Keep the tests and generate the derived sections as well.** Rejected as
  duplication: a generated section cannot drift, so a test over it asserts
  nothing.
- **Test only what an operator copies** (the systemd unit, the route table).
  Rejected in favour of including/generating those two, which removes the copy.
- **Keep `.scratch` intact and index it.** Rejected: 455 files and 46k lines with
  no reader is not made readable by an index.

## Consequences

- A wrong document is now a review failure, not a build failure. The gates that
  caught the documented systemd unit that could not write its database are gone,
  and that class of defect depends on review plus the generated sections.
- `docs/blueprint.json` stays canonical and frozen after v2.0; forward state
  lives in ADRs and the open phase's issue directory.
- The generator is the only machine reading of documentation left. If it is not
  run, the derived sections drift exactly as the prose did, which is why the
  working agreement in `AGENTS.md` names it.
