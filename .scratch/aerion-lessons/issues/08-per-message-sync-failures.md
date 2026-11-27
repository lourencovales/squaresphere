# 08: Per-message sync failure bookkeeping

**Status:** resolved
**Type:** research
**Blocked by:** (none)

One malformed message can degrade a whole mailbox sync, and our cache has nowhere to
record that it did. Aerion solved this class explicitly and wrote down the bug it closed:
"Fixed sync stalling on an empty-subject message from servers that send a malformed
ENVELOPE" (`CHANGELOG.md`, quoted in `../../aerion-go-verification.md` §M3). The
machinery is three things:

- `internal/sync/header_recovery.go` (+ its test) — a recovery path for a header that
  fails to parse, so the message is stored in a degraded form instead of aborting the
  batch;
- a persistent `body_failed` marker per message (`internal/sync/body_failed_test.go`,
  `internal/message/store_body_failed_test.go`) so a body that cannot be fetched or
  parsed is retried on its own schedule and does not block the folder;
- `ParsedBody.UnsafeContent` (`engine.go:61`) — a flag on the parse result recording that
  the message was non-compliant (charset recovery, `internal/sync/charset.go`), i.e. "here
  is what we did", surfaced rather than swallowed.

Their design document for the same period, `docs/SYNC_REWORK.md`, is a 24-item written
post-mortem of sync reliability work and is the cheapest artifact to borrow — it explains
*why* the code looks like that (`../../aerion-go-verification.md` §M2). Our blueprint's
single-flight coordinator covers concurrency but not durability of failure.

On our side the relevant seams are `internal/imap/sync.go` (562 lines), `internal/cache`,
and `internal/mailparse` (`parse.go`, `charset.go`). Nothing in them records a per-message
outcome today. This is a **research** ticket because the answer may be "our parse path is
total already, so the gap is only the body-fetch half" — prove it before proposing
storage.

## Acceptance

