# Hermetic fake tier

`go test ./...` runs this package with no external services: it starts an
in-process IMAP server and an in-process SMTP submission server, both on
loopback TLS, and drives the webmail's real client code paths against them. It
is the CI replacement for the parts of `tests/integration` that hosted CI cannot
run — the `linux-amd64` runner is Host mode with no Docker, so `services:` is
unavailable and `tests/integration` skips when the dev env file is absent.

This package is deliberately separate from `tests/integration`: it never reads
`$WEBMAIL_DEV_ENV`, so it always runs, even on a machine with no
dev stack.

## Harness

| File | What it is |
| --- | --- |
| `fakeimap_test.go` | `startFakeIMAP`: a `go-imap/v2` `imapserver` + `imapmemserver` over implicit TLS, advertising `IMAP4rev1`, `UIDPLUS`, `IDLE` and `MOVE`, with the standard mailboxes seeded. `startFakeIMAPWithCaps` takes the advertised set, so a test can drop an extension. |
| `fakesmtp_test.go` | `startFakeSMTP`: an `emersion/go-smtp` in-memory backend with STARTTLS and AUTH (PLAIN, LOGIN), recording every accepted transaction. |
| `fakecaldav_test.go` | `startFakeCalDAV`: an in-memory `gocaldav.Backend` served by go-webdav's own CalDAV handler over loopback HTTP. |
| `fakeenv_test.go` | Per-test self-signed TLS, and the in-memory `EnvelopeWriter` / `IndexStore` / `EnvelopeDeleter` / `MailboxInvalidator` seams that stand in for the Postgres repositories. |

Tests dial `internal/imap` with `fake.config()`, exactly as they would a real
server, so the wrapper, pool, registry, watcher, syncer, deleter, searcher,
drafts/Sent append and part download all execute their production paths. The
SMTP test points `internal/smtp` at `startFakeSMTP` and inspects the recorded
envelope and DATA.

## Covered here (runs in CI)

| Flow | Fake-tier test |
| --- | --- |
| auth round-trip, rejected password | `TestAuthLoginLogout`, `TestAuthWrongPasswordIsErrAuth` |
| pool reuse, concurrent cap, registry reuse | `TestPoolReusesConnection`, `TestPoolCapsConcurrentConnections`, `TestRegistryReusesPoolAcrossAcquires` |
| IDLE delivery through the update bus | `TestIdleWatcherPublishesNewMail` |
| cold initial sync (multi-page, newest-first) | `TestInitialSyncPaginates` |
| deletes via UID EXPUNGE (UIDPLUS) | `TestDeleteExpungesAndDropsCacheRow` |
| moves via UID MOVE (RFC 6851), and the refusal without it | `TestMoveOneMessageLeavesTheSourceAndReachesTheDestination`, `TestMoveSetMovesEverySelectedMessageInOneCommand`, `TestMoveWithoutCapabilityIsRefused` |
| the batch-move endpoint over HTTP, with the SQLite cache behind it | `TestBulkMoveEndpointMovesTheSetAndRefreshesBothCaches`, `TestBulkMoveEndpointRefusesAFolderOutsideTheTree` |
| search by subject / from / flag / body | `TestSearchMessages` |
| drafts replace+delete, Sent append | `TestReplaceDraftReplacesAndDeletes`, `TestReplaceDraftAppendsOne`, `TestAppendSent` |
| open + attachment/inline part download | `TestOpenAndDownloadParts` |
| HTML sanitization through the fetch path | `TestSanitizeProbesThroughFetch` |
| SMTP submission over STARTTLS + AUTH | `TestSendSubmissionRoundTrip`, `TestSendWrongPasswordIsErrAuth` |
| calendar discover/create/query/get/put/delete | `TestCalendarClientRoundTrip` |

## Not covered here — stays in the real-stack pre-release suite

The fake cannot serve these, so `tests/integration` (against the provided mail
server) remains the gate for them:

- **CONDSTORE `CHANGEDSINCE`** — `imapmemserver` does not implement CONDSTORE, so
  the incremental-sync patch ladder (`BranchValid` / `BranchPatch`) cannot be
  faked; a reopen against the fake always rebuilds. Covered by
  `tests/integration/incsync_test.go` and `sync_modseq_test.go`.
- **QUOTA** — absent from `imapserver` entirely, and no longer read by the
  product ([ADR-0029](../../docs/adr/0029-quota-and-managesieve-are-not-in-the-2.0-surface.md)),
  so there is nothing left to cover.
- **true `LIST (SPECIAL-USE)` discovery** — `imapmemserver` discards
  `CreateOptions.SpecialUse`, so the fake has no tagged mailboxes and the client
  falls back to name heuristics. The fake deliberately omits the SPECIAL-USE
  capability; real attribute discovery is covered by
  `tests/integration/folders_test.go`.
- **HTTP + Postgres end-to-end** — Postgres-backed login/session, compose and
  calendar flows are not in this tier; they stay in the real-stack suite. The
  batch-move endpoint above is the one HTTP flow that runs here, behind the
  embedded SQLite backend, so the handler, the store and the client are all the
  production ones while the database needs no server.
