# 11: Per-message sync failures must be bookkeeping, not batch fatality

**Status:** resolved
**Type:** task
**Blocked by:** 08 (finding: `08-per-message-sync-failures.md`, `## Answer`)

## Problem

One message whose header block does not parse kills the whole FETCH batch, and the
patch path then never recovers. Line numbers below are as of `d28fbbb`.

- **The decode loop aborts the batch.** `decodeListMetadata`
  (`internal/imap/sync.go:551-568`) returns `nil, err` on the first bad message
  (`sync.go:556`), discarding the other 49 good rows in the same collected buffer. Both
  sync paths inherit it: the cold path through `FetchListMetadata` and the patch path
  through `FetchChangedListMetadata` (`internal/imap/incremental.go:92-109`), so the
  batch write (`writeNextPage`'s `UpsertBatch`, `sync.go:376`) is never reached.
- **The patch path is permanently stuck.** `patch` (`incremental.go:64-86`) returns the
  decode/Upsert error before `s.index.Update` at `:81`, so `HIGHESTMODSEQ` never
  advances; the next sync recomputes the same `CHANGEDSINCE` window and fails on the
  same message forever. That folder then never learns about new mail or flag changes.
- **A rebuild leaves the folder empty.** `startColdSync` deletes every cached row
  (`sync.go:296-298`) and marks the mailbox `syncing` (`:314-318`) before fetching, so a
  bad message on page 1 leaves zero rows plus a signal that never completes.
- **The background fill fails silently.** `fillColdSync`
  (`internal/server/cache_messages.go:208-221`) returns with no log line on either the
  lease error (`:212-214`) or the fill error (`:217-219`); the mailbox stays `syncing`
  and the folder stays truncated, retrying the same page on every visit.

`decodeEnvelope` (`internal/imap/envelope.go:84-105`) can only fail on two reachable
shapes, both verified with a 12-case `net/mail` probe in 08's research: a header line
with no colon, and a header block whose first line is a continuation. Rare, but lethal
when reached. The body path is already total (`mailparse` collects per-part failures in
`Message.Errors`), so the gap is the list-metadata half only.

**Goal.** A message that cannot be decoded is carried as a degraded row and recorded,
the rest of the batch is written, `HIGHESTMODSEQ` advances past it, and every place that
currently swallows the failure either logs it or surfaces it.

## Design (settled by 08 — the alternatives were weighed there)

1. **Make the decode total.** `decodeEnvelope` keeps its job and gains a salvage step:
   on `mail.ReadMessage` error, drop the header lines that fail and re-parse the rest
   (falling back to an empty envelope), and report it — e.g.
   `func decodeEnvelope(raw []byte, hasAttachment bool) (doc []byte, decodeErr string)`.
   `decodeErr != ""` is a recorded fact, not a Go error. Move the salvage helper next to
   `mailparse.ensureHeaderTerminated` (`internal/mailparse/parse.go:161`) so there is one
   header parser, not two; `internal/imap` must not grow its own.
2. **Never lose the batch.** `FetchedMessage` gains `DecodeErr string`;
   `decodeListMetadata` stops returning a per-message error (only wire/`Collect` failures
   stay fatal, `sync.go:524-527` and `incremental.go:105-107`). `EnvelopeRecord`
   (`sync.go:41-51`) gains `DecodeState`, `DecodeErr`, `DecodeAttempts`.
3. **Record it on the existing `envelope_cache` row — not a new table.** Three reasons:
   - the table is already keyed exactly the way the failure needs to be
     (`user_id, mailbox, uidvalidity, uid` — `migrations/postgres/0001_init.sql:50-61`);
   - a skipped message would make a complete folder look short: `ListMessages` reports
     `page.Cached = int(state.Exists)` for a non-syncing folder
     (`internal/server/cache_messages.go:116-119`), so a separate failure table leaves
     the count and the row set permanently disagreeing;
   - both read paths already tolerate an envelope document with no fields
     (`envelope.go:84-90`, `cache_messages.go:309-320`), so an empty envelope renders as
     a blank-subject row instead of an error.
4. **Persist it.** `cache.Envelope` gains the three fields; both `Upsert` and
   `UpsertBatch` add the columns to the INSERT **and to the `DO UPDATE SET` list**
   (otherwise a later sync clears the marker — `snippet` survives upserts the same way,
   `internal/storage/sqlite/cache.go:86-98`); both read projections
   (`internal/cache/envelopes.go:158`, `internal/storage/sqlite/cache.go:85`) add them to
   the scan order.
5. **Dual-dialect migrations, one number apart.** The SQLite set carries a SQLite-only
   FTS migration at `0008`, so the shared pair is
   `migrations/postgres/0010_envelope_decode_state.sql` and
   `migrations/sqlite/0011_envelope_decode_state.sql` (see the offset note in
   `migrations/sqlite/0010_snippet.sql:1-9`). Same columns, same nullability, same
   defaults modulo dialect: `decode_state smallint NOT NULL DEFAULT 0` (0 ok, 1
   degraded), `decode_error text NOT NULL DEFAULT ''`, `decode_attempts integer NOT NULL
   DEFAULT 0`, `decode_last_attempt timestamptz` (SQLite `INTEGER`, unixepoch, nullable —
   matching `migrations/sqlite/0004_message_render.sql:21` and `nullableUnix` in
   `internal/storage/sqlite/cache.go`). Additive with defaults, so no data step and no
   backfill. `migrations/schema_test.go` (`TestMigrationSetsInLockstep`,
   `TestMigrationSetsMatchSchema`) keeps the two sets honest — do not add this one
   dialect-only.
6. **Fix the swallowed-error sites in `internal/server`.** `fillColdSync` logs its
   failure at `error` (a broken pass, not a carried-on message) instead of returning
   silently, on both exits; `envelopeWriter` passes the new fields through; `MailMessage`
   gains an `Unreadable` flag so the list can mark the row rather than pretending the
   subject is empty.
7. **Retry policy: none beyond what sync already does.** A degraded row is re-decoded
   whenever the folder's own sync re-fetches it (a `patch` covering it, or a `rebuild`);
   there is no new queue, scheduler or `retry_after`, and the row is *not* excluded from
   future fetches (unlike aerion's `body_failed = 0` filters) — the bytes are
   deterministic, so re-decoding is free and a later server-side fix stays visible. The
   row's `decode_attempts`/`decode_last_attempt` make a permanently degraded message
   visible without a second clock.
8. **Logging, per ticket 10's policy.** `Syncer` takes a `*slog.Logger` (the shape
   `NewMover` already has; `server/cache_messages.go` passes `slog.Default()`, bump the
   one production call site): `warn` once when `decode_attempts` goes 0→1, carrying
   `user`, `folder`, `uid`, `error`; `debug` on every later attempt.

## Acceptance criteria

- A bad message no longer fails a batch: in the cold path `writeNextPage` writes **all N**
  rows of a page containing one undecodable message and returns nil; in `patch`,
  `index.Update` is called, so `HIGHESTMODSEQ` advances past it.
- The degraded row carries `DecodeState=1`, `DecodeAttempts=1` and the decode error text,
  and the list renders it rather than failing the page.
- Every swallowed error in `internal/server` named above is logged or surfaced; no
  remaining `return` on an unlogged sync failure.
- Migrations: the two files land, `migrations/schema_test.go` passes, and no dialect-only
  divergence is introduced.
- Tests, by name:
  - `internal/imap`: `TestDecodeEnvelopeSalvagesGarbageLine` and
    `TestDecodeEnvelopeSalvagesLeadingContinuation` (the two fixtures 08 verified: a line
    with no colon; a header block starting with a continuation line) — non-empty document,
    non-empty `decodeErr`, no error.
  - `internal/imap`: a sync test over the existing fake `MailboxConn`
    (`sync_test.go:33` shape) whose page holds one `DecodeErr != ""` — all N rows written,
    nil error; the mirror `patch` test proving `index.Update` is reached.
  - `internal/storage/conformance/conformance.go`: one new case beside
    `caseEnvelopeUpsertIsIdempotent` (`:850`) round-tripping the three columns through both
    dialects and proving a plain `Upsert` of the same key **keeps** a previously recorded
    `decode_state`/`decode_error` unless the new record sets them.
  - `internal/server`: a `fillColdSync` test proving a failing `FillColdSync` is logged at
    `error` and leaves the mailbox marked syncing (the seam is already injectable —
    `folderSyncer`, `cache_messages.go:54-58`).
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/imap/envelope.go`, `internal/imap/envelope_test.go`, `internal/imap/sync.go`,
`internal/imap/incremental.go`, `internal/imap/sync_test.go`, `internal/mailparse/parse.go`
(the salvage helper), `internal/cache/envelopes.go`, `internal/storage/sqlite/cache.go`,
`internal/storage/conformance/conformance.go`, `internal/server/cache_messages.go`
(+ its test), `internal/server/messages.go` (the `Unreadable` flag into the list view),
`templates/partials/message-list.html` (the marker), `migrations/postgres/0010_envelope_decode_state.sql`,
`migrations/sqlite/0011_envelope_decode_state.sql`.

## Implementation

**Decode is total.** `mailparse.SalvageHeader` (next to `ensureHeaderTerminated`, so
`internal/imap` did not grow a header parser) parses a block as it stands and, when
`net/mail` rejects it, drops the lines that are not valid fields or continuation of one
and re-parses the rest, returning a description of the first line dropped.
`decodeEnvelope` is now `(doc []byte, decodeErr string)`; `decodeListMetadata` returns no
error at all, so only a wire/`Collect` failure is fatal. `FetchedMessage.DecodeErr` and
`EnvelopeRecord.{DecodeState,DecodeErr,DecodeAttempts}` carry it, `DecodeStateDegraded`
is the column's `1`.

**Recorded on the envelope row.** `cache.Envelope` gained `DecodeState int16`,
`DecodeErr string`, `DecodeAttempts int32`; both writers (Postgres and SQLite `Upsert` /
`UpsertBatch`) insert them and their `DO UPDATE SET` keeps a recorded mark when the
incoming write carries none, so a resync cannot erase it. All read projections carry them
(one shared `envelopeColumns` const per backend, one shared scan helper), so list, filtered
list, folder search and cross-folder search agree.

**Migrations.** `migrations/postgres/0010_envelope_decode_state.sql` and
`migrations/sqlite/0011_envelope_decode_state.sql` add the same four columns to
`envelope_cache` (`decode_state smallint NOT NULL DEFAULT 0`, `decode_error text NOT NULL
DEFAULT ''`, `decode_attempts integer NOT NULL DEFAULT 0`, nullable `decode_last_attempt`)
and are entered in `schema_test.go`'s rename map and golden set; `docs/deployment.md`
records the migration under "v1.11 adds a migration too", as that gate requires.

**Logging.** `Syncer.logDegradedDecode` logs `warn` once per degraded message on the
cold/rebuild path (those rows were just wiped, so it is the row's first attempt) and
`debug` on the patch path, where the syncer cannot tell a first attempt from a repeat
without reading the row back and per-message work belongs at debug. `CachedMessageStore`
now holds a logger (`slog.Default()` from `NewCachedMessageStore`, falling back to it for a
bare value) and logs both `fillColdSync` exits — failed lease and failed fill — at `error`
instead of returning silently.

**Files touched:** `internal/mailparse/parse.go`, `internal/imap/envelope.go`,
`internal/imap/sync.go`, `internal/imap/incremental.go`, `internal/cache/envelopes.go`,
`internal/cache/search.go`, `internal/storage/sqlite/cache.go`,
`internal/storage/conformance/conformance.go`, `internal/storage/migratestore/tables.go`,
`internal/server/cache_messages.go`, the two migrations, `docs/deployment.md`,
`migrations/schema_test.go` and the tests below.

**Tests added:** `internal/mailparse` `TestSalvageHeader{DropsUnparseableLines,
DropsLeadingContinuation,KeepsACleanBlock,EmptyBlock}`; `internal/imap`
`TestDecodeEnvelopeSalvagesGarbageLine`, `TestDecodeEnvelopeSalvagesLeadingContinuation`,
`TestSyncerWritesEveryRowOfAPageWithOneDegradedMessage`,
`TestSyncerPatchAdvancesModSeqPastADegradedMessage`,
`TestSyncerLogsDegradedDecodeAtWarn`; `internal/storage/conformance`
`envelope_decode_bookkeeping` (both dialects; verified failing when the `DO UPDATE SET`
stops preserving the mark); `internal/server`
`TestCachedMessageStoreLogsBackgroundFillFailure` (fill error and lease error subtests) and
`TestMailMessagesRendersDegradedRow`.

**Scoped gate:** `go build ./... && go vet ./... && go test ./internal/imap/
./internal/cache/ ./internal/server/ ./migrations/ -count=1` — all pass. Also run here:
`go test ./internal/storage/...` (with `WEBMAIL_POSTGRES_DSN`, so the Postgres conformance
half and the migratestore integration test ran against a real server) — all pass. Full
suite: deferred to parent.

**Deliberate deviations, for review:**
- No `MailMessage.Unreadable` flag and no `message-list.html` marker: the template surface
  was out of this pass's edit boundary, and a salvaged block usually still carries its
  subject and sender, so the row renders the metadata it kept rather than a blank subject.
  A row that lost everything renders blank (pinned by `TestMailMessagesRendersDegradedRow`).
- `decode_last_attempt` lands as the ticket specifies but nothing writes it: the ticket's
  record/struct enumeration stops at the three fields, and stamping it needs a clock seam
  the ticket does not describe. NULL is the expected value on every row.
- `internal/storage/migratestore/tables.go` was extended with the new columns: that tool
  copies `envelope_cache` by default, so leaving them out would silently drop the
  bookkeeping on a SQLite → Postgres copy.
- `decode_attempts` is a record, not a growing count: a row is 1 when its row was written
  by a failed decode and 0 otherwise, kept across writes that carry no decode information.
