# 02: Host webmail on Gitea and mirror hivedav CI

**Type:** task
**Blocked by:** 01
**Status:** claimed

**What to do:** publish webmail as a repository on `git.assilvestrar.club` with a git remote, then add `.gitea/workflows/ci.yaml` modelled on hivedav's (`test → build → release-on-tag`), folding webmail's own gofmt/build/vet/race/coverage/integration steps in. The integration job's shape depends on ticket 01's answer.

- [ ] remote added and the existing history pushed
- [ ] workflow runs `test` on push to the default branch
- [ ] `build` job runs `go build ./...` (skipped on tags, like hivedav)
- [ ] integration suite runs **unskipped** if the runner supports service containers; otherwise the limitation is recorded with the reason
- [ ] `./scripts/ci.sh` remains the local one-command entry point

**2026-10-10 decision:** the `linux-amd64` runner is Host mode with no Docker, so `services:` is unavailable. Hosted CI therefore runs gofmt/build/vet/race only (`.gitea/workflows/ci.yaml` drafted accordingly); the real-stack integration suite stays the pre-release gate, and hermetic coverage moves to ticket 23 (in-process fakes). Push + runner confirmation are still owed by the operator.
