# 02: Productize the browser smoke harness as a nested module

**Type:** task
**Blocked by:** —
**Status:** resolved

**What to build:** give the browser smoke checks a versioned home in the repo
without adding a browser dependency to the main module.

## Context

The v0.4→v0.4.1 smoke and diagnostic probes were written as a throwaway module
at `/home/claude/browser-spike` (`main.go` 1414 lines, `diag/main.go` 1611
lines, `chromedp` over CDP). They found two real bugs, but they live outside the
repo, so they are unversioned and each session re-creates them.

Decision (this effort): move them into a **nested Go module** under
`tools/browser-smoke/`. A nested module is excluded from the parent module's
build, so `go build ./...` / `go test ./...` at the repo root stay clean and
`chromedp` never enters the root `go.mod`. This supersedes the "not in this
module" wording in `AGENTS.md` and `docs/dev-environment.md`.

## Deliverable

- `tools/browser-smoke/go.mod` — module
  `git.assilvestrar.club/lourenco/webmail/tools/browser-smoke`, go 1.27,
  requiring `chromedp` (+ committed `go.sum`).
- `tools/browser-smoke/cmd/smoke/main.go` — the smoke checks (login, CSP,
  sandboxed iframe, long poll, realtime OOB, search, keyboard, login failure,
  CSRF failure, filters, calendar, contacts, compose upload).
- `tools/browser-smoke/cmd/diag/main.go` — the diagnostic checks (iframe
  height, console crawl, malicious email, no-JS, htmx semantics, compose
  autosave, full keyboard).
- `tools/browser-smoke/README.md` — what it is, how to provision
  `chrome-headless-shell`, how to run each command, and the gotchas (htmx 4
  ignores synthetic input; opaque-origin frame; ManageSieve 4190 unreachable).
- `AGENTS.md` + `docs/dev-environment.md` — point at the nested module and
  reframe the rule as "the main module must not depend on browser tooling".

## Constraints

- Behaviour-preserving: same checks, same `PASS`/`FAIL`/`SKIP` output.
- Moving the files as two `cmd/` packages is enough; dedupe shared helpers only
  if low-risk (a test tool may keep self-contained commands).
- Do **not** add the nested module to CI: the runners have no Chrome; document
  it as an on-demand tool.
- The root module must not change: `git diff` on `go.mod`/`go.sum` at the root
  must be empty.

## Verification

- `cd tools/browser-smoke && go build ./... && go vet ./...` clean.
- `go test ./...`, `go build ./...`, `go vet ./...`, `gofmt -l .` at the repo
  root unaffected.
- Run `go run ./cmd/smoke` and `go run ./cmd/diag` against the running dev app
  and confirm the same results as the pre-move probes.
- Independent `reviewer` pass.
