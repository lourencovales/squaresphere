# 11: Two mail tabs on different folders keep tearing down each other's IDLE connection

**Status:** resolved
**Type:** task
**Lane:** A — audit lane 1 (imap-sync) finding 5.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 11 (should fix)
**Blocked by:** (none)

## Brief

At most two folders per user are watched, INBOX pinned, and acquiring a new
folder evicts the least recently used non-INBOX watcher
(`internal/server/realtime_lifecycle.go:236-258`). Every poll re-arm
(`internal/server/realtime.go:44-46,90-91`) asks for a fresh watcher, and a
newly created watcher sets `started = true`, which triggers a full sync
reconcile (`internal/server/realtime.go:109-112`). With tabs on INBOX and
Archive and a third folder in play, each 25-second poll evicts the other's
watcher: one dial, LOGIN, SELECT and sync ladder per folder per poll, forever,
from one idle browser. The cap test asserts only the live count
(`internal/server/realtime_lifecycle_internal_test.go:330-346`), so the churn is
invisible.

**The churn rate is a hypothesis.** No test or capture counted watcher
creations; the 25-second cadence and the per-poll dial are read from the code.
The reproduction is a creation count, not an observation of the mail server.

**Decided:** delete the eviction path. When the cap is reached, the requested
folder is left unwatched — the behaviour already implemented and tested for a cap
of one (`internal/server/realtime_lifecycle.go:244-248`,
`TestWatcherManagerCapOneLeavesRequestedFolderUnwatched`).

## Reproduce first

`TestWatcherManagerDoesNotChurnWatchersAcrossAlternatingAcquires` in
`internal/server/realtime_lifecycle_internal_test.go`: acquire folders A and B
alternately ten times against a fake dialer, and assert how many watchers were
**created**. At HEAD the count equals the number of acquires; after the change
it is bounded by the cap. Reproduce before fixing: this test's HEAD result is
the evidence that the churn exists.

## Acceptance

- The eviction branch in `watchLocked` is gone: at the cap, the requested folder
  is left unwatched, with the same log line and level the cap-of-one path
  already uses. One code path for "at the cap", not two.
- The reproduction test's watcher-creation count drops from one per acquire to
  at most the cap, and `TestWatcherManagerCapBoundsConnectionsUnderManyFolders`
  still passes unchanged — the live count is still bounded.
- `TestWatcherManagerCapOneLeavesRequestedFolderUnwatched` passes unchanged; the
  cap-of-one behaviour is now the only behaviour.
- A folder that is left unwatched still updates: it is picked up on the next
  fetch or render, so no surface silently stops updating. The ticket names the
  path that covers it and asserts it in a test, because "the second folder does
  not update at all" would be a worse bug than the churn.
- INBOX is still pinned and still never evicted.
- `go test ./internal/server/` green, and the full suite green.

## Files likely touched

`internal/server/realtime_lifecycle.go`,
`internal/server/realtime_lifecycle_internal_test.go`,
`internal/server/realtime.go` only if the unwatched path needs a log line.

## Resolution

**Merged:** `85fc007` (`merge v1.11-lane-a`); reproduction `10b9e8b`, fix
`0ea8597`, reviewer's fix `7b8b266`.

**Pinning tests:** `TestWatcherManagerDoesNotChurnWatchersAcrossAlternatingAcquires`
(`internal/server/realtime_lifecycle_internal_test.go`) — 21 creations across 20
polls at HEAD, at most the cap after —
`TestWatcherManagerLeavesAFolderPastTheCapUnwatched`,
`TestAcquireFreshReportsStartedOnlyForNewWatchers`,
`TestAcquireFreshReportsWatchingWhenTheWatcherIsCreated` and
`TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched`.

**Review:** lane A verdict **OK after one pre-landing fix.** The reviewer found
that `ensureWatchedLocked` reported `watching = false` on the poll that *created*
the requested folder's watcher, masked only by its caller's `started || !watching`
gate; the `!more` term was dropped and
`TestAcquireFreshReportsWatchingWhenTheWatcherIsCreated` added (`7b8b266`).

**Product-visible change (approved).** This ticket carries the one product
decision of the phase: the eviction path is gone, a folder at the cap is left
unwatched, and the mail page now **polls** — `handleMailUpdates` reconciles when
the watcher was started *or* when the folder has no watcher. Per-poll work rises
(one SELECT plus one ladder per poll for an unwatched folder) and a folder past
the cap updates indefinitely instead of going silently stale.
