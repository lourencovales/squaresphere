# 06: Docs sweep, release notes, and release

**Type:** task
**Blocked by:** 01, 02, 03, 04, 05
**Status:** resolved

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

Commits `dff6635` (the plan of record), `782733f` (the docs sweep) on `v0.9`;
released as tag `v0.9`.

**Deferred settlement.** `v0.6-2.3` (reply ledger survives a whole-event edit) is
now **shipped**, because ticket 01 built it. `v0.6-2.1` (queued actions and
client-side calendar sync) **stays deferred**, and is now explicitly recorded as
blocked on a **superseding ADR-0014** rather than quietly left in a list:
ADR-0014 point 1 rules out IndexedDB, a client renderer and queued actions, and
its consequences say a client store "would be a new ADR". A `## Update (v0.9)`
section records that dependency without reopening the decision. `v0.2-5.1/5.2`
stay deferred (blocked on the reference server, not on code) and the `inherent`
items are untouched.

**History is pointed at, not rewritten.** `docs/release-notes-v0.8.md` keeps its
historical text and gains a pointer naming which of its open items v0.9 closed
(reply ledger; the editable retry form; the occurrence-delete retry; the retried
clear-all `CANCEL` identity; the hour-grid cosmetics) and which remain open; the
same one-line pointer was added to the matching `v0.6` bullet.

**Release artefacts.** New `docs/release-notes-v0.9.md`; `## [v0.9] - 2026-10-12`
in `CHANGELOG.md`; the `README.md` release pointer and feature matrix moved to
v0.9 — all three carrying the same fact set.

**Verification.** `gofmt -l .` empty; `CGO_ENABLED=0 go build ./...`, `go vet
./...`, `go test ./...` all pass; `./scripts/ci.sh` → `CI OK`; integration
`tests/integration` **32 PASS / 1 SKIP / 0 FAIL** (skip = live ManageSieve,
`localhost:4190` refused); storage conformance **22/22 Postgres + 22/22 SQLite**;
browser smoke **19 PASS / 1 SKIP / 0 FAIL** (skip = `FRAME-REBIND`, the known
opaque-origin sandbox case), with `test1` re-seeded and the app restarted first
because the integration run resets its INBOX.

**Review.** Two bounded reviewers — one on the release artefacts, one on the plan
of record — both returned **OK with no findings**. The release-artefact reviewer
falsified the three most overstatement-prone claims and found each backed by
real, test-pinned code. Splitting the release review by angle is what the
`AGENTS.md` note prescribes after the v0.8 timeouts, and it again produced
verdicts where one wide prompt would not have.
