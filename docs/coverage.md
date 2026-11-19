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

Measured on the dev stack (Go 1.27, `-race`, `./scripts/ci.sh`) at v1.7.3, in
ascending order so the thin packages are visible:

| Package | Statements |
| --- | --- |
| `cmd/webmail` | 1.7% |
| `cmd/migrate` | 20.8% |
| `cmd/webmail-rotate-key` | 23.7% |
| `cmd/webmail-migrate-store` | 47.9% |
| `internal/storage/conformance` | 67.0% |
| `internal/store` | 77.6% |
| `internal/storage/migratestore` | 79.1% |
| `internal/managesieve` | 80.8% |
| `internal/compose` | 81.2% |
| `internal/smtp` | 81.3% |
| `internal/config` | 81.9% |
| `internal/storage/sqlite` | 81.9% |
| `webmail` (module root, embedded assets) | 83.3% |
| `migrations` | 83.3% |
| `internal/server` | 83.4% |
| `internal/imap` | 84.1% |
| `internal/cache` | 84.5% |
| `internal/addressbook` | 87.0% |
| `internal/storage` | 87.3% |
| `internal/session` | 88.2% |
| `internal/calendar` | 88.9% |
| `internal/web` | 91.3% |
| `internal/sanitize` | 92.0% |
| `internal/auth` | 92.3% |
| `internal/plugins` | 94.9% |
| `internal/mailparse` | 94.9% |
| `internal/dav` | 95.9% |
| `internal/updates` | 96.0% |
| **module total** | **82.2%** |

The `cmd/*` packages are wiring — flag parsing, config loading, and handing the
result to the libraries that do the work — and are exercised end to end by the
integration suite and by manual runs rather than by unit tests. That is why they
sit low, and why `internal/dav` at 95.9% matters more to this number than
`cmd/webmail` at 1.7% does.

**This table replaced one that was wrong.** Until the v1.0 work it showed a
81.9% module total from the v0.1 test pyramid, and omitted every package added
since — `calendar`, `dav`, `addressbook`, `storage`, `managesieve` and the SQLite
backend. The real total was 78.34%. A coverage floor chosen from that number
would have failed on arrival.

## The v1.7.2 pass: the two SQL backends fell behind

Between v1.0 and v1.7 the filtered list and the cross-folder search grew
implementations on both SQL backends — `ListFiltered`, `CountFiltered`,
`SetFlags`, `Invalidate` and `SearchAll` — and drew their tests only through the
server's *fakes*. The server was verified; the real SQL was not, and the module
total drifted to **79.7%**, just under the floor. The v1.0 table's `cache` 84.1%
and `storage/sqlite` 80.2% were true when those methods did not exist.

The pass closed the gap with tests on the real databases rather than by moving
the floor or the measurement:

| Package | Before | After |
| --- | --- | --- |
| `internal/cache` (Postgres) | 53.6% | 84.5% |
| `internal/storage/sqlite` | 68.8% | 81.9% |
| **module total** | **79.7%** | **80.7%** |

`internal/cache/filtered_search_test.go` and
`internal/storage/sqlite/filtered_search_test.go` pin the quick filter's text OR
(subject or sender), the flag bitmask in both directions, the page/count
agreement, bad-paging guards, the batch flag write (including an uncached UID
and an empty selection), `Invalidate` and its idempotence, `SearchAll`'s
cross-folder order and paging, session deletion, and the SQLite readiness ping.

These tests sit beside the conformance suite on purpose. The suite already
covers the same methods, and more thoroughly, but it runs in
`internal/storage/conformance`: statements executed from another package's tests
are not credited to the package under test by a plain `-coverprofile`, which is
the measurement `scripts/ci.sh` and the floor use. Deleting the in-package tests
would therefore lower the reported number without lowering the risk. The
conformance cases stay the deeper check; these are the ones the gate can see.

### The v1.7.3 pass: handler error branches

`internal/server` was the largest single bucket — 915 uncovered statements, 20%
of the package — and most of that was the failure half of handlers: what a page says when CalDAV, CardDAV or ManageSieve refuses, a route
that is reached without a session, or a confirmation that cannot name its
object. Those are the branches a user actually meets when something is wrong, so
they are worth pinning rather than counting.

