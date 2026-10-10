# 01: Gitea runner service-container capability and hivedav action pinning

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

Can the `linux-amd64` Gitea Actions runner behind `git.assilvestrar.club` run Docker job containers / `services:`? If it can, dovecot + postfix + postgres can come up as job services and the integration suite runs truly hermetic — that is the fix for the non-hermetic debt line. If it cannot, the integration suite must point at pre-provisioned services or the limitation is consciously re-recorded.

Also establish exactly how hivedav authenticates and pins its actions — `lourenco/actions/checkout@v1` with `REPO_SECRET`, `lourenco/actions/release@05a2a1fb129717e1a140c3e2cfaf7586585745b6` with `RELEASE_SECRET` — so ticket 02 mirrors a working setup.

**Answer records:** runner type/scope, Docker availability, and the exact pin strings + secret names to reuse.

## Answer (verified 2026-10-10)

**hivedav pins — verified verbatim** from `.gitea/workflows/ci.yaml` at `git.assilvestrar.club/lourenco/hivedav`:

- jobs: `test` (`go mod download`, `go test -v ./...`) → `build` (`make build`, skipped on tags) → `release` (on `refs/tags/v*`: cross-build, extract notes from `CHANGELOG.md` via `awk`, publish through the release action).
- `runs-on: linux-amd64`.
- `uses: lourenco/actions/checkout@v1` with `token: ${{ secrets.REPO_SECRET }}`.
- `uses: lourenco/actions/release@05a2a1fb129717e1a140c3e2cfaf7586585745b6` with `token: ${{ secrets.RELEASE_SECRET }}`.
- triggers: push to `master`, `v*` tags, PRs to `master`.

**`services:` capability — verified** from the Gitea Runner 3.x docs: containerized jobs need a Docker daemon; execution mode follows the runner's labels, and `services:` (like `docker://` actions) needs a Docker daemon **even in host mode**. Podman is unsupported. So a Docker-capable runner can run `services:`; a host runner with no daemon cannot.

**Still unknown (needs instance access, now carried by ticket 02):** which labels/execution mode the `linux-amd64` runner registers and whether a Docker daemon is reachable. Also reconcile with `docs/dev-environment.md`'s "no Docker in build/tests" posture.

Sources: `git.assilvestrar.club/lourenco/hivedav` `.gitea/workflows/ci.yaml`; https://docs.gitea.com/runner/

## Update (2026-10-10) — runner mode now known

The `linux-amd64` runner is **Host mode with no Docker daemon**, so `services:` is unavailable: the Docker branch of this answer is closed. Hosted CI therefore runs gofmt/build/vet/race only; the real-stack integration suite stays the pre-release gate, and hermetic protocol coverage moves to ticket 23 (in-process fakes). See ticket 02 and `map.md`.
