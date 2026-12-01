# Lane A — v1.11 audit fixes (tickets 02, 03, 04, 07, 11)

Worktree `/home/claude/webmail-v1.11-lane-a`, branch `v1.11-lane-a`, based on
`b449993`. Nothing pushed, nothing merged, no ticket under `.scratch/` edited.

## Status

| Ticket | Status | Commits |
|--------|--------|---------|
| 02 | **blocked** — needs a decision (see *Blockers*) | none |
| 03 | **blocked** — depends on 02 | none |
| 04 | done | `2bf6235` (reproduction), `756a124` (fix) |
| 07 | done | `d478c7d` (reproduction), `f08c918` (fix) |
| 11 | **blocked** — needs a decision (see *Blockers*) | none |

---

## 04 — the wipe is committed before the "syncing" mark

**Reproduction written first** (`2bf6235`),
`TestStartColdSyncMarksSyncingBeforeWiping` in `internal/imap/sync_test.go`.
Two fakes share one `callLog`, so the *order* of the two cache writes is
asserted, not just their presence: `fakeEnvelopeWriter.DeleteMailbox` records
`wipe`, `fakeIndexWriter.Update` records `mark syncing`/`mark complete`. Two
cases: a `ListUIDs` failure and the happy path. HEAD output:

```
--- FAIL: TestStartColdSyncMarksSyncingBeforeWiping/uid_listing_fails
    call order = [wipe], want [mark syncing wipe] (the mark must come first)
    index = <nil>, want it left syncing so the next request re-enters the progressive path
--- FAIL: TestStartColdSyncMarksSyncingBeforeWiping/first_page_succeeds
    call order = [wipe mark syncing mark complete], want [mark syncing wipe mark complete]
```

**Fix** (`756a124`): `startColdSync` builds the `ColdSync` from the already
fetched SELECT data, writes the `syncing` index row, *then* calls
`DeleteMailbox`. Every later failure (wipe, `ListUIDs`, first page) returns with
the mark still set, so the next request re-enters the progressive path instead
of trusting an index that describes rows which no longer exist. The wipe's
comment says why the mark comes first. No other behaviour in `startColdSync`
changed, and no user-visible "flash empty" claim is made anywhere: nobody
reproduced one, so it is not written down as fact.

**Pinning test**: the same test, both cases green.

---

## 07 — stopping an IDLE watcher can block forever

**Reproduction written first** (`d478c7d`), both halves from the ticket:

- `TestWatcherStopReturnsWhenTheServerNeverAcknowledges`
  (`internal/imap/watcher_test.go`). The double that was needed did not exist:
  the pool tests' `fakeServer` answers DONE, so a new self-contained
  `haltIdleServer` was written in `watcher_test.go` — it greets, answers LOGIN
  and SELECT, accepts IDLE, and then reads forever *ignoring DONE without
  closing the socket* (the first version closed the socket on IDLE and the
  wedge did not reproduce; that is what makes the double specific). HEAD:
  `Stop did not return within 2s: the half-open IDLE socket never answers DONE`.
- `TestWatcherManagerStopDoesNotHoldTheMutex`
  (`internal/server/realtime_lifecycle_internal_test.go`). A watcher whose
  `Stop` is gated on a channel is held in flight by `StopUser`; an
  `AcquireFresh` from another goroutine must complete. HEAD:
  `AcquireFresh did not complete while a watcher's Stop was in flight: the
  manager holds its mutex across Stop`.

**Fix** (`f08c918`):

- `Watcher.idle`'s cancellation branch waits for the IDLE reply with a bounded
  grace instead of forever. `DefaultStopGrace = 5 * time.Second`, a named
  constant with the comment the ticket asks for (a live server answers DONE in
  milliseconds; five seconds is far under the ~30 minutes one IDLE can run, so
  reaching it means the socket is gone, not slow). `WatcherOptions.StopGrace`
  selects it, which is how the test runs in milliseconds. The pending read is
  unblocked by the pool close `Stop` performs next, so nothing leaks: the
  goroutine's `done` channel is buffered.
- `WatcherManager` now *collects* victims under `m.mu` and stops them after
  unlocking: `takeWatcherLocked` / `takeUserLocked` return what to stop, and
  `stopWatchers` (:303) performs the `Stop` calls outside the critical section.
  `release`, `expire`, `StopUser`, `Close` and `evictLRULocked` all take the
  collect-then-stop shape; no caller stops a watcher under the mutex. Log lines
  and levels are unchanged (`realtime: stop watcher`, warn), no goroutine, no
  new manager API and no change to `DefaultMaxWatchersPerUser`.

