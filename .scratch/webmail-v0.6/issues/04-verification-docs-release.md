# 04: Verification, ADR, docs, release

**Type:** task
**Blocked by:** 01, 02, 03
**Status:** resolved

Close v0.6 the way v0.5 was closed.

## Work

- Extend `tools/browser-smoke/` with the offline and service-worker checks from
  tickets 01–03 (registration, offline reload, alarm schedule post).
- `docs/adr/0014-offline-service-worker.md` — record the HTTP-cache-of-rendered-
  pages decision, the request policy, the no-IndexedDB rationale, and the
  best-effort alarm caveat.
- Update `docs/frontend.md` (the client-side story now includes a worker) and
  `AGENTS.md` if the harness gains checks.
- Release notes `docs/release-notes-v0.6.md`, a `CHANGELOG.md` `## [v0.6]`
  section with the accepted limitations, a `v0.6-1` blueprint phase, and the
  README feature matrix.
- Whole-release reviewer pass, then tag and publish.

## Acceptance criteria

- The browser smoke run is green with the new checks.
- Every doc above is updated and consistent with what shipped.
- `gofmt`/`build`/`vet`/`test` (incl. integration) pass; the whole-release
  review passes.

## Verification

- Independent `reviewer` pass; the smoke harness is the UI gate.

## Resolution

Harness extended with `SW-REGISTERED` and `OFFLINE-PAGE` (`b1a2f2d`); the run is
18 PASS / 1 SKIP. ADR-0014, `docs/release-notes-v0.6.md`, the CHANGELOG v0.6
section, the `v0.6-1`/`v0.6-2` blueprint phases, the README matrix, and the
harness/dev docs are in.
