# 25: Bump go-smtp past GO-2026-7029

**Status:** resolved
**Type:** task
**Blocked by:** (none)

## Problem

The closing note of `.scratch/aerion-lessons/issues/21-bump-xnet-and-add-govulncheck.md` records
one deliberately-open finding from the post-bump `govulncheck ./...` run:

> **One imported-but-unreachable finding is left open on purpose:** GO-2026-7029 (unbounded
> allocation during a BDAT transaction in `github.com/emersion/go-smtp@v0.25.0`, fixed v0.25.1).
> It is in a package this module imports but never calls — the affected symbol is server-side
> BDAT intake and this app is an SMTP *client* — and bumping it is outside this ticket's
> "dependency update only" boundary. Worth its own patch bump.

`go.mod:10` still pins `github.com/emersion/go-smtp v0.25.0`. The module is imported for its
*client* side (`internal/smtp/client.go:21`, plus the `internal/deps/deps.go:15` pin and the
`tests/faketier/fakesmtp_test.go:19` fake), so the scan's reachability verdict is right on the
current call graph: the vulnerable BDAT intake path is not reached. But the finding is live in
`go.mod`, it sits on the dependency every outbound send goes through, and the fix is a single
patch version — a leftover that makes every future `govulncheck` run read as "not clean".

This ticket is that patch bump. Per ticket 21's lesson, the advisory ids and version numbers
above come from the scan record, not from a fresh lookup: re-verify against the live database
and treat `govulncheck`'s output, not this text, as the acceptance evidence.

## Acceptance

- Patch bump `go.mod` to `github.com/emersion/go-smtp` **≥ v0.25.1** (the version the live
  advisory names as fixed; `go mod tidy` after, `go mod verify` clean). No toolchain bump, no
  unrelated dependency churn in the `go.mod`/`go.sum` diff — if a transitive pin holds go-smtp
  back, bump the holder and say so in the closing note.
- A **live** `govulncheck ./...` re-run after the bump shows **zero remaining findings** — the
  imported-but-unreachable GO-2026-7029 entry is gone, not merely still unreachable. Quote the
  run's summary lines verbatim in the ticket's closing note, the way ticket 21 did.
- Full gate green: `scripts/ci.sh`, i.e. `gofmt -l .` empty, `go build ./...`, `go vet ./...`,
  `govulncheck ./...`, and `go test ./... -count=1` (note `internal/smtp` and
  `tests/faketier` — the fake SMTP server is the go-smtp *server* side, so it is the one place a
  client-side bump could surface an API change; `tests/integration` must actually run).
- `docs/deployment.md` **unchanged** unless it carries a dependency version table that names
  go-smtp; it currently has none (its `govulncheck` mentions at `:15`, `:39`, `:626-628` are the
  release gate, not a version pin), so this ticket should touch `go.mod`/`go.sum` only.

## Files likely touched

`go.mod`, `go.sum` (plus the ticket itself for the closing note).

## Implementation

**Version.** `github.com/emersion/go-smtp v0.25.0 => v0.25.1` — the minimum version the live
database names as fixed, i.e. the patch bump this ticket asks for. `go mod tidy` and
`go mod verify` clean. `v0.26.0` exists and is the latest, but that is a minor bump outside this
ticket's "patch bump … no unrelated dependency churn" boundary, and v0.25.1 already scans clean.

**Diff shape.** The `go.mod`/`go.sum` change is exactly one line each — the `require` line and the
module's two `go.sum` hashes. No transitive pin held go-smtp back, nothing else moved, and there is
no toolchain bump. Nothing outside `go.mod`/`go.sum` changed in the code: the go-smtp *server* API
used by `tests/faketier/fakesmtp_test.go` and the *client* API used by
`internal/smtp/client.go` are unchanged in this patch.

**Pre-bump scan** (`go run golang.org/x/vuln/cmd/govulncheck@latest -show verbose ./...`), which is
the ticket's evidence that the pin was live:

```
Vulnerability #1: GO-2026-7029
    Unbounded memory allocation during BDAT transaction in
    github.com/emersion/go-smtp
  More info: https://pkg.go.dev/vuln/GO-2026-7029
  Module: github.com/emersion/go-smtp
    Found in: github.com/emersion/go-smtp@v0.25.0
```

with the default (non-verbose) run summary:

```
=== Symbol Results ===

No vulnerabilities found.

Your code is affected by 0 vulnerabilities.
This scan also found 1 vulnerability in packages you import and 0
vulnerabilities in modules you require, but your code doesn't appear to call
these vulnerabilities.
```

**Post-bump scan** (`go run golang.org/x/vuln/cmd/govulncheck@latest ./...`, exit 0) — the whole
output, verbatim:

```
No vulnerabilities found.
```

The imported-but-unreachable entry is gone, not merely still unreachable: the run no longer prints
the "This scan also found 1 vulnerability in packages you import" paragraph, so this module is now
clean in all three categories (reachable, imported, required).

**Gate** (dev stack up, `go test` with `/home/claude/webmail-dev/dev.env` sourced, Postgres
cluster on 127.0.0.1:55432): `gofmt -l .` empty, `go build ./...` (CGO_ENABLED=0) OK,
`go vet ./...` OK, `govulncheck ./...` clean, and `go test ./... -count=1` — 32 packages `ok`,
0 failures, including `internal/smtp`, `tests/faketier` (the fake SMTP server side) and
`tests/integration` (61.8s, actually ran against Postgres/the dev mail stack, not skipped).
`docs/deployment.md` untouched: it carries no dependency version table naming go-smtp.
