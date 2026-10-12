# 06: Deferred-list reconciliation, docs sweep, and release

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05
**Status:** open

Close v0.8: reconcile every deferred list with what has actually shipped, sweep
the docs, and take the release.

## Work

- **Reconcile the deferred phases** in `docs/blueprint.json` so they stop reading
  as a backlog:
  - Reclassify as **inherent limitations** (with the reason): multi-writer /
    horizontal scale-out (one writer per file; Postgres is the scale answer),
    sharing and per-calendar ACLs (the reference CalDAV server has no DAV
    `access-control`), and signed invitations / S/MIME (a project in its own
    right; invitations stay unsigned per ADR-0013).
  - **Strike what shipped**: `DTSTAMP` tie-break + stale-`REQUEST` gate (v0.5
    ticket 09), open-tab-only alarms (v0.6 background alarms), month/week/day
    views, invitations, and series-edit field preservation (v0.5), live
    `QUOTA`/ManageSieve verification (documented as graceful-unavailable), and the
    items this effort delivers.
  - Keep only genuinely open work in the deferred lists.
- **Full docs sweep** across the repo, for accuracy and consistency: the README
  (release pointer, feature matrix, layout/library tables), `docs/deployment.md`
  (including the new SQLite → Postgres migration section), `docs/configuration.md`
  and `config.example.toml`, `docs/frontend.md`, `AGENTS.md` if the workflow
  changed, the ADRs (0013, 0015 especially), `GLOSSARY.md`, and stale relative
  links. Check every claim against the code, not against an earlier doc.
- Release artefacts: `docs/release-notes-v0.8.md`, a `## [v0.8]` CHANGELOG
  section ending with the accepted limitations, a `v0.8-1` blueprint phase (and
  the updated deferred phase), the rendered `BLUEPRINT.md`, and the README
  matrix.
- Whole-release `reviewer` pass, then tag and publish.

## Acceptance criteria

- No deferred phase claims as open something that has shipped or is inherently
  impossible.
- Every doc above is accurate against the code, and the sweep records what it
  changed.
- `gofmt`/`CGO_ENABLED=0 go build`/`vet`/`go test ./...` (incl. integration) and
  `./scripts/ci.sh` pass; the whole-release review passes.

## Verification

- Independent `reviewer` pass.
