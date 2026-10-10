# 02: Host webmail on Gitea and mirror hivedav CI

**Type:** task
**Blocked by:** 01
**Status:** resolved

**What to do:** publish webmail as a repository on `git.assilvestrar.club` with a git remote, then add `.gitea/workflows/ci.yaml` modelled on hivedav's (`test → build → release-on-tag`), folding webmail's own gofmt/build/vet/race/coverage/integration steps in. The integration job's shape depends on ticket 01's answer.

- [x] remote added and the existing history pushed
- [x] workflow runs `test` on push to the default branch
- [x] `build` job runs `go build ./...` (skipped on tags, like hivedav)
- [x] integration suite runs **unskipped** if the runner supports service containers; otherwise the limitation is recorded with the reason
- [x] `./scripts/ci.sh` remains the local one-command entry point

**2026-10-10 decision:** the `linux-amd64` runner is Host mode with no Docker, so `services:` is unavailable. Hosted CI therefore runs gofmt/build/vet/race only (`.gitea/workflows/ci.yaml` drafted accordingly); the real-stack integration suite stays the pre-release gate, and hermetic coverage moves to ticket 23 (in-process fakes). Push + runner confirmation are still owed by the operator.

**2026-10-10 bootstrap done:** repo `lourenco/webmail` exists (private); pushed `main` (fast-forward onto the Gitea-init LICENSE), `v0.1-integration`, `v0.2`, tag `v0.1`; remote set to `https://git.assilvestrar.club/lourenco/webmail.git`; `REPO_SECRET` created. Runner is `nspawn-runner` (Gitea runner 3.5.0, Arch, host executor, label `linux-amd64`).

**Gotcha for the record:** the Gitea Actions secret API stores `data` **raw** — it does *not* base64-decode (an invalid-base64 value is accepted with 201). Encoding it as base64 makes `REPO_SECRET` a 56-char string, which fails checkout with `could not read Username` (the `Authorization: Bearer <garbage>` is rejected and git falls back to a prompt). Store the raw token. The third run attempt passed checkout/gofmt/build/vet.

## Resolution (2026-10-10)

Hosted CI mirrors hivedav's `test → build` shape and runs green on the host runner: run 278 attempt 3 and run 565 both `success` — the `test` job clears checkout, gofmt, build, vet, and the race+coverage suite; `build` clears too. `./scripts/ci.sh` stays the local one-command entry point. Because the runner is Host/no-Docker, integration-in-CI is re-scoped to hermetic in-process fakes (ticket 23), with the real-stack suite retained as the pre-release gate.
