# 10: Release v1.0

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05, 06, 07, 08, 09
**Status:** open

## Context

The release ticket, in the shape every previous version used: reconcile the plan
of record, sweep the docs, run the whole gate, review, tag and publish. What makes
1.0 different from v0.4–v0.9 is that it is the release where the **promises** land,
so this ticket is also the checkpoint that none of them is merely asserted.

## Work

- **Gate on the promises, not just the tests.** Confirm, with evidence, that:
  - `docs/compatibility.md` (ticket `01`) exists, is linked from `README.md`, and
    names the frozen interfaces, the deprecation policy, the support envelope and
    the answers to D1/D2/D3;
  - the threat model (ticket `02`) exists and its follow-ups are ticketed or
    explicitly accepted;
  - the independent security review (ticket `03`) is **either done or explicitly
    declared outstanding** — do not let a `ready-for-human` ticket be silently
    dropped, and do not claim a review that did not happen;
  - the quality gate actually fails on regression (ticket `05`), demonstrated;
  - the unverified server paths are settled (ticket `07`) — verified or declared
    unsupported;
  - the supported upgrade path is tested (ticket `06`) and the scale envelope is
    stated and evidence-backed (ticket `08`).
- **Docs sweep**: strike what shipped from the stale lists; keep the deferred
  offline queue (`v0.6-2.1`, still needing a superseding ADR-0014) and the
  inherent items reading as open; update `docs/blueprint.json` (a `v1.0-1` phase
  with its tasks) and regenerate `docs/BLUEPRINT.md`.
- Write `docs/release-notes-v1.0.md` (house style; honest about what is still
  open and about which guarantees are now frozen), a `## [v1.0]` section in
  `CHANGELOG.md`, and the `README.md` matrix.
- **Run the whole gate**: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`,
  `go vet ./...`, `go test ./...`, `./scripts/ci.sh`, and the browser smoke module
  (`tools/browser-smoke`, nested — keep it out of the root `go.mod`). Re-seed
  `test1` and restart the app before the smoke run, because the integration suite
  resets its INBOX.
- Independent review of the release, **partitioned by angle** with bounded prompts
  (this is what worked in v0.9 after the v0.8 timeouts), then tag `v1.0` and
  publish.

## Acceptance criteria

- Every promise above is backed by an artefact, or is recorded as outstanding with
  a name against it — no unverified claim of a guarantee.
- No shipped item reads as deferred; no deferred item reads as done; the
  ADR-0014 dependency is still visible rather than tidied away.
- All gates green, including the browser smoke run, with the counts reported.
- `v1.0` tagged and published with the `webmail-linux-amd64` asset, verified
  static and reporting `v1.0`.

## Verification

- The full gate output, quoted.
- Two bounded release reviews (artefacts; plan of record) returning verdicts.
- The published binary downloaded and checked (`-version`, `file`, `ldd`).

## Resolution

_(pending)_
