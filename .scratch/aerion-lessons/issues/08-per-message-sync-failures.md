# 08: Per-message sync failure bookkeeping

**Status:** open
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
