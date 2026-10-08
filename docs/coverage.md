# Test coverage

This is the coverage picture for the v0.1 test pyramid: what is measured, how to
reproduce it, and where coverage is deliberately thin because a unit test cannot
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

Measured on the dev stack (Go 1.27, `-race`):

| Package | Statements |
| --- | --- |
| `internal/auth` | 84.6% |
| `internal/cache` | 87.6% |
| `internal/compose` | 86.6% |
| `internal/config` | 79.0% |
| `internal/imap` | 85.9% |
| `internal/mailparse` | 94.9% |
| `internal/plugins` | 95.6% |
| `internal/sanitize` | 94.8% |
| `internal/server` | 77.3% |
| `internal/session` | 89.2% |
| `internal/smtp` | 84.0% |
| `internal/store` | 76.7% |
| `internal/updates` | 96.0% |
| `internal/web` | 89.5% |
| **module total** | **81.9%** |

`cmd/webmail`, `cmd/migrate` and the embedded-asset helpers are wiring covered
end to end by the integration suite and a manual `ci.sh` run, not by unit tests.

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

## Coverage added by this ticket

The named areas already had tests; the gap-closing pass added branch coverage
where the profile showed genuinely untested behaviour (measured per package on
the dev stack, before → after):

| Package | Before | After |
| --- | --- | --- |
| `internal/sanitize` | 93.4% | 94.8% |
| `internal/mailparse` | 94.4% | 94.9% |
| `internal/imap` | 85.1% | 85.9% |
| `internal/server` | 76.0% | 77.3% |

New tests: `ParseRemotePolicy`'s safe default for unknown/empty preferences
(`internal/sanitize/remote_policy_test.go`); `PartError`'s section label and
`errors.Is` unwrap (`internal/mailparse/model_test.go`); `mailMessages` /
`addressLabel` decoding a cached envelope document (date preference, flag
bitmask, corrupt JSON) and `responseWriter.Unwrap` reaching the wrapped writer
(`internal/server`); `SyncBranch` and `ExpungePath` log labels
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