- A written proposal (in this ticket's `## Comments` or a linked note) answering, with
  `file:line` evidence from **our** tree:
  1. what our sync does today when `mailparse` returns an error for one message — abort
     the pass, skip the message, or something else? Which call site decides?
  2. what `internal/mailparse` already makes total versus fatal: `parse.go`,
     `charset.go`, and the existing robustness/corpus tests (`robustness_test.go`,
     `corpus_test.go`, `fuzz_test.go`) are the evidence;
  3. whether a body-fetch or render failure on one message can stall or re-fetch the rest
     of the folder (`internal/imap/sync.go`, `internal/cache`), and under what schedule
     it retries;
  4. what a per-message failure record would have to hold (uid, folder, kind, first-seen,
     attempt count, last error, unsafe-content flag) and where it lives — a cache table, a
     column on the existing envelope row, or nowhere.
- A recommendation in one of three shapes: **no change** (with the proof), **a minimal
  retry/backoff marker** on the existing row, or **a new failure table**, plus the
  smallest test that would pin it (one bad fixture message in a folder of good ones, sync
  completes, the bad one is recorded and later retried).
- If the recommendation is a change, it is written as a follow-up task ticket naming the
  migration (both dialects — `migrations/postgres/` and `migrations/sqlite/`, kept in
  lockstep by `migrations/schema_test.go`), the retry policy and the log level
  (`warn` for "carried on with a bad message", `debug` for the retry, per the policy
  ticket 10 writes).
- No production code is required by this ticket; a research ticket may land only the
  finding and the follow-up ticket.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/imap/sync.go`, `internal/cache/`, `internal/mailparse/parse.go`,
`internal/mailparse/charset.go` (all read), plus this ticket's `## Comments` or a linked
finding.

## Answer

Researched against this working tree (nothing executed against IMAP; the `net/mail`
failure shapes below were verified with a throwaway 12-case probe in `/tmp`, not in the
repo). Headline: **one bad message can permanently stall a folder's sync, and the worst
case is the incremental (patch) path, not the cold one.** The parse path is *nearly*
total, but the one hole that remains sits on a seam that aborts a whole FETCH batch, and
two independent places in `internal/server` swallow the resulting error.

### 1. What sync does today when one message fails to decode: aborts the whole batch

The deciding call site is `internal/imap/sync.go:528-551` — `decodeListMetadata`:

```go
for _, buf := range bufs {
	envelope, err := decodeEnvelope(headerBytes(buf), hasAttachment(buf.BodyStructure))
	if err != nil {
		return nil, fmt.Errorf("imap: decode uid %d: %w", buf.UID, err)   // sync.go:533
	}
```

It returns `nil, err` on the **first** bad message, throwing away the other 49 good
messages in the same collected buffer. Both sync paths call it and both inherit that:
the cold path via `FetchListMetadata` (`sync.go:504`) and the patch path via
`FetchChangedListMetadata` (`incremental.go:108`). There is no per-message skip, no
degraded store, and no log line in `internal/imap` at all — `Syncer` has no logger
(`sync.go:158-165`), so the only signal is the `error` the caller logs.

What `decodeEnvelope` can actually fail on (`internal/imap/envelope.go:84-105`) is much
narrower than aerion's bug, because we do not use go-imap's wire-level ENVELOPE parser:
we fetch `BODY.PEEK[HEADER.FIELDS (...)]` and parse locally with `net/mail`
(`envelope.go:92-95`). Verified shapes:

| header section bytes | `mail.ReadMessage` |
| --- | --- |
| normal, empty subject, no trailing blank line, folded continuation, NUL in value, non-ASCII field name | no error |
| a line with no colon (`garbage line`) | `malformed header line: "garbage line"` |
| a header block whose first line is a continuation (` From: ...`) | `malformed initial line: " indented"` |
| empty header section | never reached: `headerBytes` returns nil → `len(bytes.TrimSpace(raw)) > 0` is false → empty envelope, no error (`envelope.go:85-88`, pinned by `envelope_test.go:63-66`) |

`json.Marshal` on the envelope cannot fail, so those two shapes are the whole failure
surface. That is the honest scope of the gap: *rare, but reachable, and lethal when
reached.*

Note also the asymmetry with the body path: `mailparse.Open` normalizes the raw header
block first (`mailparse/parse.go:159-176`, `ensureHeaderTerminated`), so it survives a
missing blank line; `decodeEnvelope` does not. And `mailparse/corpus_test.go:145-158`
(`TestParseMalformedHeaderBlockReportsError`) pins the leading-continuation block as a
*clean fatal error* for `Parse` — the same class that kills a sync batch here.

### 2. Consequences, per branch

**Patch path (worst, and it is permanent).** `incremental.go:82-89` returns the
`Upsert`/decode error before `s.index.Update(ctx, stateFrom(...))` at `:91`. So
`HIGHESTMODSEQ` is never advanced: the next sync recomputes the same `CHANGEDSINCE`
window (`incremental.go:20-31`, `chooseBranch`), re-fetches the same set, fails on the
same message, forever. That folder then never learns about new mail or flag changes again
— the failure is not just "one message missing", it is **the folder's sync is dead**, and
it costs one full fetch of the pending window per request (`coldSyncTimeout` 60 s bound,
`server/messages.go:27,531`).

**Cold/rebuild path (wipes first, then cannot refill).** `startColdSync` deletes every
cached row before it fetches anything (`sync.go:271-278`, `DeleteMailbox`), then marks the
mailbox `syncing` (`sync.go:291-294`). So a bad message on page 1 of a rebuild leaves the
folder with **zero rows and `syncing = true`**, and `singleFlight.do` deletes the key on
begin error (`server/syncflight.go:71-77`), so the next request starts a *fresh* wipe +
fail. The user sees either "This folder could not be loaded."
(`server/messages.go:534-539`) or, worse, a folder that renders a partial cache with a
progress signal forever.

**Background fill dies silently.** `CachedMessageStore.fillColdSync`
(`server/cache_messages.go:208-222`) is:

```go
if _, done, err := s.syncer.FillColdSync(bg, lease, cs); err != nil || done {
	return        // no log, no record
}
```

A bad message on an older page therefore stops the fill with **no log line anywhere** and
leaves the mailbox `syncing`; the folder stays truncated at whatever page succeeded until
someone visits it again, and each visit repeats the whole page fetch up to the bad UID.

**Whole-page loss.** Even when the message is on a later page, up to 49 good rows in that
page are discarded with it — the batch write (`UpsertBatch`, `sync.go:345`) is never
reached because the decode loop returns first.

**Retry schedule: none.** Nothing is remembered. "Retry" is "whatever HTTP request
touches the folder next", at full page cost, with no attempt counter, no backoff, no
`warn` line, and no way for an operator to see that a mailbox is stuck.

### 3. The body half: already safe, but silently lossy

- `mailparse` is total for everything *inside* a message: per-part failures are collected
  in `Message.Errors` (`mailparse/walk.go:98,114,126`, `parse.go:81-83`,
  `model.go:45-47,98-114`) instead of aborting; the charset chain is total-by-construction
  (`mailparse/charset.go:19-30` and the `chainCharsetReader` comment at `:72-75`: "never
  returns an error"); `robustness_test.go`, `corpus_test.go`, `fuzz_test.go` pin it.
- Fatal only at the message boundary: `mailparse.Parse` (`parse.go:28-31`) and
  `mailparse.Open` → `headerFromRaw` (`parse.go:159-170`) return an error when the whole
  header block is unparseable.
- That error cannot stall a folder: it is per-open, on the request's own lease
  (`imap/open.go:96-99` → `server/message.go:392-400`, logged at `error`, view falls back
  to "This message could not be loaded."). Retried on every open, unbounded and
  unrecorded.
- We already have a partial answer to aerion's `UnsafeContent`: `Message.Errors` is
  rendered into the page as `view.ParseErrors` (`server/message.go:494-496`). It is not
  persisted, and it never reaches the *list*.

**So: the gap is in the header/sync half, not the body half.** That answers the ticket's
own hypothesis in the negative — "our parse path is total already" is true for bodies and
false for list metadata.

### 4. Comparison with aerion, precisely

Aerion's three mechanisms solve three different problems, and only two of them apply to
us:

| aerion | what it buys | do we need it |
| --- | --- | --- |
| `internal/sync/header_recovery.go:19-38` — re-fetch the same UIDs *without* ENVELOPE and parse raw bytes locally when the wire parser trips | a server-side malformation cannot kill the batch | **partially**: our decode is already local (`envelope.go:92`), so we need the *degraded store*, not the re-fetch |
| `messages.body_failed` (`internal/message/model.go:52`, `store.go:1985-2007`, and the `AND body_failed = 0` filters at `store.go:916-1028`) — a durable per-message marker that excludes the message from future body-fetch queries | the bad message stops being retried and stops blocking the queue | **yes**, in the cheaper form of a state on the row we already have |
| `ParsedBody.UnsafeContent` — "here is what we did", surfaced | operator/user sees degradation | **partially already**: `view.ParseErrors` exists for bodies; nothing exists for list metadata |

Their bug (`CHANGELOG.md`: sync stalling on an empty-subject message from a server sending
a malformed ENVELOPE) is fixed on the wire; ours would be fixed one layer up, in the
decode loop and the write-through.

## Proposed follow-up

**Recommendation: fix totality first, and record it on the existing `envelope_cache` row —
not a new table.** Three reasons a stub row beats a `sync_failure` table:

1. `envelope_cache` is already keyed exactly the way the failure needs to be
   (`user_id, mailbox, uidvalidity, uid`, `migrations/postgres/0001_init.sql:50-61`).
2. A skipped message would make a *complete* folder look short: `ListMessages` reports
   `page.Cached = int(state.Exists)` for a non-syncing folder
   (`server/cache_messages.go:124-126`), so a separate failure table leaves the count and
   the row set permanently disagreeing. Storing the row (degraded, empty envelope) keeps
   the mailbox a faithful mirror of the server.
3. Both read paths already tolerate an envelope document with no fields
   (`envelope.go:85-88`, `server/cache_messages.go:311-316`), so an empty envelope renders
   as a blank-subject row instead of an error.

### Seams, in the order they must change

1. **`internal/imap/envelope.go` — make the decode total.** `decodeEnvelope` keeps its
   signature and gains a salvage step: on `mail.ReadMessage` error, drop the header lines
   that fail to parse and re-parse the rest (or fall back to an empty envelope) and report
   the fact, e.g.
   `func decodeEnvelope(raw []byte, hasAttachment bool) (doc []byte, decodeErr string)`.
   A `decodeErr != ""` is *not* a Go error — it is recorded. Reuse
   `mailparse`'s `ensureHeaderTerminated` idea (move the salvage helper next to it so
   there is one implementation; `internal/imap` must not grow a second header parser).
2. **`internal/imap/sync.go` — never lose the batch.** `FetchedMessage` gains
   `DecodeErr string`; `decodeListMetadata` (`sync.go:528-551`) stops returning an error
   for a per-message cause (only wire/`Collect` failures at `sync.go:493-497` and
   `incremental.go:101-105` remain fatal, correctly). `EnvelopeRecord` (`sync.go:41-51`)
   gains `DecodeState`, `DecodeErr`, `DecodeAttempts`.
3. **`internal/cache/envelopes.go` + `internal/storage/sqlite/cache.go` — persist it.**
   `cache.Envelope` gains the three fields; both `Upsert`/`UpsertBatch` variants add the
   columns to the INSERT **and to the `DO UPDATE SET` list** (otherwise a later sync
   would clear the marker — the `snippet` column survives upserts the same way, see
   `internal/storage/sqlite/cache.go:89-99`); both read projections
   (`internal/cache/envelopes.go:158`, `internal/storage/sqlite/cache.go:85`) add them to
   the scan order.
4. **`internal/server/cache_messages.go` — surface, don't swallow.** `envelopeWriter`
   passes the fields through; `fillColdSync` (`:208-222`) logs its failure instead of
   returning silently; `MailMessage` gains an `Unreadable` flag so the list can mark the
   row rather than pretending the subject is empty.
5. **`internal/imap.NewSyncer` takes a `*slog.Logger`** (the same shape `NewMover`
   already has — `server/cache_messages.go:449` passes `slog.Default()`), so `warn` for
   "carried on with a bad message" and `debug` for a repeat attempt can be emitted at the
   seam that knows about them, per ticket **10**'s policy. Bump the single production
   call site `server/cache_messages.go:85`.

### Migration (both dialects, lockstep)

New files, one number apart because the SQLite set carries a SQLite-only FTS migration at
`migrations/sqlite/0008_envelope_fts.sql` (see the note in
`migrations/sqlite/0010_snippet.sql:1-9`):

- `migrations/postgres/0010_envelope_decode_state.sql`
- `migrations/sqlite/0011_envelope_decode_state.sql`

```sql
ALTER TABLE envelope_cache ADD COLUMN decode_state smallint NOT NULL DEFAULT 0;   -- 0 ok, 1 degraded
ALTER TABLE envelope_cache ADD COLUMN decode_error text NOT NULL DEFAULT '';
ALTER TABLE envelope_cache ADD COLUMN decode_attempts integer NOT NULL DEFAULT 0;
ALTER TABLE envelope_cache ADD COLUMN decode_last_attempt timestamptz;           -- NULL until a failure
```

SQLite dialect: `INTEGER NOT NULL DEFAULT 0`, `TEXT NOT NULL DEFAULT ''`,
`INTEGER` (unixepoch, NULL) — matching `migrations/sqlite/0004_message_render.sql:21`
(`updated_at INTEGER NOT NULL DEFAULT (unixepoch())`) and `nullableUnix` in
`internal/storage/sqlite/cache.go`. All additive with defaults, so no data step and no
backfill; `migrations/schema_test.go` keeps the two sets honest. Do **not** use
`0008`-style dialect-only additions here — this one is shared.

### Retry policy (deliberately none beyond what sync already does)

- The decode is retried whenever the folder's own sync re-fetches that row — a `patch`
  that includes it, or a `rebuild`. There is no new scheduler, no `retry_after` column,
  no background queue: the row's own `decode_attempts`/`decode_last_attempt` make a
  permanently-degraded message visible without adding a second clock.
- `patch` must advance `HIGHESTMODSEQ` even when a row was degraded (step 2 makes that
  automatic, since nothing returns an error).
- Logging: `warn` once per message when `decode_attempts` goes 0→1 ("carried on with a
  bad message", with `user`, `folder`, `uid`, `error`); `debug` on every later attempt.
  The background-fill failure in `fillColdSync` becomes `error` with `folder` and the
  error text (it is a broken pass, not a carried-on message).
- A degraded row is *not* excluded from future fetches (unlike aerion's
  `body_failed = 0` filters): the bytes are deterministic, so re-decoding is free, and
  excluding it would make a later server-side fix invisible.

### Acceptance criteria for the follow-up task ticket

1. Two unit tests in `internal/imap` for `decodeEnvelope` with the exact fixtures pinned
   above (`garbage line` with no colon; leading-continuation block): both return a
   non-empty document, a non-empty `decodeErr`, and no error.
2. A sync test with a fake `MailboxConn` (the existing fake in
   `internal/imap/sync_test.go:33` shape) whose page of N messages contains one
   `DecodeErr != ""`: `writeNextPage` writes **all N** rows and returns nil; the bad row
   carries `DecodeState=1`, `DecodeAttempts=1`, and the error text. The mirror test for
   `patch` (`incremental.go`) additionally proves `index.Update` is called, so
   `HIGHESTMODSEQ` advances past a bad message.
3. A conformance case in `internal/storage/conformance/conformance.go` (alongside
   `caseEnvelopeUpsertIsIdempotent`, `:94-100`) that round-trips the three columns
   through both `internal/cache` (Postgres, `postgres_test.go`) and
   `internal/storage/sqlite` (`sqlite_test.go`), and proves a plain `Upsert` of the same
   key **keeps** a previously recorded `decode_state`/`decode_error` unless the new
   record sets them.
4. `migrations/schema_test.go` passes with the two new migration files (same columns,
   same nullability, same defaults modulo dialect).
5. A `fillColdSync` test proving a failing `FillColdSync` is logged at `error` and leaves
   the mailbox marked syncing (the existing seam is already injectable:
   `folderSyncer` in `server/cache_messages.go:56-62`).
6. `go build ./... && go vet ./... && go test ./...` pass.

### Explicitly out of scope

- A persisted marker for *body open* failures. They cannot stall a folder (they are
  request-scoped), are already logged at `error` (`server/message.go:392-400`), and are
  already surfaced per part (`view.ParseErrors`, `server/message.go:494-496`). Add a
  record only when a real ticket needs "this message has never been readable" in the UI.
- The lock-splitting / body-gate half of aerion's sync rework (`report.md` §G4) — still a
  blueprint amendment, not this ticket.
- Any TNEF or charset work (`report.md` §G12, §G13).

### Residual unknowns

- Whether any real server omits the blank line terminating `BODY[HEADER.FIELDS]` in a way
  that produces a colon-less line. `net/mail` tolerated the missing blank line in my probe,
  so the practical trigger is a *server-side header synthesis* bug (the Mailfence class in
  aerion's `CHANGELOG.md`), which we cannot reproduce against a live server from this VM.
- Whether `Collect()` on go-imap v2 beta.8 can itself drop a single message from a batch
  instead of failing the whole command; if it can, the batch is already short and the
  decode loop never sees the message. Not investigated — worth one question when the
  follow-up is implemented.
