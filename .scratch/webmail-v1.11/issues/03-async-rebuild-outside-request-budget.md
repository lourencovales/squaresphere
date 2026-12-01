# 03: The rebuild runs inside the request's budget, so big folders never finish

**Status:** resolved
**Type:** task
**Lane:** A — audit lane 1 (imap-sync) finding 2.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 3 (must fix)
**Blocked by:** 02

## Brief

Two paths do the same work two ways. A folder with no index row — or one
marked `syncing` — goes through the singleflight and a detached 10-minute
context (`internal/server/cache_messages.go:159-235`). A folder that *has* a
complete index row but whose ladder picks rebuild or wipe runs
`Syncer.Sync` → `startColdSync` and loops every page on the caller's own
context (`internal/imap/sync.go:249-257`), which the caller bounds at
`coldSyncTimeout` = 60 s (`internal/server/messages.go:25-27`). When the
deadline fires mid-fill, `Sync` returns an error, `messagePage` renders "This
folder could not be loaded.", and the index stays `syncing` with page 1 only —
so the next render re-enters the cold path and wipes again
(`internal/imap/sync.go:312`).

**Decided:** the rebuild becomes asynchronous. When `chooseBranch` returns
rebuild or wipe inside `CachedMessageStore.SyncFolder`, take the same
`flight.do` path the cold case already uses — that path already means "page 1
written, the fill runs detached". A rebuild never runs inside the request
budget, and the request serves the stale or partial page immediately.

## Reproduce first

`TestSyncFolderRebuildWithExpiredContextLeavesAReadablePage` in
`internal/server/cache_messages_internal_test.go`: a folder with a complete
index row whose ladder picks rebuild, driven through `SyncFolder` with a
context that expires during the fill. Assert what the caller receives. At HEAD
the call returns an error and the page render fails. The 20,000-message figure
in the report is a hypothesis (nothing was run) and is **not** an acceptance
value — the reproduction records the folder size it actually used.

## Acceptance

- A rebuild or wipe reached from `SyncFolder` takes the `flight.do` branch: the
  synchronous `incrementalSync` → `Sync` call is gone from that path, and page 1
  is written by the detached begin, not by the request.
- The request that asked for the rebuild returns successfully with a partial or
  stale page and the folder marked syncing — not an error page. Asserted by the
  reproduction test above, which must flip from "error" to "partial page, no
  error" in the same change.
- The index is left `syncing = true` with the pages written so far, so the next
  poll continues rather than re-wiping; the test asserts one `DeleteMailbox`
  call across two consecutive renders, not two.
- `coldSyncTimeout` still bounds whatever work remains on the request path; the
  ticket states in `## Comments` what is now inside that budget and what is
  not.
- No new background machinery: no new goroutine pool, no new context timeout,
  no new dependency. `flight` and the detached cold-sync context are the
  existing mechanism and are reused as they are.
- `go test ./internal/server/ ./internal/imap/` green, and the full suite green.

## Files likely touched

`internal/server/cache_messages.go`, `internal/imap/sync.go`,
`internal/server/messages.go`, `internal/server/cache_messages_internal_test.go`.

## Resolution

**Merged:** `85fc007` (`merge v1.11-lane-a`); reproduction `e295848` (120
messages, real `imap.Syncer`, request context cancelled during page 2), fix
`6c53d4c`.

**Pinning test:** `TestSyncFolderRebuildWithExpiredContextLeavesAReadablePage`
(`internal/server/cache_messages_internal_test.go`) — red at HEAD with
`SyncFolder = context canceled`, green after, with exactly one `DeleteMailbox`,
page 1's 50 rows cached and the index left `syncing`.
`TestSyncFolderRebuildWipesOnceAcrossTwoRenders` pins one wipe across two
renders.

**Review:** lane A verdict **OK after one pre-landing fix** (ticket 11's); no
finding against 03.

**Accepted known limitation (P2, not a regression).** Lane A's reviewer:

> P2 (note, not a regression) — a render that reads the index just before a fill
> completes can re-begin and wipe a complete folder (window widened by Plan+
> release before `progressiveSync`); same shape as the pre-existing cold path,
> outcome is a wasted refetch, not corruption.

Recorded as accepted; not re-verified during close-out.
