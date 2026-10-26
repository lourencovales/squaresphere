# Test coverage

This is the coverage picture: what is measured, how to reproduce it, where it is
**enforced**, and where coverage is deliberately thin because a unit test cannot
reach the code.

## How to run

The whole gate — gofmt, build, vet, the full suite under `-race` with a coverage
profile, then the integration suite — is one command:

```sh
./scripts/ci.sh
```

`ci.sh` sources `/home/claude/webmail-dev/dev.env` when present (the provided
IMAP/SMTP server and the local Postgres cluster), so the DB- and wire-backed
tests run and the numbers below hold. The profile is written to
`${COVERAGE_OUT:-${TMPDIR:-/tmp}/webmail-coverage.out}` and the module total is
printed at the end. Set `COVERAGE_OUT` to keep the report in a known place.

Metrics directly, without the gate:

```sh
set -a; . /home/claude/webmail-dev/dev.env; set +a
go test ./... -count=1 -coverprofile=coverage.out
go tool cover -func=coverage.out | tail -1        # module total
go tool cover -html=coverage.out -o coverage.html # per-line, in a browser
```

Without `dev.env` (a clean checkout, no services) the DB- and server-backed
tests skip cleanly, so the suite still passes but `internal/cache`,
`internal/store` and `internal/session` report only their pure helpers. That is
expected; the integration suite is what proves those paths (see
`tests/integration/README.md`).

## Current picture

Measured on the dev stack (Go 1.27, `-race`) at the v1.0 work, in ascending
order so the thin packages are visible:

| Package | Statements |
| --- | --- |
| `cmd/webmail` | 1.8% |
| `cmd/migrate` | 20.8% |
| `cmd/webmail-rotate-key` | 23.7% |
| `cmd/webmail-migrate-store` | 47.9% |
| `internal/storage/conformance` | 66.8% |
| `internal/store` | 77.6% |
| `internal/server` | 78.7% |
| `internal/managesieve` | 79.0% |
| `internal/storage/migratestore` | 79.4% |
| `internal/storage/sqlite` | 80.2% |
| `internal/smtp` | 81.3% |
| `internal/config` | 81.9% |
| `internal/compose` | 82.0% |
| `internal/cache` | 84.1% |
| `internal/imap` | 85.4% |
| `internal/storage` | 86.4% |
| `internal/addressbook` | 87.0% |
| `internal/session` | 87.7% |
| `internal/calendar` | 88.9% |
| `internal/web` | 89.5% |
| `internal/sanitize` | 91.9% |
| `internal/auth` | 92.3% |
| `internal/mailparse` | 94.6% |
| `internal/plugins` | 94.9% |
| `internal/dav` | 95.9% |
| `internal/updates` | 96.0% |
| **module total** | **80.5%** |

The `cmd/*` packages are wiring — flag parsing, config loading, and handing the
result to the libraries that do the work — and are exercised end to end by the
integration suite and by manual runs rather than by unit tests. That is why they
sit low, and why `internal/dav` at 95.9% matters more to this number than
`cmd/webmail` at 1.8% does.

**This table replaced one that was wrong.** Until the v1.0 work it showed a
81.9% module total from the v0.1 test pyramid, and omitted every package added
since — `calendar`, `dav`, `addressbook`, `storage`, `managesieve` and the SQLite
backend. The real total was 78.34%. A coverage floor chosen from that number
would have failed on arrival.

## Enforcement

The floor is enforced, not reported (see `scripts/check-gate.sh`):

- **`./scripts/ci.sh`** fails when the module total is below **80%**, and fails
  when a package that ships Go code has no tests at all.
- The **Gitea CI workflow** runs the test-presence check but not the floor: the
  floor needs the DB-backed tests, which the hermetic CI runner cannot run. It is
  a pre-release gate, which is where `ci.sh` runs.

Why two checks: a percentage cannot catch a package whose tests were deleted
while a well-covered package elsewhere rose to compensate, so "no package is
untested" is checked separately. Note the granularity — the check fires when a
package loses **all** of its tests, not when a single test file is removed.

## The named areas

| Area | Where it is tested |
| --- | --- |
| Cache ladder (sync validation ladder + render cache) | `internal/imap/incremental_test.go`, `sync_test.go`, `sync_modseq_test.go` (every rung: valid, patch, rebuild, wipe); `internal/sanitize/cache_test.go` (render cache miss/hit/LRU/version) |
| Sanitizer | `internal/sanitize/{policy,probe,css,remote,render}_test.go` plus `tests/integration/sanitize_test.go` through a real fetch |
| MIME corpus | `internal/mailparse/corpus_test.go`, `testdata/` seeds |
| Header-injection fuzz | `internal/mailparse/fuzz_test.go` (`FuzzParseHeaderValueNoLeak`, `FuzzParseMessageNoPanic`) plus `internal/compose/message_test.go` injection cases |
| Writer round-trip | `internal/compose/message_test.go` (parse the written MIME back); `internal/server/cache_messages_internal_test.go` (cached-envelope document back to a list row) |
| Pool concurrency | `internal/imap/pool_test.go`, `tests/integration/pool_test.go` |

The fuzz targets run their seed corpus under a plain `go test`; run the fuzzer
itself for a bounded time with:

```sh
go test ./internal/mailparse -run '^$' -fuzz FuzzParseHeaderValueNoLeak -fuzztime 60s
go test ./internal/mailparse -run '^$' -fuzz FuzzParseMessageNoPanic -fuzztime 60s
```

## What the v1.0 work added

Before the floor could be enforced, its premise had to be corrected: the module
total was **78.34%**, not the 81.9% this document had claimed. Rather than lower
the floor, the gap was closed:

| Package | Before | After |
| --- | --- | --- |
| `internal/dav` | 5.5% | 95.9% |
| `internal/storage` | 49.1% | 86.4% |
| `internal/server` | 77.4% | 78.7% |
| **module total** | **78.34%** | **80.5%** |

`internal/dav` mattered most: it carries the T11 SSRF boundary — discovery
refuses a cross-origin redirect because basic auth is replayed on re-issue — and
it had two test functions for 472 lines. The `internal/server` gain is
concentrated in the progressive-sync read path and its adapters (`ListMessages`,
`envelopeWriter`, `indexWriter`), which had no tests at all.

### The v0.1 gap-closing pass (history)

An earlier pass closed unit-coverage gaps in the areas named above. Its
before/after figures are deliberately **not** restated: they measure a tree that
no longer exists, and repeating them is how this document came to carry a wrong
module total for nine releases. What that pass left behind are the tests:

- `ParseRemotePolicy`'s safe default for unknown/empty preferences
  (`internal/sanitize/remote_policy_test.go`);
- `PartError`'s section label and `errors.Is` unwrap
  (`internal/mailparse/model_test.go`);
- `mailMessages` / `addressLabel` decoding a cached envelope document (date
  preference, flag bitmask, corrupt JSON) and `responseWriter.Unwrap` reaching the
  wrapped writer (`internal/server`);
- `SyncBranch` and `ExpungePath` log labels
  (`internal/imap/branch_string_test.go`).

## Known thin spots

- `cache`/`store`/`session` Postgres paths have no unit-level fake: their
  coverage depends on `dev.env` being present. The integration suite exercises
  them against the real cluster.
- The on-the-wire `Conn.FetchChangedListMetadata` (CHANGEDSINCE) has a fake in
  the ladder tests; the real wire path is covered by the integration
  incremental-sync test, not by a unit test.
- Writer error branches (`compose.Write` when the underlying writer fails) are
  unreachable without a failing writer; they are left to the happy-path
  round-trip tests rather than simulated IO errors.
