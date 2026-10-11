# 01: Reconcile a warm mailbox when the realtime poll arms

**Type:** task
**Blocked by:** —
**Status:** resolved

**What to build:** fix a stale-mailbox bug found by browser testing.

## Problem

The mail page serves a *warm* folder (one with a `mailbox_index` row that is not
`syncing`) straight from the envelope cache:

- `(*Server).messagePage` only calls `SyncFolder` when the folder has no index
  row (`ErrFolderNotSynced`) or is still syncing.
- The only other sync trigger is `realtimeSwaps`, which runs when the long poll
  receives an IDLE event for the folder.
- The IDLE watcher publishes only unsolicited changes seen *after* it subscribed
  (`internal/imap/watcher.go`); it does not emit an initial event on connect.

So when the mailbox changes while no watcher is live — mail delivered during a
restart or upgrade, or an external expunge from another client — the page shows
the stale cache and nothing reconciles it until the next new message. Observed
directly: after an app restart, `/mail` rendered an empty list while the server
held 50 messages, because `mailbox_index` said `exists_count=51` but
`envelope_cache` held 0 rows; no sync ran and the long poll waited forever.

## Fix

Make the realtime poll reconcile the watched folder once when it arms, before it
waits for an event:

- `MessageStore.SyncFolder` returns `(changed bool, err error)`. The warm
  incremental path reports `res.Branch != imap.BranchValid`; the cold path
  reports `false`, so a still-filling folder never makes the poll re-arm
  immediately and hot-loop.
- `WatcherManager.AcquireFresh` reports whether it (re)started a watcher for
  the mailbox; `Acquire` keeps its old signature for existing callers.
- `(*Server).handleMailUpdates` reconciles once when the watcher was
  (re)started — the only moment a change could have been missed while no watcher
  was live — and answers immediately with OOB swaps when the cache changed.
  Re-arms of a live watcher do not reconcile, so an immediate-swap answer cannot
  re-arm into another reconcile and hot-loop (review P1/P2).
- The reconcile is skipped while a compose form is open (`composing(r)`), so it
  cannot clobber an in-progress draft.
- `realtimeSwaps` no longer syncs; the caller reconciles first, so a sync that
  changed nothing does not pay for a render.

The reconcile runs once per watcher (re)start, not once per long-poll interval:
that is exactly when a change could have been missed (no watcher was live), and
it is the only frequency that cannot re-arm into itself. See the two remediation
passes below.

## Tests

- `TestRealtimeReconcilesOnArm` — a changed store makes the poll answer the arm
  with OOB swaps and no event.
- `TestCachedMessageStoreIncrementalSyncReportsChange` — the boolean tracks the
  validation ladder (`valid` false, `patch`/`rebuild` true).
- `TestCachedMessageStoreColdSyncReportsNoChange` — a cold/syncing folder reports
  `false`, so the poll cannot hot-loop on cold-sync progress (review P1).
- `TestAcquireFreshReportsStartedOnlyForNewWatchers` — the reconcile gate fires
  only when a watcher is newly created, not on every re-arm.
- `TestRealtimeSecondPollDoesNotReconcile` — end-to-end: poll #1 (watcher starts)
  reconciles and answers; poll #2 (live watcher) blocks.
- Existing realtime tests updated for the extra arm-time sync; the compose test
  still sees zero syncs.

## Verification

- `gofmt -l .` clean; `go build ./...`, `go vet ./...`, `go test ./...` (unit +
  integration) pass.
- Runtime: with the app stopped, append 2 messages, restart. `/mail` still shows
  the stale list, then poll #1 reconciles and returns in ~0.3s with the 2 new
  messages; poll #2 is held (no reconcile on a live watcher). Dropping the
  `mailbox_index` row makes the poll held rather than answered (no cold hot-loop).
- Browser: `browser-spike` 14 checks and `browser-spike/diag` 7 checks all pass;
  the HTML-message iframe now renders at a deliberate 420px (was the browser
  default 150px).

## Review

Three independent `reviewer` passes (different model, fresh context):

1. Found **P1** — a cold/syncing arm always reported `changed=true`, so the poll
   hot-looped; and **P2** gaps (cold boolean untested, restart e2e manual).
   Fixed: cold path returns `false`; added `TestCachedMessageStoreColdSyncReportsNoChange`.
2. Re-review resolved P1 as ready-to-ship; found **P2** — a non-CONDSTORE server's
   warm folder always takes `BranchRebuild` and reported `changed=true`, so the
   arm-time reconcile hot-looped (introduced by this branch). Fixed by gating the
   reconcile on `AcquireFresh.started` (watcher (re)start only).
3. Confirmed the gate structurally removes the loop and preserves the original
   fix; verdict **OK / ready to ship**. Report-only follow-ups: two same-user
   sessions on different folders can flap LRU eviction (one reconcile per arm,
   not a loop), and the cold-sync "Syncing…" label does not refresh until an
   event or page load (cosmetic).