**Pinning tests**: both reproductions, now green; plus
`TestWatcherStopReleasesConnection` (a healthy socket still stops promptly and
`Stop` still returns nil) and the rest of `-run TestWatcher`.
`go test ./internal/server/ ./internal/imap/ -race -count=1` green.

---

## 02 — blocked: the expunge counter's owner

The reproduction is *not* written, because the fix's seam placement is an open
decision that changes where the reproduction can live.

Ticket 02 decrees "a method on the existing index seam (`internal/cache/index.go`)
with both dialects implemented … and it cannot drive a counter below zero", i.e.
a decrement of `mailbox_index.exists_count` that the delete/move path calls so
`appendOnly` (`internal/imap/incremental.go:52-59`) stops failing after a local
expunge. The mechanism is the one the ticket says it is, and the ladder is five
rungs — nothing here follows the report's count-arithmetic story, and
external-expunge handling stays out of scope.

- `Mover` already takes an index seam (`MailboxInvalidator`, in production the
  `cache.IndexStore`), so extending that interface with the counter needs no
  signature change and breaks only my own `internal/imap/move_test.go` fake.
- `Deleter` has no index seam at all. `NewDeleter(envelopes)` has one production
  call site (mine, `internal/server/cache_messages.go:414,462`) and **two call
  sites in unowned test packages**:
  `tests/faketier/delete_test.go:57,130` and
  `tests/integration/expunge_test.go:71`. Giving the Deleter the counter changes
  that constructor, so `go test ./...` stays green only if those two files are
  edited — outside this lane's file list.

Options put to the supervisor: (a) allow those two call-site edits and the
ticket's reproduction is literally satisfiable ("drive a `DeleteMany` against a
fake connection and a fake index, then run the next Sync"); or (b) keep
`NewDeleter`'s signature and record the expunge from `DeleteResult.Expunged` in
`internal/server/cache_messages.go`, which keeps every file in bounds but makes
the reproduction a ladder-only assertion (the wiring would be covered by a
server-level test instead). Recommendation: (a).

## 03 — blocked

Depends on 02. The design is otherwise clear: split `Syncer.Sync` into a
`Plan` (SELECT + index read → branch) and an `Execute`, so the common
valid/patch path still costs one SELECT; `SyncFolder` then sends rebuild/wipe
through the existing `flight.do` with the existing detached
`backgroundSyncTimeout`, and the request returns the stale/partial page. No new
background machinery, and `coldSyncTimeout` keeps bounding what remains on the
request path.

## 11 — blocked: no existing path refreshes a folder left unwatched

The eviction deletion and its reproduction (a creation count over ten
alternating acquires) are straightforward, and `TestWatcherManagerEvictsLRUAndKeepsInbox`
would be rewritten to pin the new "at the cap, the requested folder is left
unwatched" behaviour. What is not satisfiable inside the current files is the
acceptance line "a folder that is left unwatched still updates — the ticket
names the path that covers it": **no such path exists at HEAD**.

- `messagePage` (`internal/server/messages.go:526`) calls `SyncFolder` only when
  the folder is unsynced or syncing, so rendering a *complete* folder does not
  sync it.
- `handleMailUpdates` (`internal/server/realtime.go:141`) reconciles only when
  `started` is true, and an unwatched folder's 25-second poll therefore never
  reconciles; no event can arrive for it either.
- The existing cap-of-one test's doc comment already claims "(it updates on the
  next fetch)" for the same gap, which is unverified for the same reason.

Options put to the supervisor: (a) a small `realtime.go` change so a poll whose
folder has no live watcher reconciles on its timeout (needs a cheap "is it
watched" report from the manager, and contradicts the file's "There is no
polling fallback" comment, which would be updated); or (b) another path the
supervisor names. This is a product-visible behaviour choice, so it was
escalated rather than decided here.

---

## Verification run

- `go build ./...` — pass
- `go vet ./...` — pass
- `go test ./...` — pass (see *Not run* below for the two skipped packages)
- `go test ./internal/server/ ./internal/imap/ -race -count=1` — pass
- `gofmt -l .` — clean
- Each ticket landed as two commits, prefixed with its number.

Not run: `tests/integration` (needs the dev mail server and Postgres) and
`tests/faketier`'s live-server cases were not driven beyond what `go test ./...`
covers; no ticket in this lane sends or fetches mail.
