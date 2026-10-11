## Agent skills

### Issue tracker

Issues and specs live as markdown files under `.scratch/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Five canonical roles, label strings equal to their names. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: `GLOSSARY.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.

## Working agreements

- **Independent review is required.** Every implemented ticket is reviewed by the `reviewer` subagent — a *different model* from the implementer — before it counts as done. Implementers may be any model; the reviewer must be the `reviewer` agent with fresh context, reviewing the change against the ticket's acceptance criteria. Findings are addressed by a follow-up `worker` pass, then re-verified.
- **The plan of record is authoritative.** `docs/blueprint.json` is canonical; `docs/BLUEPRINT.md` is generated from it by `scripts/render-blueprint.py`. Work status lives in `.scratch/webmail-v0.1/issues/`.
- **Secrets never enter the repo.** Dev credentials live in `/home/claude/webmail-dev/dev.env` (outside the repo, chmod 600). Reference it; never copy values into committed files. Repo/host credentials also live outside the repo in `/home/claude/webmail-dev/`: `gitea.token` (Gitea HTTPS push token; username `lourenco`), `repo.secret` (`REPO_SECRET`, CI checkout), `release.secret` (`RELEASE_SECRET`, release creation). Never print or commit their values; see [`docs/dev-environment.md`](docs/dev-environment.md#repository-credentials-outside-the-repo).
- **Every change ships with tests.** Drive work with the `tdd` skill; `go build ./...`, `go vet ./...`, and `go test ./...` must pass before a ticket is called done.
- **Modern Go style is mandatory.** Apply the `use-modern-go` skill to all Go code. This module targets **Go 1.27** (`go.mod`), so freely use modern stdlib/built-ins up to that version: `slices`/`maps`/`cmp`, `new(val)` instead of `&tmp`, `errors.AsType`, `strings.SplitSeq`/`FieldsSeq` when iterating, `wg.Go`, `t.Context()` in tests, `b.Loop()` in benchmarks, `omitzero` instead of `omitempty` for time/slice/map/struct fields. Never use a feature newer than the target version.
- **UI smoke checks use an external browser, not the module.** Browser smoke testing runs in a headless Chrome (Chrome for Testing `chrome-headless-shell` + `chromedp`) from a throwaway module outside the repo; it is deliberately not wired into `go test` or CI. Procedure and gotchas: [`docs/dev-environment.md`](docs/dev-environment.md#browser-smoke-testing-agent-toolchain--not-integrated). Do not add browser tooling or a browser test to this module.
