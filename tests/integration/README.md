# Integration tests

These tests run against the real dev stack — the provided IMAP/SMTP server and
the local Postgres cluster — not mocks. They are what proves the webmail works
end to end: auth, the pool, IDLE delivery, sync, search, send, attachment
download and sanitization.

> Hermetic CI coverage lives in `tests/faketier` instead: an in-process
> `imapmemserver` + `go-smtp` tier that `go test ./...` runs with no external
> services. The fake tier covers the flows hosted CI can run; this suite stays
> the pre-release gate, including the three paths the fakes cannot serve
> (CONDSTORE `CHANGEDSINCE`, QUOTA and true `LIST (SPECIAL-USE)` discovery). See
> `tests/faketier/README.md` for the covered/uncovered split.

## What they need

- The shared dev environment file `/home/claude/webmail-dev/dev.env`
  (chmod 600, never committed). It holds `WEBMAIL_IMAP_*`, `WEBMAIL_SMTP_*`,
  `WEBMAIL_TEST{1,2,3}_*` and `WEBMAIL_POSTGRES_DSN`.
- The provided mail server (`mail.assilvestrar.club`, IMAP 993 / SMTP 587).
- The local Postgres cluster. Start it with:

  ```sh
  pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start
  ```

When `dev.env` (or the DSN) is absent, every test skips cleanly, so a plain
`go test ./...` stays green on a machine without those services.

## How to run

One command, with the environment sourced:

```sh
set -a; . /home/claude/webmail-dev/dev.env; set +a
go test ./tests/integration/ -count=1
```

`-count=1` disables the test cache so the suite actually re-runs. To run the
whole CI gate (gofmt + build + vet + `-race` unit tests + this suite):

```sh
./scripts/ci.sh
```

## Lanes

The server provisions three accounts (`test1`, `test2`, `test3`). A test takes
one **lane** so its APPEND/DELETE/IDLE traffic cannot disturb a sibling:

| Lane | Account | Owned by |
| --- | --- | --- |
| 1 | `test1` | fixture corpus seed/reset (in the suite's `FixtureCorpus` folder), folder discovery, quota |
| 2 | `test2` | cold sync, incremental sync, expunge, IDLE |
| 3 | `test3` | open/parse, attachments, search, send, compose, reply, sanitizer |

`accountFor(t, laneN)` (`harness_test.go`) is the single lane resolver; tests
that need scratch state create a named mailbox with `scratchMailbox`, whose
cleanup runs over its own connection so it survives a test that lost its client.

Lane 1's fixture corpus does **not** live in INBOX. INBOX of `test1` holds the
capture fixture the screenshots are taken against, so
`TestFixtureCorpusSeedAndReset` passes its own folder (`fixturesFolder` in
`fixtures_test.go`) to `scripts/seed-mail.sh` and `scripts/reset-mail.sh` and
removes it at cleanup; `TestFixtureCorpusResetLeavesInboxCorpus` is the
regression test that a reset of that folder leaves INBOX's 50 corpus messages
alone. Both scripts take the mailbox as an optional second argument, defaulting
to INBOX so the human workflow (`scripts/seed-mail.sh test1`) is unchanged;
they create a missing mailbox and fail rather than fall back to INBOX if the
server refuses.

## Flow coverage

| Flow | Test |
| --- | --- |
| auth round-trip | `TestLoginLogoutFlow`, `TestLoginWrongPasswordIsGenericAndCountsFailure` |
| pool reuse | `TestPoolReusesConnectionAgainstServer`, `TestRegistryReusesConnectionAcrossRequests` |
| IDLE event | `TestIdleWatcherPublishesNewMail` |
| cold/warm list | `TestInitialSyncPaginates` (cold), `TestSearchWarmCacheAndFallback` (warm) |
| search | `TestSearchWarmCacheAndFallback` |
| send round-trip | `TestSendRoundTrip` |
| attachment download | `TestDownloadRealAttachment` |
| sanitizer probes | `TestSanitizeProbesThroughFetch`, `TestSanitizeRemoteImageBlocked` |

## Wall clock and flakes

The full suite runs in roughly 40–60 s against the live server (dominated by
`TestFixtureCorpusSeedAndReset` and `TestInitialSyncPaginates`), or ~2 min under
`ci.sh` because the `-race` gate re-runs everything. There are no `t.Parallel`
tests; the only ordering dependency is that each test cleans up its own scratch
mailbox, which the shared cleanup and per-test unique mailbox names guarantee.
If a test does flake, capture `-run <Test> -count=10 -v` output and check for a
mailbox left behind by an earlier failed run.
