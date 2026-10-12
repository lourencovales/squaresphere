# 09: Release v1.0

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05, 06, 07, 08
**Status:** open

## Context

The release ticket, in the shape every previous version used: reconcile the plan of
record, sweep the docs, run the whole gate, review, tag and publish. What makes 1.0
different is that it is the release where the **promises** land, so this ticket is
also the checkpoint that none of them is merely asserted.

## Work

- **Gate on the promises, not just the tests.** Confirm with evidence that:
  - `docs/compatibility.md` (ticket `01`) exists, is linked from `README.md`, and
    names the frozen interfaces, the deprecation policy, the support envelope, the
    supported upgrade sources, the i18n/a11y non-decision and the unsupported
    server paths;
  - the threat model (ticket `02`) exists, and its follow-ups are ticketed or
    explicitly accepted;
  - the security work (ticket `03`) is **either done or explicitly declared
    outstanding** — the `oracle` consistency pass and the adversarial pass are
    agent-executable and must have run; the external human review must not be
    silently dropped or falsely claimed;
  - the quality gate actually fails on regression (ticket `05`), demonstrated;
  - the upgrade path is tested from v0.9 and the downgrade story is written
    (ticket `06`);
  - key rotation is implemented, tested and documented (ticket `08`);
  - the unverified server paths are declared unsupported with their degradation
    tested (ticket `07`).
- **Docs sweep**: strike what shipped from stale lists; keep the deferred offline
  queue (`v0.6-2.1`, still needing a superseding ADR-0014) and the inherent items
  reading as open; update `docs/blueprint.json` (a `v1.0-1` phase with its tasks)
  and regenerate `docs/BLUEPRINT.md`.
- **Small cleanup folded in:** delete the nine stale `internal/*/.gitkeep` files —
  every one of those directories now holds real `.go` files, so the placeholders
  are dead weight. Do not sweep anything else without saying so.
- Write `docs/release-notes-v1.0.md` (house style; honest about what is still
  open and which guarantees are now frozen), a `## [v1.0]` section in
  `CHANGELOG.md`, and the `README.md` matrix.
- **Run the whole gate**: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
  `go vet ./...`, `go test ./...`, `./scripts/ci.sh`, and the browser smoke module
  (`tools/browser-smoke`, nested — keep it out of the root `go.mod`). Re-seed
  `test1` and restart the app before the smoke run, because the integration suite
  resets its INBOX.
- Independent review of the release, **partitioned by angle** with bounded prompts
  (this is what worked in v0.9 after the v0.8 timeouts), plus an `oracle` pass over
  the plan of record. Then tag `v1.0` and publish.

## Acceptance criteria

- Every promise above is backed by an artefact, or recorded as outstanding with a
  name against it — no unverified claim of a guarantee.
- No shipped item reads as deferred; no deferred item reads as done; the ADR-0014
  dependency is still visible rather than tidied away.
- All gates green, including the browser smoke run, with the counts reported.
- `v1.0` tagged and published with the `webmail-linux-amd64` asset, verified
  static and reporting `v1.0`.

## Verification

- The full gate output, quoted.
- Two bounded release reviews (artefacts; plan of record) plus an `oracle`
  consistency pass, all returning verdicts.
- The published binary downloaded and checked (`-version`, `file`, `ldd`).

## Resolution

_(pending)_
