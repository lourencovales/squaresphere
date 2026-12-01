# 02: Deleting or moving one message makes the next sync re-fetch the folder

**Status:** resolved
**Type:** task
**Lane:** A — audit lane 1 (imap-sync) finding 1.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 2 (must fix)
**Blocked by:** (none)

## Brief

A local delete (`internal/imap/delete.go:136-140`) and a local move
(`internal/imap/move.go:172-176`) drop the affected `envelope_cache` rows and
leave `mailbox_index` untouched — `exists_count` is only ever written by a sync
(`internal/cache/index.go:92-103`). The next validation ladder on that folder
then picks rebuild: wipe the folder and fetch every header again. On a
5,000-message INBOX that is 5,000 header fetches plus 5,000 upserts for one
deleted newsletter.

**The report's mechanism is wrong, and this ticket does not fix against it.**
The report says the ladder "decides by arithmetic on `mailbox_index.exists_count`…
so the next reconcile sees `exists = N-1` against an index saying `N`". The
ladder that actually runs is `chooseBranch` (`internal/imap/incremental.go:29-46`),
and it has **five** rungs, not the two the report's model has:

| Rung | Condition | Branch |
|------|-----------|--------|
| UIDVALIDITY | `sel.UIDValidity != prev.UIDValidity` | wipe |
| syncing mark | `prev.Syncing` | **rebuild** |
| HIGHESTMODSEQ | non-zero and unchanged | valid |
| append-only | `sel.HighestModSeq != prev.HighestModSeq` and `appendOnly(prev, sel)` | patch |
| else | — | rebuild |

`appendOnly` is the only predicate that reads the count. The report's proposed
`RecordExpunge`-style counter fix is therefore not to be written until the
reproduction names the condition that actually fails.

**The `prev.Syncing` rung is not an aside.** Tickets 03 and 04 deliberately leave
a folder marked syncing (04 always, on a failed UID listing; 03 for a detached
rebuild), and any folder in that state rebuilds before the ladder reaches
`appendOnly` — whatever this ticket does to the count. An implementer reasoning
from the report's two-predicate model will miss it and conclude the fix does not
work; the reproduction must therefore assert the whole ladder, not just the
count.

**External expunge handling is out of scope.** `internal/imap/incremental.go:1-4`
states that this file "never deletes individual rows — expunge handling is
ticket 17". This ticket covers only expunges *the app performed itself* and whose
rows it already dropped; what happens when another client expunges a message
stays deferred to that ticket and is not widened into this one.

## Reproduce first

`TestSyncTakesPatchRungAfterLocalExpunge` in `internal/imap/incremental_test.go`:
drive a `DeleteMany` (and a `Move`) against a fake connection and a fake index,
then run the next `Sync` and assert the branch taken. The test asserts **which
rung decided it**, mechanically, not by printing: `chooseBranch` returns the
deciding rung alongside the branch —

```go
func chooseBranch(prev MailboxState, sel *goimap.SelectData) (SyncBranch, Rung)
```

— with a rung per row of the table above, so the test fails with
`rung=appendOnly` or `rung=syncing` in its message rather than passing on stdout
nobody reads. At HEAD the branch is `BranchRebuild`. A second case starts from a
`MailboxState` with `Syncing: true` and pins the rebuild rung, because that is
the state 03 and 04 leave behind.

`TestSyncRebuildBranchWhenExpunged` (`incremental_test.go:194`) already pins the
*external* case and stays as it is.

## Acceptance

- `chooseBranch` returns the deciding rung (`SyncBranch, Rung`) and every caller
  is updated; the rung is a named type with one constant per rung, not a string.
- Reproduce before fixing: the new test fails at HEAD with `BranchRebuild` and
  names the deciding rung in its failure message. The fix is chosen from that
  result, not from the report's stated mechanism.
- After the fix, a sync following a local delete and a sync following a local
  move both take `BranchPatch` (or `BranchValid` when nothing else changed) and
  fetch no more than the changed set — asserted by the fake connection counting
  `FetchChangedListMetadata` calls and by no `DeleteMailbox` being called.
- Whichever seam the fix uses, it is a method on the existing index seam
  (`internal/cache/index.go`) with both dialects implemented (the SQLite half in
  a new `internal/storage/sqlite/index.go`, so this ticket does not open
  `sqlite/cache.go`), covered by the conformance suite, and it cannot drive a
  counter below zero.
- A folder left `Syncing: true` still rebuilds after the change: the fix must
  not turn the syncing rung into a patch rung to make its own test pass. Pinned
  by the second reproduction case and by `TestStartColdSyncMarksSyncingBeforeWiping`
  from ticket 04.
- `TestSyncRebuildBranchWhenExpunged` passes unchanged: an expunge the app did
  not perform still rebuilds. This is the boundary the ticket must not cross.
- `go test ./internal/imap/ ./internal/cache/ ./internal/storage/...` green, and
  the ticket's `## Comments` records the reproduction output.

## Files likely touched

`internal/imap/incremental.go`, `internal/imap/sync.go`,
`internal/imap/incremental_test.go`, `internal/imap/delete.go`,
`internal/imap/move.go`, `internal/cache/index.go`,
`internal/storage/sqlite/index.go` (new),
`internal/storage/conformance/conformance.go` (the index case only).

## Resolution

**Merged:** `85fc007` (`merge v1.11-lane-a: tickets 02, 03, 04, 07, 11`);
reproduction `29c0be0`, fix `e96da5b`.

**Pinning test:** `TestSyncTakesPatchRungAfterLocalExpunge`
(`internal/imap/incremental_test.go`) — two cases, a local `DeleteMany` and a
`Move`, each red at HEAD on both the cached count and the branch. The rung
assertions (`valid`, `wipe`, `syncing`, `fallthrough`) and the
`fakeExpungeRecorder` counts in `tests/faketier/delete_test.go` and
`move_test.go` pin the rest; the conformance case
`mailbox_index_record_expunged_clamps_at_zero` pins both dialects.

**Review:** lane A verdict **OK after one pre-landing fix** (that fix was ticket
11's, not this ticket's); no finding against 02.

**Mechanism, as measured rather than as reported.** The reproduction confirmed
the ladder's `appendOnly`/HIGHESTMODSEQ rung was what failed, not the report's
count-arithmetic story, and the fix records the expunge in the mailbox index
instead of patching around a symptom. External-expunge handling stayed out of
scope, as decided.
