# Blueprint render guard — `docs/blueprint.json` → `docs/BLUEPRINT.md`

Backlog item 4 of [`backlog.md`](backlog.md). Done-criterion: editing `docs/blueprint.json`
without re-rendering fails a command in CI **and** locally in `go test ./...`, with the fix
being to run the renderer.

## The guard

`TestBlueprintMDMatchesJSON` in `internal/server/blueprint_test.go` (package `server_test`),
beside `TestDesignMDMatchesAppCSS` — the same shape: a document tested against its source of
truth.

`scripts/render-blueprint.py` takes no arguments and resolves both paths from its own location
(`ROOT = Path(__file__).resolve().parent.parent`, `SRC = ROOT/docs/blueprint.json`,
`OUT = ROOT/docs/BLUEPRINT.md`), so it cannot be pointed at a temporary output. The test
therefore writes a two-file copy of the tree — `scripts/render-blueprint.py` and
`docs/blueprint.json` — into `t.TempDir()`, runs the real renderer there with `python3`, and
compares the fresh render with the committed `docs/BLUEPRINT.md`. The tracked file is never
written; the only interpreter work is one script run (~30 ms).

On failure the message names the remedy and prints a bounded excerpt: `8` lines of context per
side around the first differing line, with line numbers and the line counts — not the 40 KB file.

The two failure modes are distinct at a glance:

- `python3 is required to re-render docs/BLUEPRINT.md but is not on PATH (…)` — environment.
- `docs/BLUEPRINT.md is stale against docs/blueprint.json: run
  \`python3 scripts/render-blueprint.py\` and commit the result (never edit the markdown by
  hand).` — drift.

## Red, observed

`docs/BLUEPRINT.md` was hand-edited in two places (title and `## Objective`) and restored with
`git checkout --`; `md5 29bf5ef740a420485a560603ca596e6d` before and after (the figure recorded
by ticket 11).

```
--- FAIL: TestBlueprintMDMatchesJSON (0.03s)
    blueprint_test.go:42: docs/BLUEPRINT.md is stale against docs/blueprint.json: run `python3 scripts/render-blueprint.py` and commit the result (never edit the markdown by hand).
        committed has 2985 lines, the render has 2985; first difference at line 1
        --- committed docs/BLUEPRINT.md
             1| # Blueprint (edited by hand)
        ...
        --- rendered from docs/blueprint.json
             1| # Blueprint
FAIL	git.assilvestrar.club/lourenco/webmail/internal/server	0.036s
```

## Green, observed twice

```
--- PASS: TestBlueprintMDMatchesJSON (0.03s)
ok  git.assilvestrar.club/lourenco/webmail/internal/server  0.034s
--- PASS: TestBlueprintMDMatchesJSON (0.03s)
ok  git.assilvestrar.club/lourenco/webmail/internal/server  0.033s
```

`go test -count=1 ./internal/server/` → `ok … 4.827s`, `gofmt -l .` empty, `go vet ./...` and
`CGO_ENABLED=0 go build ./...` exit 0, `git diff docs/BLUEPRINT.md` empty.

## The python3 decision

**Fail loudly, no skip.** `exec.LookPath("python3")` failing is a `t.Fatalf`, not a `t.Skip`: a
test that vanishes when its tool is missing is a deleted test, and this phase's lessons are
about gates that were assumed to work.

**Interpreter presence in CI is unverified.** The workflow names no `container:`/`image:` — the
`linux-amd64` runner is Host mode, so the job uses the host's own tools — and this sandbox is
neither that host nor able to read Gitea's API (private repo; the token in
`/home/claude/webmail-dev/gitea.token` returns 401 and an unauthenticated repo read is 404).
No `apt-get`/`sudo` install step was guessed at: a speculative install in a Host-mode runner is
its own way of reding a build. **Symptom if the host lacks python3:** the first run after this
push fails with the "python3 is required … but is not on PATH" line above. **Remedy:** install
the distro python3 on the runner image, or decide the guard runs locally only.

**CI outcome is unobservable from this sandbox** — the push is the experiment, and the result
has to be watched by the maintainer.

## CI: where the check has to live

`.gitea/workflows/ci.yaml` ignored `docs/**`, so a blueprint-only commit ran no CI and the new
test could never fire on the drift it guards. `docs/**` was dropped from `paths-ignore` and the
comment block rewritten to say why (`docs/blueprint.json` and `docs/BLUEPRINT.md` are read by
the suite), mirroring ticket 11's narrowing for `DESIGN.md`. `.scratch/**` stays ignored.
