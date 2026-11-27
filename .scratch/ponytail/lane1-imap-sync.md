# Lane 1 — imap sync / cache / realtime long-poll quality audit

Read-only audit. Nothing in the tree was modified. Ranking order: correct, safe, holds under load,
tested, fast, lean.

Terms used below, plainly:
- **envelope cache** — the Postgres/SQLite table `envelope_cache` holding each message's list
  metadata (subject, from, flags), so a list renders without asking IMAP.
- **mailbox index** — the `mailbox_index` row per folder: UIDVALIDITY, UIDNEXT, EXISTS,
  HIGHESTMODSEQ, `syncing`. The "validation ladder" compares it against a fresh SELECT.
- **ladder rungs** — `valid` (nothing changed), `patch` (fetch only what changed, CONDSTORE
  CHANGEDSINCE), `rebuild` (wipe the folder's rows and re-fetch every header), `wipe`
  (UIDVALIDITY changed, same work as rebuild).
- **UIDVALIDITY / UIDNEXT / EXISTS / HIGHESTMODSEQ** — IMAP mailbox counters: the epoch, the next
  message number, the message count, and the monotonically growing "something changed" counter.
- **long poll** — the page's blocking `GET /mail/updates` that answers with an out-of-band htmx
  swap when the IDLE watcher reports a change.

---

## 1. A delete or a move makes the next sync re-fetch the whole folder (correct + load)

**What.** `exists_count` in `mailbox_index` is only ever written by a sync
(`internal/cache/index.go:92-98`, same in `internal/storage/sqlite/cache.go:48-54`). A local delete
(`internal/imap/delete.go:136-140`) and a local move (`internal/imap/move.go:172-176`) drop the
affected `envelope_cache` rows — correctly — but never touch `exists_count`.

**Problem.** The ladder's only expunge detector is arithmetic on that column
(`internal/imap/incremental.go:52-59`, `appendOnly`): it takes the `patch` rung only when
`exists == prev.Exists + (uidnext - prev.UIDNext)`. After deleting one message the server reports
`exists = N-1` while the index still says `N`, so the next reconcile picks `rebuild`. Concretely:
user deletes one newsletter from a 5 000-message INBOX → the watcher publishes EXPUNGE → the long
poll calls `reconcile` (`internal/server/realtime.go:142,152-171`) → `BranchRebuild` →
`DeleteMailbox` + a UID FETCH of every header in the folder + 5 000 upserts. The same happens for
the commonest triage action there is (move to Archive/Trash) on the source folder. The expunges are
*known* here — the app performed them — but they are recorded in one place (the rows) and read from
another (the counter), i.e. the same rule applied two ways.
`internal/imap/incremental_test.go:194` (`TestSyncRebuildBranchWhenExpunged`) pins the rebuild for
an *external* expunge, which is right; nothing covers the local case, so it silently generalises.

**Fix (smallest).** After a successful `DeleteMany` / `Move`, decrement the counter: add one method
to the index seam, e.g. `RecordExpunge(ctx, userID, mailbox, uidValidity uint32, n int)` issuing
`UPDATE mailbox_index SET exists_count = exists_count - $4 WHERE ... AND uidvalidity = $3`
(guarded so it cannot go below zero), and call it with `len(result.Expunged)` /
`len(result.Moved)`. Then `appendOnly` matches, the ladder takes `patch`, and a delete costs two
statements instead of a folder. Alternative one-liner with more code: delete the index row
(`Invalidate`) on a local expunge — that turns the next sync into a cold sync with its detached
fill, which is at least off the request path, but it still re-fetches everything.

**If we skip it.** Every delete and every move of any size silently triggers a full-folder header
re-fetch, and (see #2) that fetch runs inside a 60-second request budget, so on a large folder the
symptom is a list that never comes back rather than a slow one.

---

## 2. The rebuild rung runs synchronously in the request; the cold-sync rung does not (safe, never converges on big folders)

**What.** Two paths do the same work two ways. A folder with no index row, or one marked `syncing`,
goes through `singleFlight` + `beginColdSync` on the request and `fillColdSync` on a detached
10-minute context (`internal/server/cache_messages.go:159-186, 199-235`). A folder that *has* a
complete index row but whose ladder picks `rebuild`/`wipe` takes
`incrementalSync` → `Syncer.Sync` → `startColdSync` and then loops every page *on the caller's
context* (`internal/imap/sync.go:249-257`), which the caller bounds at `coldSyncTimeout` = 60 s
(`internal/server/messages.go:25-27`, `cache_messages.go:167-181`).

**Problem.** Case: a 20 000-message folder (400 pages of 50). Delete one message → rebuild (#1) →
the wipe and page 1 happen, then the 60 s deadline fires mid-fill. `Sync` returns an error,
`messagePage` renders "This folder could not be loaded."
(`internal/server/messages.go:534-540`), and the index is left `syncing = true` with only ~50 rows.
The next render sees `cached.Syncing` and re-enters the cold path — which *starts over*:
`startColdSync` wipes again (`sync.go:312`). So the folder re-wipes every attempt and never
converges; a browser refresh loop makes it worse. The detached-fill path exists precisely to avoid
this and is bypassed for the rung most often reached in normal use.

**Fix.** When `chooseBranch` returns `rebuild`/`wipe` in `CachedMessageStore.SyncFolder`, take the
same `flight.do` path as the cold case instead of `incrementalSync`: `flight.do` already handles
"begin wrote page 1, fill runs detached". `Sync`'s rebuild branch and `StartColdSync` are already
the same call, so this is a branch deletion in `SyncFolder`, not new machinery.

**If we skip it.** Folders above roughly page-size×60s (a few thousand messages on a slow server)
can get permanently stuck wiping, and the user sees an error page rather than a partial list.

---

## 3. The wipe is committed before the refetch is known to work, and before the "syncing" mark (risk)

**What.** `startColdSync` (`internal/imap/sync.go:308-338`) runs, in this order:
`DeleteMailbox` (312) → `ListUIDs` (315) → `index.Update(syncing=true)` (332) → first page (335).

**Problem.** Between the delete and line 332 the cache is empty while the index still describes a
*complete* wallet (`syncing = false`, the old EXISTS). Any list read in that window is served from
an empty cache with no progress signal: `ListMessages` takes the `!state.Syncing` branch and reports
`Cached = state.Exists` (`internal/server/cache_messages.go:113-121`), so the user's folder renders
as empty ("no progress signal") for as long as `ListUIDs` takes — a `UID SEARCH ALL` over tens of
thousands of messages is seconds, and on a `SORT`-less server it is the whole UID list. That window
is opened by every reconcile that picks rebuild, i.e. by a normal delete (#1). If `ListUIDs` or line
332 fails, the wipe stays committed with a stale complete index; recovery relies on the ladder
re-picking rebuild, which usually happens (the reason it picked rebuild persists) but is not
guaranteed if the server's counters move back into agreement.

**Fix.** One reorder: write `index.Update(cs.state(true))` — or at least `syncing = true` — *before*
`DeleteMailbox`, and on a `ListUIDs`/write failure restore `syncing = true` (leave it set) so the
next render takes the progressive path rather than trusting an index that describes rows that no
longer exist. Two statements moved, no new API.

**If we skip it.** Occasional "my folder is empty" flashes during a rebuild, and an unrecoverable
empty-cache-plus-complete-index state if the UID listing fails.

---

## 4. `Watcher.Stop` can block forever and it is called while the realtime manager's mutex is held (risk, whole-app)

**What.** `Watcher.Stop` cancels the watcher's context and then `w.wg.Wait()`
(`internal/imap/watcher.go:145-153`). The goroutine it waits on is inside `idle`, whose cancellation
branch closes the IDLE command and then waits for its reply with no bound:
`_ = cmd.Close(); _ = <-done` (`internal/imap/watcher.go:242-250`). Every stop goes through
`WatcherManager.stopWatcherLocked`, which calls `e.watcher.Stop()` **while holding `m.mu`**
(`internal/server/realtime_lifecycle.go:289-297`, reached from `release` 305-320, `expire` 324-336,
`StopUser` 353-362, `Close` 366-378, and eviction inside `watchLocked` 241-242).

**Problem.** Case: the IMAP server or a middlebox drops the socket without a FIN (a laptop resumes
from sleep, a VPN flaps). The pending read never returns, `cmd.Wait()` never sends, `Stop` blocks
indefinitely, `m.mu` stays held, and every subsequent `AcquireFresh` / `release` from every open
mail page — for every user, since the manager is process-wide — blocks behind it. Realtime dies
until the process restarts; the HTTP handlers pile up as blocked goroutines. The pool learned this
lesson (`boundedWait` closes the client to unblock, `internal/imap/pool.go:388-403`) but the watcher
path did not.

**Fix.** Two small changes, both deletions of waiting:
(a) in `idle`'s cancellation branch, `conn.Client()` is already at hand — close the client (as
`boundedWait` does) or wait on `done` with a short timeout, so `Stop` cannot outlive a few seconds;
(b) in `WatcherManager`, collect the victims under the lock and call `Stop` after `m.mu.Unlock()`
(every caller already runs outside a critical section that needs the stop inside it).

**If we skip it.** One dead socket can wedge realtime for the whole install; nothing logs it,
because the blocker is the mutex, not an error path.

---

## 5. Two mail tabs on different folders tear down each other's IDLE connection on every re-arm (load)

**What.** `DefaultMaxWatchersPerUser = 2` with INBOX pinned; `watchLocked` evicts the LRU non-INBOX
watcher whenever a new folder is acquired (`internal/server/realtime_lifecycle.go:236-258`). Every
poll re-arm (`/mail/updates`, 25 s, `internal/server/realtime.go:44-46, 90-91`) calls
`AcquireFresh`, and a *newly created* watcher sets `started = true`, which triggers
`reconcile` (`realtime.go:109-112`).

**Problem.** Case: one tab on INBOX and a second on `Archive` (watch Upstream), then the user opens
`Sent` in a third tab or just leaves two folder tabs open. Poll for `Archive` → evict `Sent`, start
`Archive` (new dial + LOGIN, `started = true`) → full ladder reconcile. 25 s later the `Sent` poll
evicts `Archive` and does the same in reverse. Steady state: one IMAP dial + LOGIN + SELECT +
CAPABILITY per folder per 25 s, forever, plus a sync ladder on every re-arm — all for a single
person clicking between two tabs. `TestWatcherManagerCapBoundsConnectionsUnderManyFolders`
(`realtime_lifecycle_internal_test.go:330-346`) only asserts the *cap*, so the churn (10 acquires →
10 watchers created) is invisible to the suite.

**Fix.** Prefer deleting the eviction path: when the cap is reached, leave the requested folder
unwatched — exactly the behaviour already implemented and tested for `MaxWatchersPerUser = 1`
(`realtime_lifecycle.go:244-248`, `TestWatcherManagerCapOneLeavesRequestedFolderUnwatched`). One
person's second folder then updates on fetch instead of churning connections. (Keeping eviction but
tracking "requested by a live session" would also work; it is more code for less.)

**If we skip it.** Continuous re-dial/re-auth against the mail server from a single idle browser,
each one a `reconcile` that can escalate to a rebuild (#1, #2) — the worst possible pairing.

---

## 6. An empty header section is recorded as a clean decode (correct — the gap in the new bookkeeping)

**What.** `headerBytes` returns `nil` when the FETCH buffer carries no header section
(`internal/imap/sync.go:596-603`), and `decodeEnvelope` treats "nothing to parse" as success: it
skips salvage entirely and returns `decodeErr = ""` (`internal/imap/envelope.go:86-101`).

**Problem.** Case: a message is expunged between `ListUIDs` and the page's `UID FETCH`, or a server
omits the section. The row is still written (the fetch's other items are present), with an empty
subject, empty From, and `decode_state = 0` — indistinguishable from a message that genuinely has no
Subject header. That is exactly the "message with no subject and no sender" artifact the new
bookkeeping was added to make visible, and it is the case it does not record. Related and smaller:
`DecodeAttempts` is only ever written as `1` (`sync.go:452-456`), so despite the name it is a
boolean; and the conflict rule keeps a mark forever (`internal/cache/envelopes.go:117-121`), so a
row that decodes cleanly on a later resync still reports the old failure.

**Fix.** In `decodeListMetadata`, when a buffer yields no header bytes, set
`DecodeErr = "no header section returned"` (still write the row — same contract as a salvaged one).
For the rest, see #10.

**If we skip it.** The bookkeeping lies about the one degraded shape that actually occurs in
practice when a server hiccups, and its "attempts" column can never say anything but 1.

---

## 7. The decode bookkeeping has no reader (lean)

**What.** `decode_state`, `decode_error`, `decode_attempts` are written by two adapters
(`internal/server/cache_messages.go:255-264, 276-284`), stored by two dialects
(`internal/cache/envelopes.go:111-121`, `internal/storage/sqlite/cache.go:99-109`), covered by
conformance (`internal/storage/conformance/conformance.go:891-953`) and by
`internal/server/cache_messages_internal_test.go:122-152` — and read by no product code. Greps over
`internal/`, `templates/`, `static/`: no template, no handler, no query filters or renders on them;
`docs/deployment.md:586-597` documents them for an operator reading SQL by hand.

**Problem.** Three columns, a three-arm SQL `CASE`, four struct fields, two adapters and a test per
dialect exist to serve a hand-written query that nothing in the app performs. Meanwhile the columns
carry a value that is wrong after a clean re-decode (#6). The salvage itself is a good fix — keep
it; it is the *record* that has no consumer.

**Fix.** Either delete the three columns and the plumbing (one migration, four call sites, three
struct fields) and keep only the "one unreadable message cannot fail a page" behaviour plus the log
line at `internal/imap/sync.go:425-434` — or, if keeping them, add the one reader that justifies
them (e.g. the message view showing "this message could not be fully read"). Prefer the deletion:
the log line already tells the operator.

**If we skip it.** Every future row write pays for three columns nobody reads, and the next reader
to be written will trust a mark that cannot be cleared.

---

## 8. The lookahead fetch on every cold-sync page is dead (lean + a little speed)

**What.** `writeNextPage` fetches `pageSize + 1` UIDs when another page follows
(`internal/imap/sync.go:366-375`) and then throws the extra row away by filtering against
`pageSet` (378-389). The comment says "a lookahead UID proves another page follows", but `hasNext`
is computed from the UID slice two lines earlier and never from the fetch result.

**Problem.** Useless work on the hot path that populates a folder: one extra full header block
(`BODY.PEEK[HEADER.FIELDS]` + BODYSTRUCTURE) per 50 messages, plus a sub-slice expression and a
`UIDSet.Contains` filter whose only job is discarding it. `TestSyncerPagesWithLookahead`
(`internal/imap/sync_test.go:104`) asserts the discard, so the test would shrink too.

**Fix.** Fetch `pageUIDs` directly and drop `window`; keep the `pageSet` filter only if it still
guards against a server answering out of order (it does not — `UIDSet` is a set, and a missing UID
simply yields fewer records). Deleting both the lookahead and the filter is the smallest change.

**If we skip it.** ~2 % extra FETCH payload on every cold sync and rebuild, and two explanations
("lookahead", "ignore the lookahead's row") that a reader must reconcile with `hasNext`.

---

## 9. Postgres keeps the filter predicates twice; SQLite keeps them once (lean, drift hazard)

**What.** `ListFiltered` (`internal/cache/envelopes.go:246-263`) and `CountFiltered`
(`:269-287`) each embed the same JSON/JSONB text predicate, the same flag masks and the same order.
SQLite shares one builder for the same pair (`internal/storage/sqlite/cache.go:240-259`) and
`searchConds` for the search pair.

**Problem.** The header count and the rows must agree — `internal/server/cache_messages.go:126-134`
says so explicitly — but the Postgres pair can drift on any edit that touches one and not the other,
and the failure mode is a header that says "3 matches" over a list of 2. The conformance suite
compares the two dialects, not one dialect's two copies, so it would catch a *dialect* divergence
and miss a Postgres-only one.

**Fix.** Extract a `listFilterConds` for Postgres exactly as SQLite has, and let both methods call
it. Mechanical, removes ~18 duplicated lines.

**If we skip it.** A plausible future bug with no test standing in the way.

---

## 10. Tests that are missing where the risky branches live

Each of these would fail today if the behaviour broke:

- **Rebuild under a deadline.** No test asserts what `Sync` leaves behind when its context ends
  mid-rebuild (index `syncing`, page 1 written, pages 2..n missing). This is #2's failure mode.
- **Wipe ordering.** No test injects a failing `ListUIDs`/`index.Update` into `startColdSync` and
  asserts the cache is not left empty behind a "complete" index (#3).
- **`Watcher.Stop` under a silent socket.** The watcher tests use a fake server that always answers
  DONE; nothing proves `Stop` returns when it does not (#4).
- **Churn, not just the cap.** `realtime_lifecycle_internal_test.go:330` asserts the live-watcher
  count; it does not assert how many watchers were *created* across a sequence of alternating
  folder acquires — the number that matters for #5.
- **Local expunge vs the ladder.** `incremental_test.go:194` covers an external expunge; there is no
  test wiring a `DeleteMany` to a following `Sync` to assert the rung taken (#1).
- **The lookahead's cost.** `sync_test.go:104` asserts the discard, i.e. it would encode the waste
  if #8 is dropped — cheap to rewrite alongside.

**Fix.** The first two are the ones worth writing before anything else; both are fake-conn tests in
the style already used in `internal/imap/sync_test.go`.

**If we skip it.** The three highest-severity findings in this file are held in place by tests that
only measure the cap, the happy path, and the answer to a responsive server.

---

## Not checked

- `internal/imap/open.go`, `part.go`, `search.go`, `folders.go`, `quota.go`, `sent.go`, `drafts.go`,
  `registry.go`, `client.go` — only grepped or skimmed; the message-open path's fetch cost and the
  registry's per-account connection budget were not audited.
- `internal/cache/search.go`, `internal/storage/sqlite/cache.go:340-560` (search/FTS/`SetFlags`
  tail), `internal/storage/conformance/*` — skimmed; the trigram-vs-`instr` equivalence claim in
  the SQLite comment was not verified beyond the conformance cases it cites.
- The FTS trigger/migration SQL (`migrations/*/0002`, `0011`, `envelope_fts`) — not read.
- Timezone handling of `INTERNALDATE`: `internaldate` is stored as `timestamptz` (Postgres) and
  unix seconds (SQLite); the cross-dialect ordering equivalence for a server reporting a
  non-UTC internal date was not verified.
- `internal/server/message.go` (open path) beyond the L2 render-cache block at 640-705;
  `internal/server/bulk.go`, `matches.go`, `actions.go`.
- Templates and CSS: `static/toast.js`, `templates/partials/message.html` were only grepped.
- `internal/updates/bus.go` was read fully — no finding (bounded, non-blocking, no goroutines; the
  `Kind`/`SeqNum`/`NumMessages` payload is currently only half-consumed by the poll, which is
  documented, not a defect).
- `internal/undo/undo.go` was read fully — no finding (bounded at 50, pruned on access).

## Read coverage

Read fully: `internal/imap/sync.go`, `incremental.go`, `watcher.go`, `pool.go`, `move.go`,
`envelope.go`, `internal/cache/envelopes.go`, `index.go`, `rendercache.go`, `internal/sanitize/cache.go`,
`internal/server/cache_messages.go`, `realtime.go`, `realtime_lifecycle.go`, `syncflight.go`,
`undo.go`, `internal/updates/bus.go`, `internal/storage/sqlite/cache.go` (lines 1-340 of ~560).
Read partially/skimmed: `internal/imap/delete.go` (1-220), `internal/storage/sqlite/cache.go`
(340-560 skimmed), `internal/server/messages.go` (386-560), `folders.go` (1-190),
`message.go` (640-705), `internal/storage/migratestore/tables.go` (160-215), and the test files
enumerated by grep (`sync_test.go`, `incremental_test.go`, `watcher_test.go`,
`realtime_internal_test.go`, `realtime_lifecycle_internal_test.go`,
`cache_messages_internal_test.go`, `conformance.go` item 891-953, `envelopes_test.go`).
Not read: see the list above.
