# 06: Docs sweep, release notes, and release

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05
**Status:** open

## Work

- **Strike what this effort shipped** from the `v0.6-2` deferred list (the reply
  ledger) and from the v0.8 release-notes residuals, and record the *remaining*
  ones honestly — the query `Retry` and the deferred offline-queue item must not
  read as closed.
- Record that **offline queued actions (`v0.6-2`) stay deferred and need a
  superseding ADR** before implementation, since ADR-0014 records the opposite
  decision. Do not silently leave the contradiction in place.
- Update `docs/release-notes-v0.9.md` (new), `CHANGELOG.md` (a `## [v0.9]`
  section), and the `README.md` version matrix. Reconcile `docs/blueprint.json`
  and regenerate `docs/BLUEPRINT.md`.
- Run the full gate: `gofmt -l .`, `CGO_ENABLED=0 go build ./...`, `go vet ./...`,
  `go test ./...`, `./scripts/ci.sh`, and the browser-smoke module. Re-seed
  `test1` and restart the app before smoke list checks (the integration run
  resets the INBOX).
- Independently review the **whole release** (bounded prompt), then tag `v0.9`
  and publish the Gitea release.

## Acceptance criteria

- No shipped item is still listed as deferred; no deferred item is implied done.
- The ADR-0014 contradiction is recorded, not hidden.
- All gates green, including the browser smoke run.
- `v0.9` tagged and published with the `webmail-linux-amd64` asset.

## Resolution

_(pending)_
