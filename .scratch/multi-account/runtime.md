# Multi-account feasibility — runtime recon (connections, pools, watchers, per-request auth)

READ-ONLY recon. Every claim below is cited from the tree at HEAD in this VM.
Prior claims — including `.scratch/webmail-v1.11/backlog.md:10-116` ("FUTURE
WORK: multi-account support") — were treated as hypotheses and are re-checked
against code; where the code disagrees with the note, that is called out.

**What "account" means in code today:** one `users` row with one vault password,
on **globally configured servers**. `imap.Host`, `smtp.Host`,
`manageSieve.Host`, `carddav`, `caldav` are single instance-wide values
(`internal/config/config.go:56-57,193-210,444,453,459`). So the runtime identity
of an account is **just the username string**; the host is implied by the
process configuration. Every cache, pool and watcher key in the runtime is
built from that string.

---

## 1. IMAP connection lifecycle — one pool per username, not per folder, not shared

`internal/imap/registry.go`:

- `Registry` "owns at most one Pool per user" (`:40-44`), map declared at `:51`
  (`pools map[string]*entry`), created at `:88`.
- The **cache/dedup key is the bare username**: `getOrCreate` looks up
  `r.pools[username]` (`:154`), creates `NewPool(r.cfg, username, password,
  r.poolOpts)` only on a miss (`:200`), and stores it under `r.pools[username]`
  (`:205`). `CloseUser(username)` (`:196-207`) and the janitor's idle eviction
  (`:222-250`) key off the same string.
- Credentials are **captured at pool creation and never refreshed**: "A password
  supplied after the first call is ignored: the pool keeps the credentials it was
  created with" (`registry.go:118-120`). `Acquire(ctx, username, password)`
  (`:122`) takes a password *every* call, and every caller passes
  `user.Username, user.Password` from the session (e.g.
  `internal/server/cache_messages.go:196,221,424-506`,
  `internal/server/pool_folders.go:30`, `pool_message.go:33`, `pool_part.go:32`,
  `pool_sent.go:30`, `pool_drafts.go:30`, `cache_search.go:85`).

Within a pool, mailbox selection is **per connection**, not per pool:
`Conn` carries `mailbox string` + `uidValidity` (`internal/imap/pool.go:129-138`),
so one pool of ≤3 connections serves any folder of that one account.

Sizing: `PoolOptions.MaxConns` is hard-capped at
`maxPoolMaxConns = 3` (`pool.go:16-25`); default `DefaultPoolMaxConns = 3`,
configured as `imap.pool_size` (`internal/config/config.go:111,233,552`;
`cmd/webmail/main.go:102`). The pool enforces it with a semaphore channel
(`pool.go:121`).

### Two accounts under one login

They would **share the entry**, and the failure is silent and wrong, not merely
slow:

1. Same `AuthUser.Username` (from `users.username`, `internal/store/users.go:32-38`)
   → same `r.pools[...]` key → **account B's requests are served over account A's
   authenticated connection**, with A's password, on A's server. `Acquire`'s
   password argument is discarded once the entry exists (`registry.go:118-120`),
   so there is no error path — a user with two accounts would read mailbox A
   while the UI says B.
2. `CloseUser(username)` on logout closes both accounts' pool at once
   (`registry.go:196-207`, called from `internal/server/login.go:339`).

**Is the key correct if the same mailbox name exists on two servers?** Today the
key is only *accidentally* correct: the host is not part of it, but the host is a
process-wide constant, so username alone is a complete key for the single-server
configuration that exists. The moment a second server is configurable the key
becomes **wrong in two independent ways**: it ignores the server (two accounts on
different hosts collide) and it cannot distinguish two credentials for the same
server. The minimally correct key is `(accountID)` or `(host, username)` — and
because `Pool` bakes in username *and* password at construction
(`pool.go:113-124`), the fix is a key change plus a re-key of `CloseUser`,
`evictIdle`, and `PoolCloser` (`internal/server/auth.go:55-59`).

---

## 2. Pool sizing — "accounts" already exists and means *users*

Postgres (and SQLite) backend: `internal/storage/postgres.go:20-32` opens **one**
pgx pool shared by store, session and cache repositories.

`internal/store/store.go`:

- `PoolLimits(numAccounts, explicitMax, explicitMin)` (`:69-85`):
  `max = min(BasePoolConns(4) + ConnsPerAccount(2) * accounts, MaxDerivedConns(40))`,
  `min = accounts` (clamped, and by explicit values). Constants at `:32-46`.
- `poolLimitsFrom(cfg, numAccounts)` (`:150-153`) is the thin wrapper.
- `OpenWithConfig` (`:111-145`) sizes from `cfg.NumAccounts` when known; the app
  passes **zero**, so it counts the `users` table once — `countAccounts` is
  literally `SELECT count(*) FROM users` (`:186-194`) — and closes/reopens the
  pool one time if the count moved the limits (`:128-138`).
- `cmd/webmail/main.go:83-91` passes only `DSN/MaxConns/MinConns`, i.e.
  `NumAccounts` is always 0 in production → the users-table count decides.

**So "account" in the pool derivation means "user", and per-user demand is
already fanned out over folder syncs, list reads, part reads, search and drafts.**
With 2 accounts per user the derivation under-counts demand by ~2× (the cap of 40
absorbs small installs; a 15-user instance would already sit at
`4 + 2*30 = 64 → 40` and simply hit the ceiling). The mismatch is also *between*
layers: IMAP already budgets **per user** (3 conns), while Postgres budgets **per
user** too — neither has an account dimension, so no code needs to be "fixed",
but the *meaning* of both derivations changes.

---

## 3. IDLE / realtime — per-user cap of 2, **no global cap**, and watchers are outside the registry budget

`internal/server/realtime_lifecycle.go`:

- `DefaultMaxWatchersPerUser = 2` (`:46`), wired explicitly in
  `cmd/webmail/main.go:124-133`. `maxWatchers` is stored at `:95,138-146`.
- What bounds watchers is **only** that per-user cap. `WatcherManager` holds
  `users map[string]*realtimeUser` (`:101-102`), each with
  `watchers map[string]*watcherEntry` (`:107-110`); `ensureWatchedLocked` pins
  INBOX then the requested folder (`:223-233`), and `watchLocked` refuses the
  requested folder once `len(u.watchers) >= m.maxWatchers` (`:247-254`). There is
  **no process-wide watcher cap, semaphore or total-connection accounting**
  anywhere in the file or in `main.go`. Total watchers = `users × 2`.
- **Past the cap:** the folder is simply left unwatched (same code path that a cap
  of 1 degenerates to) and the decision is logged at `debug` (`:247-254`). No
  eviction of a live watcher — eviction was removed because alternating tabs
  churned each other's IDLE sockets (`.scratch/webmail-v1.11/issues/11-*`,
  resolved; comment at `:236-241`).
