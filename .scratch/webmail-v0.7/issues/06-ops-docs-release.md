# 06: Ops, docs, release

**Type:** task
**Blocked by:** 03, 04, 05
**Status:** resolved

Close v0.7 the way v0.5 and v0.6 were closed, and give an operator what running
a SQLite instance actually needs.

## Work

- **Ops runbook** (`docs/deployment.md` section or a sibling): backup with
  `VACUUM INTO` (not `cp` while running), the `-wal`/`-shm` files travel with the
  database, `PRAGMA optimize` on shutdown, `ANALYZE` after large syncs,
  `PRAGMA integrity_check`, file permissions (the file holds the encrypted vault),
  local-disk-only, one instance per file.
- Config/docs: the backend choice, and the SQLite defaults
  (`journal_mode=WAL`, `busy_timeout`, `_txlock=immediate`,
  `synchronous=NORMAL`, bounded pool, OFD locking note).
- Release notes `docs/release-notes-v0.7.md` with the accepted limitations
  (single writer, local disk, no data-migration tool), a `CHANGELOG.md`
  `## [v0.7]` section, a `v0.7-1` blueprint phase, and the README matrix.
- **Document the two known parity differences the ticket-03 review found**, in
  the release notes and ADR-0015: SQLite's `lower()` folds **ASCII only**, so a
  non-ASCII case-insensitive search match can hit on Postgres but miss on SQLite;
  and unix-second truncation can flip an `expires_at` comparison inside the final
  second (irrelevant at multi-hour TTLs).
- Whole-release reviewer pass, then tag and publish.

## Acceptance criteria

- Every doc above is updated and consistent with what shipped.
- `gofmt`/build/vet/`go test ./...` (incl. integration) pass; the cgo-free
  build step is green; the whole-release review passes.

## Verification

- Independent `reviewer` pass.

## Resolution

Implemented as the v0.7 closeout. `docs/release-notes-v0.7.md` mirrors the v0.6
structure (what shipped / health and verification / known limitations / upgrade
notes); `CHANGELOG.md` gains the `## [v0.7] - 2026-10-12` section ending with the
accepted-limitations bullet; `docs/blueprint.json` gains the `v0.7-1` phase with
the five shipped tasks and the `v0.7-2` deferred phase (data-migration tool,
FTS5/benchmarking, multi-writer), and `docs/BLUEPRINT.md` is re-rendered from it;
`README.md` points at the v0.7 notes (keeping v0.6 as a baseline) and carries the
storage-backend matrix row; `docs/deployment.md` gains the SQLite ops runbook
(`VACUUM INTO`, `-wal`/`-shm`, `PRAGMA optimize`/`ANALYZE`/`integrity_check`,
0600 permissions, local-disk-only, one instance per file, backend selection); and
ADR-0015 records the two parity differences (ASCII-only `lower()` and unix-second
truncation) that the conformance suite already references. `docs/configuration.md`
and `config.example.toml` were checked against the shipped `storage.driver` and
`[sqlite]` keys and are consistent. Docs and blueprint only: no Go behaviour
change, `gofmt`/build stay clean.
