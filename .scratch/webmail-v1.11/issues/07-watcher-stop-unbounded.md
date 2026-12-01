# 07: Stopping an IDLE watcher can block forever under the manager's lock

**Status:** resolved
**Type:** task
**Lane:** A — audit lane 1 (imap-sync) finding 4.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 7 (must fix)
**Blocked by:** (none)

## Brief

`Watcher.Stop` cancels the watcher's context and then waits for its goroutine
with no bound (`internal/imap/watcher.go:145-153`), and that goroutine's
cancellation branch closes the IDLE command and then waits for the reply
(`internal/imap/watcher.go:242-250`). When the server or a middlebox drops the
socket without a FIN — a laptop resuming, a VPN flapping — the pending read never
returns, so `Stop` blocks. The realtime manager calls `Stop` while holding its
mutex (`internal/server/realtime_lifecycle.go:289-297`, reached from `release`,
`expire`, `StopUser`, `Close` and the eviction inside `watchLocked`), so every
acquire from every open mail page blocks behind it and realtime dies until the
process restarts. The pool already learned this lesson:
`internal/imap/pool.go:388-403` (`boundedWait`) closes the client to unblock a
wait.

## Reproduce first

`TestWatcherStopReturnsWhenTheServerNeverAcknowledges` in
`internal/imap/watcher_test.go`: a fake server that accepts the `IDLE` and never
answers the `DONE`, with `Stop` called under a test deadline. At HEAD the call
does not return. The manager half gets its own test,
`TestWatcherManagerStopDoesNotHoldTheMutex`, driving `StopUser` or `Close`
against a watcher whose `Stop` is gated on a channel and asserting an
`AcquireFresh` from another goroutine completes — at HEAD it queues behind the
mutex.

## Acceptance

- `Stop` cannot outlive a short bound: the cancellation branch of the IDLE loop
  either closes the client the way `boundedWait` does, or waits on the done
  channel with a timeout. Five seconds is the ceiling; the value is a named
  constant with a comment saying why that bound is safe for a watcher.
- The realtime manager collects its victims under `m.mu` and calls `Stop`
  **after** unlocking. Every caller listed above is a caller of the new
  collect-then-stop shape; none of them now calls `Stop` inside the critical
  section.
- Both tests above fail at HEAD and pass after the change.
- A watcher whose socket is healthy still stops promptly and still logs the
  same lines at the same levels — the change bounds a wait, it does not
  reshape the IDLE loop.
- No new goroutine, no new field on the manager's public surface, and no change
  to `DefaultMaxWatchersPerUser`.
- `go test ./internal/imap/ ./internal/server/` green, and the full suite green
  under `-race`.

## Files likely touched

`internal/imap/watcher.go`, `internal/imap/watcher_test.go`,
`internal/server/realtime_lifecycle.go`,
`internal/server/realtime_lifecycle_internal_test.go`.

## Resolution

**Merged:** `85fc007` (`merge v1.11-lane-a`); reproduction `d478c7d`, fix
`f08c918`.

**Pinning tests:** `TestWatcherStopReturnsWhenTheServerNeverAcknowledges`
(`internal/imap/watcher_test.go`) — a server that ignores DONE without closing
the socket — and `TestWatcherManagerStopDoesNotHoldTheMutex`
(`internal/server/realtime_lifecycle_internal_test.go`), which reproduces a
manager holding its mutex across `Stop`.

**Review:** lane A verdict **OK after one pre-landing fix** (ticket 11's); no
finding against 07.

**Shape of the fix:** a bounded `DefaultStopGrace` (5 s, overridable through
`WatcherOptions.StopGrace`) on the IDLE DONE wait, and victims collected under
the manager's mutex and stopped after unlocking.