- **Poll fallback per folder:** `AcquireFresh` returns `(started, watching)`
  (`:173-221`; `watching` computed at `:232`). `handleMailUpdates`
  (`internal/server/realtime.go:98-150`) reconciles when
  `started || !watching` (`:113`). So:
  - a **watched** folder reconciles once, when its watcher (re)starts — no
    per-poll sync, no hot loop on an immediate swap;
  - an **unwatched** folder (past the cap) reconciles on **every** poll, i.e.
    every 25 s re-arm (`defaultRealtimeTimeout = 25 * time.Second`,
    `realtime.go:24`) runs a full `SyncFolder` under `coldSyncTimeout` with the
    change-detection SKIP only when the sync reports no change
    (`realtime.go:152-172`). That is one IMAP lease + one index sync per unwatched
    folder per 25 s, per open tab. Pinned by
    `TestRealtimeReconcilesAFolderTheWatcherCapLeftUnwatched` (ticket 11).
- **Connection budget note (finding, contradicts the code comment):** the
  watcher builds its **own** `imap.Pool` of `MaxConns: 1`
  (`internal/imap/watcher.go:130-139`) and never touches `Registry`, so the
  comments claiming the cap "keeps them inside the pool registry's connection
  budget" (`realtime_lifecycle.go:17-18,45-47`; `main.go:120-123`) are only true
  in the accounting sense: per user the real IMAP connection count is
  **registry ≤3 + watchers ≤2 = ≤5**, and no component enforces that total.

### 2 accounts × 6 folders — what breaks first

1. **Watchers, immediately and by design:** still 2 live watchers for the whole
   user, because `users` and `watchers` are keyed by username/mailbox
   (`:182,243,260`) with no account dimension. Account B's INBOX and account A's
   INBOX are *the same map key* — so if the key were naively reused, account B
   would show A's IDLE events through A's private bus (`:186-188`). If instead
   watchers were re-keyed per account, the cap stays 2 **per user**, so 12
   folders → 10 unwatched folders, each reconciling every 25 s per tab. Raising
   the cap multiplies IDLE sockets (2 → 12 per user = 6× the sockets, each its own
   `Pool`, `watcher.go:130-139`), and each `Stop` can hold a goroutine up to
   `DefaultStopGrace = 5 s` (`watcher.go:38-44`, bounded since ticket 07).
