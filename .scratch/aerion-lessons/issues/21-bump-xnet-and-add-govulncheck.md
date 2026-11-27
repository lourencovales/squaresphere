# 21: Bump x/net off the stale parse path, and make govulncheck part of the release

**Status:** open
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
