# Working agreements

## Agent skills

### Issue record

The open phase's tickets are local: they live under `.scratch/<VERSION>/issues/`
and are never committed. A decision that outlives the work becomes an ADR.
Conventions: [`docs/agents/README.md`](docs/agents/README.md) and
[ADR-0028](docs/adr/0028-local-scratch-is-not-a-record.md).

### Domain docs

Single-context: `docs/GLOSSARY.md` + `docs/DESIGN.md` + `docs/adr/` under
`docs/`, beside the map that lists everything else. Read `docs/GLOSSARY.md`
before naming a concept and the ADRs that touch the area you are about to
change. The documentation map, in tiers, is
[`docs/README.md`](docs/README.md).

### What lives where

- `.pi/` (including `.pi/skills/`) is **gitignored local harness configuration**, not part of the repo. Edits there exist on one machine and are never reviewed or shared.
- The project's design rules live in the committed, test-guarded `docs/DESIGN.md`; `baseline-ui` is only a pointer at it. When a rule matters to the repo, it belongs in `docs/DESIGN.md`, not in a skill.
- `use-modern-go` is a **host-level skill** at `~/.pi/agent/skills/use-modern-go/SKILL.md`, not a repo skill; `AGENTS.md` names it so an agent applies it, but nothing in the repo carries its text.

## Working agreements

- **Independent review is required.** Every implemented ticket is reviewed by the `reviewer` subagent — a *different model* from the implementer — before it counts as done. Implementers may be any model; the reviewer must be the `reviewer` agent with fresh context, reviewing the change against the ticket's acceptance criteria. Findings are addressed by a follow-up `worker` pass, then re-verified.
- **Bound each review prompt; an unbounded one times out.** Name the exact artefact (commit, branch, worktree) and the acceptance criteria, list the handful of files to read, and tell the reviewer to answer and stop. A reviewer left to explore does not finish; the same reviews complete only once the diff is inlined and a read budget set. Partition by review angle (server vs client, say) rather than widening one prompt. On a reviewer timeout, retry the same protocol with a tighter brief — fail the lane if you must, but never switch agents or silently skip the review.
- **A ticket's numbers are hypotheses until they reconcile with the render.** Read [`docs/agents/engineering-lessons.md`](docs/agents/engineering-lessons.md) before implementing a ticket that cites a measurement and before writing a gate — each lesson is a check and the failure it prevents.
- **Check what the environment did to the evidence before you believe a defect.** A broken environment reads exactly like a broken page: verify a mailbox over IMAP before you read a zero-row list as an empty inbox, and take a measurement through a working stack before you trust it.
- **The plan of record is authoritative, and frozen.** `docs/blueprint.json` is canonical and holds no rendering: phases up to v2.0, which is the last they change. Forward state lives in ADRs; work in progress lives in local tickets under `.scratch/<VERSION>/issues/`, which are never committed ([ADR-0028](docs/adr/0028-local-scratch-is-not-a-record.md)).
- **Secrets never enter the repo.** Dev credentials live in `$WEBMAIL_DEV_ENV` (outside the repo, chmod 600). Reference it; never copy values into committed files. Repo/host credentials also live outside the repo in `$WEBMAIL_DEV/`: `gitea.token` (Gitea HTTPS push token; username `lourenco`). The workflows need no repository secret — they use the job-scoped built-in `GITEA_TOKEN`, so do not recreate `REPO_SECRET`/`RELEASE_SECRET`. Never print or commit their values.
- **Every change ships with tests.** Drive work with the `tdd` skill; `go build ./...`, `go vet ./...`, and `go test ./...` must pass before a ticket is called done. Tests test code: no test reads a document, and a documentation edit is a review question rather than a build failure ([ADR-0027](docs/adr/0027-documentation-is-generated-or-pruned.md)).
- **Derived documentation is generated, not asserted.** `./scripts/docs.sh` writes the route inventory in `docs/compatibility.md` from `internal/server/routes.go` and `docs/DESIGN.md`'s token frontmatter from `static/app.css`. Run it in the same commit as a change that moves a route or a design token; `./scripts/docs.sh -check` reports staleness without rewriting.
- **Modern Go style is mandatory.** Apply the `use-modern-go` skill to all Go code. This module targets **Go 1.27** (`go.mod`), so freely use modern stdlib/built-ins up to that version: `slices`/`maps`/`cmp`, `new(val)` instead of `&tmp`, `errors.AsType`, `strings.SplitSeq`/`FieldsSeq` when iterating, `wg.Go`, `t.Context()` in tests, `b.Loop()` in benchmarks, `omitzero` instead of `omitempty` for time/slice/map/struct fields. Never use a feature newer than the target version.
- **Log levels have a written policy.** The key is `log.level` (`SQUARESPHERE_LOG_LEVEL`, default `info`; values `debug`, `info`, `warn`, `error` — see `docs/configuration.md`). `info` is one line per decision or outcome — a sync branch that rebuilt, a connection replaced, a pool sized; `debug` is per-message, per-IMAP-command, per-batch, per-timer, or a per-folder re-validate that costs nothing to skip; `warn` and `error` mean a degraded path was carried on or a request broke. The default level is `info` and never quieter, so a plain local run (`go run ./cmd/squaresphere`) shows the app working while per-message work stays invisible.
- **Log the thing that degrades silently, not just the thing that fails.** `Store.LogPoolStats` (`internal/store/store.go`) samples acquired/idle connections and empty-acquire wait at `debug` from the readiness probe, so an exhausted pool is observable instead of inferred from slow page renders; the pool's own sizing is one `info` line at open.
- **UI smoke checks live in the nested `tools/browser-smoke/` module.** Browser smoke testing runs in a headless Chrome (Chrome for Testing `chrome-headless-shell` + `chromedp`) from the nested module `git.assilvestrar.club/lourenco/squaresphere/tools/browser-smoke`; it is deliberately not wired into `go test` or CI. Procedure and gotchas: [`tools/browser-smoke/README.md`](tools/browser-smoke/README.md). **The main module must not depend on browser tooling** — keep `chromedp` and browser tests out of the root `go.mod`.
