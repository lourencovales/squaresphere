# 25: Bump go-smtp past GO-2026-7029

**Status:** open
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