2. **Second to break:** the per-folder poll fallback's IMAP cost — 10 unwatched
   folders × one lease each per poll, against a **3-connection** registry pool
   (`pool.go:16-25`) shared by both accounts (see §1), which is where queuing
   would first become visible (`Store.LogPoolStats`-style visibility exists for
   Postgres, not for the IMAP registry — that is a gap to watch).
3. **Third:** the `(user_id, mailbox)` cache/index keys and the `singleFlight`
   key `syncKey{userID, mailbox}` (`internal/server/syncflight.go:9-14`) make
   account A's INBOX and account B's INBOX the same cache row and the same
   in-flight sync. Two servers with an INBOX is the normal case, so this is a
   guaranteed collision, not an edge case.

---

## 4. Per-request auth cost — 3 reads + a conditional write, all global-per-session

`internal/server/auth.go`, `requireAuth` → `loadUser` (`:196-243`):

| step | line | store round trip |
|---|---|---|
| session load | `:208` `c.Sessions.Get` | 1 SELECT (`internal/session/session.go:97-110`) |
| absolute-expiry check | — | none; both stores filter expiry in SQL (comment `:211-213`) |
| idle-expiry check | `:217-220` | none unless expired (then 1 DELETE) |
| password unwrap | `:222` `Vault.Decrypt` | **0** — AES-GCM local (`internal/session/vault.go`) |
| user load | `:229` `c.Users.GetUser` | 1 SELECT (`internal/store/users.go:32-38`) |
| session touch | `:240` → `touchSession` (`:257-267`) | **conditional** UPDATE, skipped when `now.Sub(sess.LastSeen) < sessionTouchInterval` |
| settings load | `:241` `applyUserSettings` → `GetUserSettings` (`internal/server/settings.go:209-231`) | 1 SELECT (`internal/store/settings.go:52`) |

`sessionTouchInterval = time.Minute` (`auth.go:245-251`) — the recently added
interval. Measured result recorded in
`.scratch/webmail-v1.11/issues/10-auth-round-trips.md` (Resolution): **4
statements on a touch request, 3 otherwise** (session, user, settings; +
`last_seen` UPDATE outside the minute). No settings memoisation was added
(below the two-read threshold).

Nothing here is per-account: the resolved identity is
`AuthUser{ID, Username, Password, SessionID, CSRFToken, …}` (`auth.go:141-172`),
i.e. **one username + one password per request**, and the "mailbox" the request
targets is a **request parameter**, not session state — `?folder=` with
`const defaultFolder = "INBOX"` (`internal/server/folders.go:95`; parsed in
`realtime.go:84-91`, `login.go:265-274`). So multi-account means either N
lookups/decrypts per request or a session holding a credential per account; the
vault binding is the user id (`auth.go:222`,
`strconv.FormatInt(sess.UserID, 10)`), so per-account envelopes would need a
different binding or a per-account row.

---

## 5. Session model — bound to a user, not to a mailbox or a server

`internal/session/session.go:36-50` (`Session`): `ID, UserID,
EncryptedPassword, KeyID, CSRFToken, IP, UserAgent, CreatedAt, LastSeen,
ExpiresAt`. There is **no account, mailbox, folder or server column**, and the
server-side "current folder" does not exist either (it is a query parameter,
§4). `sessions` PK is `id`, with `user_id` as a plain column
(`session.go:56-77`).

What would have to become "current account": either a `session.account_id` (a
per-session selection — wrong shape for two simultaneously open tabs) or
an `accounts` table with `sessions`/`AuthUser` carrying a set of credentials and
the request naming which one (via `?account=` alongside `?folder=`). The latter
matches how `folder` already works and needs no new session state, but it edits
every `MessageQuery`-shaped struct (`Username/Password` pairs, e.g.
`cache_messages.go:196,221`) or adds an account id to them.

**`keepID` / session cap:** `CapSessionsPerUser(ctx, userID, max, keepID)`
(`session.go:136-158`, SQLite twin `internal/storage/sqlite/session.go`) deletes
`WHERE user_id = $1` keeping the named row. `keepID` exists so the just-created
session survives the eviction (ticket 05); it is a **session** id, and the cap
counts **sessions per user**, so it does not care about accounts at all. Default
`defaultMaxSessionsPerUser = 5` (`auth.go:112-114`), enforced from
`internal/server/login.go:246-260`. Two accounts do not change the cap's meaning
— but they do mean 5 sessions is now 5 sessions over N mailboxes, so the cap
value, not its key, is the question, and it is genuinely account-agnostic
(no change required).

---

## 6. Concurrency — one lock still spans a connection, and it is not the realtime manager

