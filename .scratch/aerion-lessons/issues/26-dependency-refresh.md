# 26: Dependency refresh — the SAFE list

**Status:** open
**Type:** task
**Blocked by:** (none)

## Problem

The two security-driven bumps of this cycle are in: `golang.org/x/net v0.63.0` (ticket 21) and
`github.com/emersion/go-smtp v0.25.1` (ticket 25, GO-2026-7029). The maintainer asked whether
anything else in the module graph is worth taking. The full audit — every direct dependency, its
gap to latest, an exported-API diff against the candidate, and a build/test run with the bump
applied — lives in **`.scratch/aerion-lessons/dependency-audit.md`**. Read it before starting; this
ticket is only the part that is safe to do mechanically.

Five root dependencies and the nested smoke module's three are patch/minor bumps with **no API
surface we use removed and no behaviour we depend on changed**. All of them were applied together to
a clean `HEAD` snapshot in a throwaway copy and came out green: `go build ./...`, `go vet ./...`,
`go test ./... -count=1`. This ticket lands exactly those and nothing else.

Everything that is worth taking but touches API or behaviour is deliberately **not** in this
ticket. It is recorded — with its reason and its acceptance sketch — in the audit, as these
future tickets-in-waiting:

- **go-ical refresh** (`v0.0.0-20240127095438-fc1c9d8fb2b6` → `v0.0.0-20261112170022-46c5b53a1723`):
  the decoder stops panicking on a malformed param, the encoder refuses CR/LF in param values, and
  `RDATE`-only recurrence sets are fixed — all three change behaviour on input we do not control, so
  it needs its own tests rather than a line in this PR.
- **go-webdav v0.7.0 → v0.8.0**: `PutCalendarObject`, `PutAddressObject` and `RemoveAll` gain an
  `opts` argument (5 call sites), multistatus/malformed data become non-fatal, and `ReadOnly` is
  derived from `current-user-privilege-set`. A breaking minor, not a bump.
- **modernc.org/sqlite v1.60.1 → v1.63.0 with modernc.org/libc v1.77.1 → v1.80.1**: the
  context-aware lock waits and shared-cache `BeginTx` are the fixes we want, but `SQLITE_OPEN_NOMUTEX`
  and the zero-length-BLOB `nil → []byte` change need a deliberate data-integrity gate. The two
  versions must move **together** (upstream issue #177), which is why it is not a `go get`.

And these are called LEAVE-ALONE, with reasons, in the audit so nobody re-audits blindly:
`go-imap/v2` stays on `beta.8` (beta train; `beta.9` is drop-in but its fixes all land in the
delicate sync/IDLE core — take it when a named beta-9 bug bites), `go-sasl` / `bluemonday` /
`rrule-go` / `html2text` / `go-message` are already `@latest`, every `golang.org/x/*` module is at
its latest release (there is **no** second stale x/ module behind the x/net advisory), and
`modernc.org/libc` must never be bumped on its own — it follows `modernc.org/sqlite`'s own pin.

## Acceptance

- Bump exactly these, and nothing else, in the root `go.mod`:

  | Module | From | To |
  |---|---|---|
  | `github.com/emersion/go-vcard` | `v0.0.0-20241024213814-c9703dde27ff` | `v0.1.0` |
  | `github.com/emersion/go-smtp` | `v0.25.1` | `v0.26.0` |
  | `github.com/migadu/go-managesieve` | `v0.1.3` | `v0.1.7` |
  | `github.com/pelletier/go-toml/v2` | `v2.2.3` | `v2.4.3` |
  | `github.com/jackc/pgx/v5` | `v5.11.0` | `v5.13.0` |

  Then `go mod tidy` and `go mod verify` clean. The `go.mod`/`go.sum` diff must contain **only**
  those modules plus the one indirect that comes with pgx, `github.com/jackc/puddle/v2
  v2.2.2 → v2.2.3`. No toolchain-line change, no unrelated churn. If a transitive pin holds one of
  them back, bump the holder and name it in the closing note.
- The nested module gets the same treatment in its own commit or its own file-level change:
  `cd tools/browser-smoke && go get github.com/chromedp/chromedp@v0.24.0
  github.com/chromedp/cdproto@v0.160.12 github.com/go-json-experiment/json@v1.27.2`, then
  `go build ./...` and `go vet ./...` clean there. **The root `go.mod` must not gain a `chromedp`
  line** — the smoke tooling stays out of the main module (`docs/dev-environment.md`).
- Full gate green: `scripts/ci.sh` — `gofmt -l .` empty, `go build ./...`, `go vet ./...`,
  `govulncheck ./...`, `go test ./... -count=1`. Quote the `govulncheck` summary verbatim in the
  closing note; it is expected to stay at **zero findings**, so any new finding is a real signal, not
  churn. If a package that no longer compiles is in the way, that is someone else's in-flight work —
  stop and say so rather than fixing it here.
- One new test pinning the only behavioural surface this ticket touches: a `config.toml` with a
  syntax error must still fail with a message naming the offending field or line. `go-toml/v2`
  v2.4.x rewrapped every decode error as `*toml.DecodeError` and reimplemented the parser, so the
  test is what proves an operator still gets a usable error rather than a bare `toml: ...` string.
  If `internal/addressbook` already has a vCard fixture, add one with a very long folded line and
  assert it parses (the go-vcard `v0.1.0` fix is the quadratic unfold on exactly that shape).
- The `internal/smtp` suite and `tests/faketier` are the acceptance surface for the go-smtp bump (the
  fake SMTP server is the go-smtp *server* side), and `internal/managesieve` is the acceptance
  surface for go-managesieve — it is a **test-only** dependency there, which is why the bump is safe.
- One manual `tools/browser-smoke/cmd/smoke` run against `make dev` after the nested bump, with the
  result (pass, or the exact failure) recorded in the closing note. CI does not cover this module.

## Notes

- The audit's build/test evidence was produced on a clean `HEAD` snapshot, because the working tree
  was mid-flight (dark-reader work in `internal/sanitize`). Re-run `scripts/ci.sh` yourself after
  that work lands; do not treat the audit's green run as this ticket's gate.
- Do not "helpfully" extend this ticket with go-webdav or modernc.org/sqlite. They are separate
  tickets for the reasons above, and both have an acceptance sketch waiting in the audit.
