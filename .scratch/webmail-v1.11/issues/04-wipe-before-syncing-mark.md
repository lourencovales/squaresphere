# 04: The wipe is committed before the "syncing" mark

**Status:** resolved
**Type:** task
**Lane:** A + D — audit lane 1 (imap-sync) finding 3 and lane 4 (storage-lean)
finding 1.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 4 (must fix)
**Blocked by:** (none)

## Brief

`startColdSync` runs, in this order (`internal/imap/sync.go:308-338`):
`DeleteMailbox` (312) → `ListUIDs` (315) → `index.Update(…, syncing=true)` (331-334)
→ first page. Between the delete and the mark, the index still describes a
complete folder — unchanged UIDVALIDITY, previous `exists_count`,
`syncing = false` — over zero rows. A failure in that window (a cancelled
request, a dropped connection during `UID SEARCH ALL`) persists that state, and
the next open reads it through `chooseBranch`; `ListMessages` then reports
`Cached = state.Exists` over an empty list
(`internal/server/cache_messages.go:106-122`).

**What is a hypothesis:** that the state is *permanently* blank and
never repairs itself. Nobody has reproduced that; the report's own evidence for
it is code reading. The flash of an empty folder during a rebuild is likewise
reported, not measured. Neither is claimed as fact in this ticket, and neither
is "fixed" as a symptom — the fix is the ordering and the mark, and the
acceptance is what the code does in a failure, not what a browser shows.

Both lane 1 and lane 4 reported this; the two cases differ only in which window
they care about (a reader during the gap; a crashed writer after it).

## Reproduce first

`TestStartColdSyncMarksSyncingBeforeWiping` in `internal/imap/sync_test.go`: a
fake index that records every call in order, and a fake connection whose
`ListUIDs` fails. Assert the recorded call order and the index state afterwards.
At HEAD the order is `DeleteMailbox` then `Update`, and after the failure the
index says `syncing = false`. One extra case with a `ListUIDs` that succeeds
asserts the same order holds on the happy path.

## Acceptance

- Reproduce before fixing: the call-order test fails at HEAD, and its failure
  message prints the recorded order.
- After the change, `index.Update` that marks the folder syncing is written
  **before** `DeleteMailbox`, so a reader in the gap sees "syncing 0 of M"
  rather than a complete folder over no rows.
- When `ListUIDs` or page 1 fails, the index is left with `syncing = true`. The
  next request therefore re-enters the progressive path instead of trusting an
  index that describes rows which no longer exist. Asserted in the same test.
- The comment at `internal/imap/sync.go` that explains the wipe is updated to
  say why the mark comes first; no other behaviour in `startColdSync` changes.
- No claim about user-visible flash is made in the ticket, the spec or the
  commit message unless the reproduction captured it.
- `go test ./internal/imap/` green.

## Files likely touched

`internal/imap/sync.go`, `internal/imap/sync_test.go`.

## Resolution

**Merged:** `85fc007` (`merge v1.11-lane-a`); reproduction `2bf6235`, fix
`756a124`.

**Pinning test:** `TestStartColdSyncMarksSyncingBeforeWiping`
(`internal/imap/sync_test.go`) — two cases (`ListUIDs` fails, first page
succeeds) over one shared `callLog`, so the *order* of the wipe and the syncing
mark is asserted, not just their presence. Red at HEAD on both cases.

**Review:** lane A verdict **OK after one pre-landing fix** (ticket 11's); no
finding against 04.

**Not claimed:** the report's "permanently blank folder" flash is an unreproduced
crash window and is not claimed here. The acceptance is the call order plus the
mark left set when the UID listing fails, and that is what the test pins.