- **Fixed since ticket 07:** the realtime manager no longer stops watchers under
  its mutex — `stopWatchers` runs after the lock is released
  (`realtime_lifecycle.go:284-296`), and the victims are collected under the lock
  (`takeWatcherLocked` `:275-282`, `takeUserLocked` `:370-383`). `watchLocked`
  still builds and `Start`s a watcher **under** `m.mu` (`:256-264`), but
  `NewWatcher`/`Start` do no I/O (lazy dial: `watcher.go:126-139`,
  `Start` `:145-154`), so no socket is held under the lock. `expire`,
  `StopUser` and `Close` (`:340-397`) also collect-then-stop.
- **Still a lock across a connection:** `internal/managesieve/manager.go:16-22,
  53-79` — one **global** `sync.Mutex` serialises a NOOP probe *and* a Dial, so a
  first-use sieve dial blocks every other account's filter page. Low traffic
  today; with N accounts the contention multiplies by N per user and the comment
  at `:16-22` already admits the cost.
- **Per-user mutexes keyed by username:** `pool_drafts.go:51-52,104-114` and
  `pool_sent.go:55-56,84-93` (`locks map[string]*sync.Mutex`). Two accounts under
  one login would serialise on the *same* mutex — correct but per-user, not
  per-account; these locks are held across the IMAP append/copy, so N accounts
  multiply the hold count by N on one shared key.
- **Postgres pool** is global and sized per user (§2); doubling accounts doubles
  acquire pressure with no change to `MaxConns` — the failure mode is acquire
  wait, which is observable only via `Store.LogPoolStats` at `debug`
  (`internal/store/store.go:199+`, AGENTS.md note).
- The IMAP registry's own `r.mu` (`registry.go:50`) is held only around map
  bookkeeping and the (I/O-free) `NewPool` (`:198-208`) — no connection I/O under
  it. Good.

Net: N accounts does not multiply *lock* hazards much (the two that matter are
managesieve's global dial lock and the per-username draft/sent mutexes), but it
does multiply **connection** demand 2× against budgets that were derived per
user: registry 3 (shared/colliding key today), watchers 2 (shared key today),
Postgres `4 + 2·users`.

---

## Assets a multi-account change must re-key (runtime view)

| cache / registry | key today | collides for 2 accounts? |
|---|---|---|
| `imap.Registry.pools` (`registry.go:51,154,205`) | `username` | **yes — silently serves the wrong mailbox** |
| `Registry.CloseUser`/`evictIdle` (`:196-207,222-250`) | `username` | yes |
| `WatcherManager.users` / `.watchers` (`realtime_lifecycle.go:101-110,182,243,260`) | `username` / `mailbox` | **yes — cross-account IDLE events** |
| private update bus per user (`:186-188`) | `username` | yes |
| `singleFlight.runs` (`syncflight.go:9-14,41-43`) | `{userID, mailbox}` | **yes** |
| managesieve `Manager.conns` (`manager.go:26,70-79`) | `username` | **yes — wrong server's sieve script edited** |
| `addressbook.cache` contacts/paths (`addressbook/cache.go:17-23,52-103`) | `username` | **yes — wrong address book** |
| per-user mutexes (`pool_drafts.go:52`, `pool_sent.go:56`) | `username` | no (over-serialised) |
| `syncKey`-adjacent message cache tables (`(user_id, mailbox)`) | user + mailbox name | **yes** (storage half; `.scratch/webmail-v1.11/backlog.md:73-82`) |

## Verification limits / open questions

- **Unverifiable here:** no mail server, no Postgres cluster, and no running app
  in this VM, so every number above is read from code, not measured. The 4-vs-3
  statement count is the repo's own recorded measurement
  (`.scratch/webmail-v1.11/issues/10-…:96-100`), not re-traced by me.
- The backlog note's claim that `defaultMaxSessionsPerUser`/`keepID` is one of
  the "single-account assumptions a multi-account design would overturn"
  (`.scratch/webmail-v1.11/backlog.md:28-32`) **does not hold under re-read**: the
  cap is per `user_id` and account-agnostic (§5). Its claim about `Registry`
  pooling and per-request auth does hold, and its claim that watchers are
  "per-user" holds — but the note omits the sharpest finding here, that a second
  account would be served **silently over the first account's connection**,
  because `Acquire` discards the password after pool creation
  (`registry.go:118-120`).
- Not investigated (out of scope, other lanes): SMTP submission identity,
  CalDAV/CardDAV per-account endpoints, drafts/sent delegation, and the storage
  schema keys beyond `(user_id, mailbox)`.
