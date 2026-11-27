# 21: Bump x/net off the stale parse path, and make govulncheck part of the release

**Status:** resolved
**Type:** task
**Blocked by:** (none)

## Problem

P1-2 of `.scratch/aerion-lessons/sanitization-security-review.md`: `go.mod:19` pins
`golang.org/x/net v0.26.0`. That version predates the `x/net/html` fix for CVE-2024-45338 /
GO-2024-3333 (malformed/foreign-content HTML handling), and `x/net/html` is the parser under
every seam that touches attacker bytes: bluemonday's tokenizer, `internal/sanitize/remote.go:70`
(`xhtml.Parse`), `internal/sanitize/render.go:62`, and `jaytaylor/html2text` via
`internal/compose/reply.go:213` (the reply plain path). Every opened message runs attacker HTML
through it; the 1 MiB per-part cap bounds the work but does not remove the surface.

**Caveat carried from the review, and the reason this ticket mandates govulncheck:** the fixed
version number (v0.33.0) and the advisory id came from model knowledge, not a live advisory
lookup. Treat the number as a hypothesis. Verify the exact fixed version against the live
advisory with `govulncheck` and treat its output, not the ticket text, as the acceptance evidence.

## Acceptance

- Run `govulncheck ./...` **before** the bump and record the result (expected: it reports the
  x/net finding, which is the ticket's own evidence that the pin is live). If `govulncheck` is
  not installed, `go install golang.org/x/vuln/cmd/govulncheck@latest` into the host tool cache —
  it is a tool, not a module dependency, and must not enter `go.mod`.
- `go get golang.org/x/net@latest` (must land ≥ the version the live advisory names as fixed;
  `go mod tidy` after). If any transitive pin holds x/net back (`html2text`, bluemonday), bump
  the holder and say so in the ticket's closing note.
- Run `govulncheck ./...` **after** the bump: zero vulnerabilities reachable from this module.
  That run is the acceptance evidence for the version choice — quote its summary line in the
  ticket close-out.
- Full gate: `go build ./... && go vet ./... && go test ./...` (the sanitize, compose and server
  suites exercise the parser directly; the HTML fixtures in
  `internal/sanitize/probe_test.go` are the mutation corpus and must stay green).
- Add `govulncheck` to the release ritual, following the existing conventions rather than
  inventing a lane:
  - `scripts/ci.sh` is the documented pre-release gate ("Everything below is exercised by the same
    gate CI runs", `docs/deployment.md:13-16,33-40`). Add a `govulncheck ./...` step there, in the
    same style as the existing `echo "==> …"` steps, after `go vet ./...` and before the tests.
  - `docs/deployment.md:617-640` (§10 "Release dry run") is where the release steps live; add one
    sentence naming `govulncheck` as part of the pre-release gate, matching the section's prose
    voice and its preference for naming the command inline.
  - Do **not** wire `govulncheck` into `.gitea/workflows/release.yaml`: that workflow runs on a
    tag with no network advisory availability guarantee, and it must keep using only the
    job-scoped `GITEA_TOKEN` — no new repository secret (`docs/dev-environment.md`, the
    credentials-outside-the-repo section). If the advisory DB needs network in a restricted
    environment, the same file's credential rules apply: reference `/home/claude/webmail-dev/`,
    never commit values.
- `go.mod`/`go.sum` diff is the dependency update only — no toolchain bump, no unrelated
  dependency churn.

## Files likely touched

`go.mod`, `go.sum`, `scripts/ci.sh`, `docs/deployment.md`.

## Implementation note

**The ticket's version hypothesis was too optimistic, in both directions.** The live advisory
lookup (`govulncheck`, real DB, not model memory) put the minimum fixed x/net far above
v0.33.0 and named a module the ticket did not: the pre-bump scan reported **13 vulnerabilities
reachable from this module's call graph, from 2 modules**.

`govulncheck ./...` at x/net v0.26.0 / x/text v0.29.0 (summary line verbatim:
`Your code is affected by 13 vulnerabilities from 2 modules.`):

| module | advisory | fixed in | reachable via |
| --- | --- | --- | --- |
| x/net | GO-2026-6866 | v0.62.0 | `sanitize.render` → `html.Render` (`internal/sanitize/remote.go:246`) |
| x/net | GO-2026-6860 | v0.62.0 | `sanitize.MessageDocument` → `html.Parse` (`internal/sanitize/render.go:63`) |
| x/net | GO-2026-5030 / -5029 / -5028 / -5027 / -5025 | v0.55.0 | `html.Parse` |
| x/net | GO-2026-4441 / -4440 | v0.45.0 | `html.Parse` |
| x/net | GO-2025-3595 | v0.38.0 | `html.Parse`, and `sanitize.RenderBody` → bluemonday → `html.Tokenizer.Next` (`internal/sanitize/remote.go:62`) |
| x/net | GO-2024-3333 | v0.33.0 | `html.Parse` |
| x/text | GO-2026-6629 | v0.41.0 | `store.openPool` → pgxpool → `precis.Profile.String` (`internal/store/store.go:174`) |
| x/text | GO-2026-5970 | v0.39.0 | `store.openPool` → pgxpool → `norm.Form` |

So the fix version the ticket cited (CVE-2024-45338 / GO-2024-3333 → v0.33.0) was only the *oldest*
of eleven open x/net findings; the newest required v0.62.0. The x/text pair is the same shape of
mistake the review warned about — a module nobody had looked up.

**Change.** `golang.org/x/net v0.26.0 => v0.63.0` (latest, and the only version that clears the
v0.62.0 advisories), `go mod tidy`, `go mod verify` clean. The toolchain itself moved x/text
`v0.29.0 => v0.44.0` and x/sys `v0.48.0 => v0.50.0` as x/net v0.63.0's own requirements, and
x/sync `v0.23.0 => v0.25.0` as x/text v0.44.0's — `go mod graph` shows both edges
(`golang.org/x/net@v0.63.0 golang.org/x/text@v0.44.0`,
`golang.org/x/text@v0.44.0 golang.org/x/sync@v0.25.0`) — and the x/text move
clears both x/text advisories, so no separate x/text edit
was needed. No other module moved, no toolchain bump, and no pin from `bluemonday` or
`html2text` held x/net back.

**Post-bump scan** (`govulncheck ./...`, verbatim):

```
No vulnerabilities found.

Your code is affected by 0 vulnerabilities.
This scan also found 1 vulnerability in packages you import and 0
vulnerabilities in modules you require, but your code doesn't appear to call
these vulnerabilities.
```

**One imported-but-unreachable finding is left open on purpose:** GO-2026-7029 (unbounded
allocation during a BDAT transaction in `github.com/emersion/go-smtp@v0.25.0`, fixed v0.25.1).
It is in a package this module imports but never calls — the affected symbol is server-side BDAT
intake and this app is an SMTP *client* — and bumping it is outside this ticket's "dependency
update only" boundary. Worth its own patch bump.

**Gate** (dev stack up, secrets sourced from `/home/claude/webmail-dev/dev.env`):
`go build ./...` OK, `go vet ./...` OK, `go test ./... -count=1` — 32 packages `ok`, 0 failures,
including `internal/sanitize` (the `probe_test.go` mutation corpus), `internal/compose` and
`tests/integration` (63s, actually ran against Postgres/the dev mail stack, not skipped).

**Release ritual.** `scripts/ci.sh` gains an `echo "==> govulncheck ./..."` step between
`go vet ./...` and the tests, run as `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` so
the tool is never installed into `go.mod` and CI carries no tool state; the script's header
comment and `docs/deployment.md`'s two gate summaries name the scan. `docs/deployment.md` §10 now
records that the pre-release gate includes `govulncheck` and why the tag workflow deliberately
does not (§10 keeps the `GITEA_TOKEN`-only, secret-free rule). `.gitea/workflows/release.yaml`
is untouched.