The pass added `calendar_errors_internal_test.go`,
`contacts_errors_internal_test.go`, `filters_script_internal_test.go`,
`pool_sent_internal_test.go`, `pool_adapters_internal_test.go`,
`pool_drafts_internal_test.go` and `helpers_internal_test.go`:

- calendar event and delete reads that fail, a malformed `recurrence_id` (which
  must not silently become a series delete), the confirmation that requires an
  event path, and an incomplete visibility post;
- contact delete confirmation and delete failures, a save whose store refuses
  while keeping the typed values, the per-contact email cap, the search's email
  match, the display-name fallback chain, and autocomplete's bound and
  failure-tolerance;
- the `/filters/script` route (previously untested), the delete confirmation's
  missing, unloadable and unknown script, a refused delete, a plain store
  failure versus a Sieve compile error, and the builder's unknown action;
- the pooled-connection adapters: selecting the mailbox only when it differs,
  releasing the lease on every path including borrow, select and fetch failures,
  the download's shared total-bytes cap, the nested folder tree and its
  special-use roles, the attention-folder create running only when the mailbox is
  missing, the quota read, and the draft adapter's marker, read-back, discard and
  per-account lock;
- the sent-copy filer's failure contract (a failed `\Sent` filing still clears
  the draft, both errors joined), the borrow failure, the per-account mutex map,
  and concurrent copies under the race detector. The mutex map is pinned
  deterministically; that `FileSent` still takes that lock is exercised by the
  concurrent test but not proven by it — observing the ordering would need a
  lock hook in production code, which this pass deliberately did not add;
- the pure helpers the templates lean on: size labels, path segments, calendar
  display names, the viewer's timezone fallback.

`internal/server` moved from 80.0% (915 uncovered) to 83.4% (763 uncovered);
the module total from 80.7% to 82.2%. The before-figures were re-measured on
`9ec847f` in a clean worktree, so the delta is reproducible: `git worktree add
/tmp/wt 9ec847f && (cd /tmp/wt && go test ./internal/server -coverprofile=…)`. The connection-pool adapters were the other half. They took a concrete
`*imap.Registry`, so their behaviour — select-on-difference, release on every
path, the shared download cap, the folder tree mapping, the attention-folder
create, the quota read, the draft marker and its per-account lock — could not be
exercised in-package. Each adapter now takes a narrow borrower interface
(`messageBorrower`, `partBorrower`, `folderBorrower`, and the existing
`draftBorrower`), with one production implementation that wraps the registry,
matching the seam `pool_sent` already used. The behaviour of each adapter is now
fully covered, and so are the constructors that wire them and the bridges'
failure path: `pool_bridges_internal_test.go` builds a registry, closes it, and
asserts every `Borrow` and `registryAcquirer.Acquire` returns
`imap.ErrRegistryClosed` unchanged with no lease. That closed-registry trick is
also what covers `cache_search.searchServer`'s checkout failure. What remains is
the bridges' success path, which needs a real pool and waits for the integration
tier rather than a fake.

Still thin, and named rather than hidden: `internal/storage/conformance`
(67.0%, the shared suite's own helper paths), `internal/store` (77.6%),
`internal/storage/migratestore` (79.1%) and `internal/imap` (84.1%). The
ManageSieve client's config defaults, quoted-string scan and response classifier
are now covered (80.8%); what is left there is the live-server lifecycle, which
the dev stack cannot reach. `cache_search.searchServer` is covered only
on its checkout-failure path (the rest needs a live SELECT/SORT), which is noted
rather than hidden.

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
- **Nothing tests that `docs/blueprint.json` regenerates to the committed
  `docs/BLUEPRINT.md`.** The render (`scripts/render-blueprint.py`) is a step a
  human remembers, not a gate, and CI's `paths-ignore` still skips `docs/**`. If
  a render-consistency test is ever added, `docs/**` must come out of
  `.gitea/workflows/ci.yaml`'s `paths-ignore` at the same time, or the test never
  runs on the commit that breaks it.
