# 26: Dependency refresh — the SAFE list

**Status:** resolved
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

## Implementation

Landed on top of `7a6667c` (dark-reader, ticket 18), so the gate below is a re-verification against
current `HEAD`, not the audit's snapshot run.

### Root module — as landed

| Module | Before | After |
|---|---|---|
| `github.com/emersion/go-vcard` | `v0.0.0-20241024213814-c9703dde27ff` | `v0.1.0` |
| `github.com/emersion/go-smtp` | `v0.25.1` | `v0.26.0` |
| `github.com/migadu/go-managesieve` | `v0.1.3` | `v0.1.7` |
| `github.com/pelletier/go-toml/v2` | `v2.2.3` | `v2.4.3` |
| `github.com/jackc/pgx/v5` | `v5.11.0` | `v5.13.0` |
| `github.com/jackc/puddle/v2` (indirect) | `v2.2.2` | `v2.2.3` |

`go mod tidy` and `go mod verify` (`all modules verified`) clean. The `go.mod`/`go.sum` diff is
exactly those six lines: no toolchain-line change, no other indirect moved, nothing pinned anything
back. `tools/browser-smoke/go.mod` is where the smoke module's versions stay; the root `go.mod` has
no `chromedp` line.

### Nested module `tools/browser-smoke` — as landed

| Module | Before | After |
|---|---|---|
| `github.com/chromedp/chromedp` | `v0.21.0` | `v0.24.0` |
| `github.com/chromedp/cdproto` | `v0.157.8` | `v0.160.12` |
| `github.com/go-json-experiment/json` (indirect) | `v0.0.0-20260213210345-44df1a37e875` | `v1.27.2` |

`go mod tidy`, `go build ./...` and `go vet ./...` clean there.

### New test

`internal/config/config_test.go`: `TestLoadMalformedTOML` — a `[server]` / `listen_addr = ` syntax
error must fail with a message naming the file (`config.toml`) and the offending source line
(`2| listen_addr`, plus go-toml's caret and `unexpected character` text), and must not be a bare
`toml: ...` string. It is an **independent regression pin**, not proof of the go-toml/v2 v2.4.x
parser/`*toml.DecodeError` rewrite: v2.2.3 already rendered the numbered source line through
`DecodeError.String()` (checked against the pinned v2.2.3 module: the same `[server]` /
`listen_addr = ` document prints `2| listen_addr` there too), so the test would have passed
before the bump. What it holds is that an operator keeps getting a usable, located error —
file, line and caret — whatever the parser revision underneath.

### Gate — `scripts/ci.sh`, full run, exit 0

- `gofmt -l .` empty; `go build ./...` and `go vet ./...` (`CGO_ENABLED=0`) clean.
- `govulncheck ./...` — quoted verbatim: `No vulnerabilities found.` (still zero findings).
- `go test ./... -race -count=1` (with coverage) all packages `ok`; coverage floor gate passed.
- `go test ./tests/integration -count=1` all pass (61.8s), against the dev stack: DSNs sourced from
  `/home/claude/webmail-dev/dev.env`, Postgres on `127.0.0.1:55432` verified with
  `pg_isready -h 127.0.0.1 -p 55432` (the bare form probes the wrong port).

### Manual smoke run — the nested trio's gate (not green; not attributable to this bump)

`tools/browser-smoke/cmd/smoke` against a `/tmp` build of `./cmd/webmail` from this tree on
`127.0.0.1:8090` (8081/8082 were held by other agents' instances, so `WEBMAIL_SMOKE_BASE` pointed
the probe elsewhere; output redirected to a file, killed past 3 minutes): **22 PASS / 2 SKIP /
2 FAIL**, exit 1.

- `SKIP FRAME-REBIND` and `SKIP FILTERS` (ManageSieve 4190 unreachable) are the documented
expected skips.
- `FAIL MESSAGE-ACTIONS`: `no message in the first 5 rows rendered all seven actions ...
  Controls:8 ... [Reply Reply all Forward Flag Reply Later Set Aside Lighten this message Delete]`.
  The action row now has **eight** controls because ticket 18 added the reader's
  "Lighten this message" toggle; the check still demands `Controls == 7`, so it is stale against the
  concurrent tree, not a regression from these bumps.
- `FAIL MODE-NAV` (intermittent): one run failed with `clicking mail-calendar left the address bar
  at "/calendar" with "mail" rendered`; the other two runs of the day passed it.

**Parity evidence that none of this comes from the bump:** the same app was probed with a
`cmd/smoke` binary built from the pre-bump nested module (a detached worktree of `7a6667c`,
chromedp `v0.21.0`/cdproto `v0.157.8`). It reproduced `MODE-NAV`, `KEYBOARD` and `MESSAGE-ACTIONS`
failures identically, including against another agent's running app tree. The `KEYBOARD` failure
(`context deadline exceeded` reopening `/mail`) appeared with both binaries while the dev IMAP
server was carrying several agents' app instances, and cleared on a fresh app start — an environment
load timeout, not a driver difference. No smoke check behaves differently between the two chromedp
versions on this tree.
