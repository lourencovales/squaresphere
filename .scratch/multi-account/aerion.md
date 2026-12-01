# Aerion: how multiple email accounts are modelled

Clone: `/home/claude/aerion`, commit `7f50a6260905c31099033bdaad01d1e74456d895`
("Update issue contributors", 2026-11-03, `git log -1`; shallow `--depth 1`).

## 1. Stack and shape

- **Wails** desktop app: Go 1.25 backend (`go.mod: module github.com/hkdb/aerion`) + Svelte 5 (runes: `$state`, `$derived`) frontend bundled with Vite. `wails.json` present; bindings generated into `frontend/wailsjs/` and imported by components (e.g. `frontend/src/App.svelte:41-44`).
- Local-first, **one process per user**, SQLite on the local disk. `internal/database/database.go:60`:
  `dsn := "file:%s?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)&..."`
- Protocol work is done in-process: `emersion/go-imap/v2` (IMAP client + IDLE), `emersion/go-smtp`-style SMTP client, go-webdav (CardDAV/CalDAV), plus an extensions system (`extensions/calendar`, `extensions/contacts`, each with its own DB store).
- Layering: `app/` = Wails-bound façade (`app.App`, `app.ComposerApp`) → `internal/<domain>/store.go` (SQL) + service (pool/scheduler/engine) → `frontend/src/lib/stores/*.svelte.ts` (reactive client cache of backend state, kept in sync by Wails events like `sync:progress`, `folders:countsChanged`). No HTTP API; the transport is Wails IPC.

So state lives in **one SQLite file per installation** (all accounts in one DB, no per-account DBs, no server), with an in-memory frontend mirror.

## 2. Multi-account data model

`internal/database/migrations.go` v1 (`migrations.go:13-190`) defines a completely flat, account-id-keyed schema. Every mail-shaped table carries `account_id` directly, and folders/messages are `ON DELETE CASCADE` off it:

- `accounts` (`migrations.go:15-40`): `id TEXT PRIMARY KEY`, `name`, `email TEXT NOT NULL UNIQUE`, IMAP host/port/security, SMTP host/port/security, `auth_type` ('password'|'oauth2'), `username`, `enabled`, `order_index`, `sync_period_days`.
- `identities` (`migrations.go:47-59`): `account_id TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE`, `email`, `name`, `is_default`, `signature_html/text`, `order_index`. Index `idx_identities_account`.
- `folders` (`migrations.go:62-86`): `account_id` FK + `UNIQUE(account_id, path)`, IMAP state (`uid_validity`, `uid_next`, `highest_mod_seq`), denormalized `total_count`/`unread_count`, `last_sync`.
- `messages` (`migrations.go:89-140`): both `account_id` **and** `folder_id` FKs (account_id is denormalized onto messages, not derived via a join), `UNIQUE(folder_id, uid)`, plus `idx_messages_account`.
- `attachments` FK off `messages`; `drafts` (`migrations.go:159-176`) FK off `accounts` and optionally `identities(id)`.
- `oauth_tokens` (`migrations.go:334-341`): `account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE` — one token row per account.

`accounts` grows by `ALTER TABLE` over ~45 migrations (account-scoped settings accumulate in the table rather than in a settings blob): `sync_interval` (v?, `migrations.go:368`), `color` (`:376`), `sync_all_folders`/`sync_folders_enabled` (`:696,:702`), `shared_mailbox_parent_id` (`:706`), `no_outgoing_server` + `smtp_username` + `encrypted_smtp_password` (`:1267-1272`), `reply_forward_identity_id` (`:1286`), per-account auth-mechanism overrides `imap_auth_mechanism`/`smtp_auth_mechanism` (`:1325,:1337`), `imap_require_id` (`:1357`).

Go mirror: `internal/account/model.go:40` `type Account struct` (flat struct, ~60 fields, IMAP+SMTP+policy+color+sync cadence all on the account), `model.go:163` `type Identity struct`. Note `internal/account/model.go:98`: `Color string // Hex color for account identification in unified inbox` — the account carries UI presentation data because the UI must disambiguate senders across accounts.

**Shared mailboxes are modelled as sibling accounts**, not as a nested/dependent entity: `Account.SharedMailboxParentID` (`model.go:46`) points at the delegate account, and `account.Store.ListChildren(parentID)` (`internal/account/store.go:305-316`) queries `WHERE shared_mailbox_parent_id = ?`. Composer then borrows the parent's credentials (`app/compose.go:397-398`). So "account" is the sole multi-tenancy axis for mail data; delegation is a self-reference on that same axis.

`enabled`, `order_index`, `sync_interval=0` (manual-only) are the only per-account liveness/cadence controls.

## 3. Credentials

Two-tier, per-account-id keyed, entirely local:

1. OS keychain via `zalando/go-keyring`, service name `"aerion"`, key = account id: `internal/keyring/keyring.go:16-30` (`gokeyring.Set(serviceName, accountID, password)`), OAuth uses `accountID+":access_token"` / `":refresh_token"` (`keyring.go:56-83`).
2. Fallback when no keyring (headless/Linux without secret service): AES-256-GCM in the same SQLite DB, key derived by PBKDF2 (100k iters, SHA-256) from a device key file `device.key` in the app data dir — `internal/crypto/crypto.go:26-45`, `internal/credentials/store.go:14-56`. Passwords land in `accounts.encrypted_password` (`migrations.go:191`), SMTP-only password in `accounts.encrypted_smtp_password` (`:1272`), OAuth fallback in `accounts.encrypted_access_token/refresh_token` (`:344-345`).

`credentials.Store` (`internal/credentials/store.go`) is the abstraction: `SetPassword/GetPassword(accountID, ...)`, try keyring then DB. Credentials are resolved lazily per connection attempt, never held as a long-lived per-account session object: `app/compose.go:142-182` `getIMAPCredentials(ctx, accountID)` reads the `accounts` row, then either `getValidOAuthToken(accountID)` (refresh-if-expiring) or `credStore.GetPassword(accountID)`, and returns a fresh `imap.ClientConfig`. The pool and the IDLE manager both take exactly this closure (`internal/imap/pool.go:104-105` `getCredentials func(accountID string) (*ClientConfig, error)`; `internal/imap/idle.go:487`). OAuth refresh serialization is not visible in the pool — each caller refreshes independently (see open questions).

## 4. Connections / sync — bounding cost across N accounts

Three independent per-account resources, all keyed by account id, **all unbounded in aggregate**:

**(a) IMAP connection pool — per-account only.** `internal/imap/pool.go:91-105`:
```go
connections map[string][]*PooledConnection // accountID -> connections
pending map[string]int
createGate map[string]chan struct{}
```
`PoolConfig.MaxConnections` is documented as "maximum number of connections per account" (`pool.go:41`), default 4, with the rationale inline: "up to 3 body fetches + header/STATUS work; IDLE holds a 5th outside the pool. Provider limits (Gmail ~15, Dovecot default 10) are shared across every client on the account" (`pool.go:57`). `IdleTimeout: 15 * time.Minute` ("longer than a typical scheduler interval so passes reuse logins"), `WaiterTimeout: 2 * time.Minute`. Admission: `len(connections[accountID])+pending[accountID] >= MaxConnections` (`pool.go:178`), with `pending` reserved under the mutex *before* the unlock-and-connect so concurrent acquisitions cannot overshoot. Health = `NOOP` (`pool.go:66-79`).

**(b) Login (not just connection) throttle, per account.** `createConcurrency = 2` (`pool.go:196-201`) bounds simultaneous logins per account because Gmail slow-walks a burst: "four logins within ~2 s were fine, the fifth was slow-walked". This is a provider-rate-limit defence, per account, not a global one.

**(c) One IDLE connection per enabled account, outside the pool.** `internal/imap/idle.go:485-502` `IdleManager{ connections map[string]*IdleConnection }`; started for *every* enabled account at boot (`app/background.go:83-96`) regardless of `sync_interval`. Per-connection: `IdleTimeout: 10 * time.Minute` re-cycle (RFC 2177 says < 29 min), exponential reconnect backoff 1 s → 5 min, max 10 attempts (`idle.go:44-57`).

**(d) Periodic sync scheduler = one goroutine per due account.** `internal/sync/scheduler.go:32-60` `Scheduler{ syncing map[string]bool, syncCancels map[string]context.CancelFunc }`; the loop wakes every minute (`checkInterval = 1 * time.Minute`), lists all accounts, and for each one that is `Enabled`, has `SyncInterval > 0`, is due by comparing INBOX `last_sync` against its own interval, and is not currently syncing, does `go s.syncAccountInbox(acc)` (`scheduler.go:162-201`). There is **no semaphore across accounts** — N due accounts ⇒ N concurrent syncs, each holding up to MaxConnections. Each sync gets a 30-minute timeout and a per-account cancel func (`scheduler.go:249-260` region), and `syncCancels` backs the user-facing per-account cancel.

**(e) Per-account fetch/body gates inside the engine.** `internal/sync/bodygate.go:8-15` `bodyFetchConcurrency = 3` — "how many background body fetches may run per account", implemented as a per-account counting semaphore (`accountGate`). Folder-level mutual exclusion via `internal/sync/folderlock.go`. Sync is time-windowed per account (`accounts.sync_period_days`, default 30).

**Net resource model:** per enabled account ≈ 1 IDLE socket + up to 4 pooled sockets + up to 3 concurrent body fetches + up to 2 in-flight logins; plus 1 scheduler goroutine per due account and 1 IDLE goroutine per enabled account. Nothing in the code caps the number of accounts, and there is no global connection ceiling — the only documented scaling assumption is the reverse one (per-account stays under the provider's own cap). Manual-only accounts (`sync_interval = 0`) opt out of (d) but still get (c).

## 5. Identity / sending selection

- Identities live in `identities` with `account_id`, `is_default`, `order_index`; CRUD in `internal/account/store.go:537-750` (`GetIdentities`, `SetDefaultIdentity`).
- Reply/forward From is chosen by `selectReplyFromIdentity` (`app/compose.go:996-1020`): prefer **the identity the original mail was addressed to** (To/Cc/Bcc match, case-insensitive) so a reply leaves from the alias that received it; then `IsDefault`; then `identities[0]`; nil only if none. Covered by `app/reply_identity_test.go:13-45`.
- There is a per-account override `accounts.reply_forward_identity_id` (`migrations.go:1286`) for pinning reply/forward From.
- New-message From is a frontend dropdown fed by `GetAllAccountIdentities()` (all accounts with identities in one call, `app/account.go:348`) / `GetIdentities(accountID)`; the composer's account is part of the draft (`drafts.account_id`, `drafts.identity_id`).
- Sending is account-scoped: `accounts.no_outgoing_server` hides a receive-only account **and its identities** from the From dropdown (`internal/account/model.go:78-84`), and SMTP can use separate creds (`smtp_username` + its own keyring-stored password, effective mechanism falling back to the IMAP one).
- Per-account crypto policy is per identity-bearing account: `smime_default_cert_id`, `pgp_default_key_id`, sign/encrypt policies on `accounts` (`migrations.go:572-586, 666-668`).

## 6. UI: switcher *and* unified inbox — and there is no "current account" object

Both, and neither is a mode flag at the top of the tree.

- Sidebar renders a **Unified Inbox section** (All Inboxes) followed by one `AccountSection` per account, each with its own folder tree: `frontend/src/lib/components/sidebar/Sidebar.svelte:3-5, 296-330` (`AccountSection.svelte`, `UnifiedInboxSection.svelte`), flat nav list of `type: 'unified' | 'unified-account' | 'account-header' | 'folder'` (`Sidebar.svelte:24-32`). Accounts are collapsible/expandable with persisted state (`uiState.svelte.ts:20` `expandedAccounts`).
- **Selection is a (accountId, folderId) pair, with the unified inbox encoded as a sentinel account id.** `frontend/src/lib/stores/accounts.svelte.ts:33-37` `selectedFolder = $state<SelectedFolder | null>({accountId, folderId, folderPath, folderName})`. The unified view is literally `accountId === 'unified' && folderId === 'inbox'` (`frontend/src/lib/components/list/MessageList.svelte:428`), and caches are keyed `"accountId:folderId"` with `"unified:inbox"` for the merged view (`MessageList.svelte:6`). So there is no `currentAccountId` in a store — views scope by the selected folder tuple, and the unified view is a degenerate folder.
- Because of that encoding, the message list has to special-case it: "For unified view, use real folderId and accountId from conversation data" (`MessageList.svelte:431, 874`) — each conversation row carries its own `accountId`, `accountName`, `accountColor` from the backend.
- Backend side: unified inbox is a **single SQL query with an INNER JOIN to `accounts` filtered on `a.enabled = 1`**, grouping per `(thread, account)` and returning the owning account's id/name/color: `internal/message/store.go:113-160`:
  `INNER JOIN folders f ON m.folder_id = f.id AND f.folder_type = 'inbox'` / `INNER JOIN accounts a ON f.account_id = a.id AND a.enabled = 1` / `GROUP BY COALESCE(m.thread_id, m.id), a.id`. Threads are **not merged across accounts** — the group key includes `a.id`. Counts (`GetUnifiedInboxUnreadCount`), search (`SearchConversationsUnifiedInbox`, `internal/message/store.go:2478`) and the unified-only "can't sync unified directly" guard (`MessageList.svelte:525`) follow the same model.
- Sync UI is per account (`syncProgress` keyed accountId → folderId, `accounts.svelte.ts:44-46`), and sync-all iterates accounts sequentially (`app/sync.go:356-443`), with the frontend shielding not-yet-started accounts from spurious progress clears (`accounts.svelte.ts:50-57`).

## 7. Explicit limits / caps / scaling assumptions

Searched for caps: **no limit on number of accounts anywhere** (no `MAX_ACCOUNTS`, no account count validation in `app/account.go`/`account.Store.Create`). What is documented is all per-account, all defensive against *provider* limits:

- `MaxConnections: 4` per account + the comment citing Gmail ~15 / Dovecot 10 shared limits (`pool.go:57`).
- `createConcurrency = 2` logins per account, empirically derived from Gmail slow-walking (`pool.go:196-201`).
- `bodyFetchConcurrency = 3` per account (`bodygate.go:8-15`).
- IDLE re-cycle 10 min < RFC-recommended 29 min (`idle.go:47`); reconnect backoff capped 5 min, 10 attempts.
- 30-minute sync timeout (`scheduler.go:~250`), 2-minute pool waiter timeout, 15-minute pool idle timeout.
- 8 canned account colors, auto-assigned by rotation + `order_index` for manual ordering (`internal/account/store.go:16-26`).
- README feature list is one line: "Multiple Accounts" (`README.md:48`) — no stated N, no documented scaling target, no perf claims. **Unknown/unstated**: any intended maximum account count, and behaviour of unified inbox at large N (it is one unindexed-across-accounts `GROUP BY` over all messages in all inbox folders, paged by `LIMIT/OFFSET`).

## 8. Where aerion deliberately does *not* support multiple accounts

I found **no** deliberate multi-account gaps in this tree, and no `TODO`/`FIXME` about multi-account in `internal/imap`, `internal/sync`, `internal/credentials`, or `app/account.go`. What exists is scoped *subsets*, each named:

- **Shared mailboxes** are modelled as sibling `accounts` rows delegating credentials to a parent (`shared_mailbox_parent_id`), i.e. a second axis layered on top of accounts rather than a nested entity.
- **Receive-only accounts** (`no_outgoing_server`) are excluded from the From dropdown by design (`model.go:78-84`, `migrations.go:1267`).
- **Unified inbox is inbox-folders-only** and does not merge threads across accounts (join is `f.folder_type = 'inbox'`, group key includes `a.id`) — a deliberate scoping, not a bug flag; there is no "unified starred/all-mail/sent" equivalent in the query set.
- Nothing multi-*user*: the schema has no user/tenant column at all. Multi-account here = many accounts for the one local human, which is the structural difference from our repo.

No issue tracker is in the clone (shallow, no `.github` issue export), so any open upstream issues about multi-account support are **not verifiable from this checkout** — flagging as unknown rather than guessing.

## 9. Transferability to a server-rendered multi-tenant Go webmail with a shared DB

Our repo for contrast (from `/home/claude/webmail`): Postgres/SQLite via `migrations/{postgres,sqlite}`, `users` → `sessions` (the session row *is* the password vault: `encrypted_password bytea`, `key_id`; `migrations/postgres/0001_init.sql:17-30`), `mailbox_index`/`envelope_cache` keyed `(user_id, mailbox, ...)`. There is no `accounts` table, and `migrations/postgres/0006_identities.sql:1-5` states the position explicitly: "an identity selects only the address a message is sent as, **so multi-account stays out of scope**". One credential set per user, derived from the login session.

### Transfers well (mechanism is account-keyed and stateless enough)

1. **Flat `account_id` on every mail table + `ON DELETE CASCADE`.** Straight port; becomes `account_id` FK to a new `accounts(user_id, ...)` table, with the composite-key discipline we already use turning into `(account_id, mailbox, uidvalidity, uid)`. Our `mailbox_index`/`envelope_cache` composite keys generalise cleanly.
2. **Unified inbox as a SQL join over `accounts` with `enabled = 1` and a per-message account identity in the projection** (`internal/message/store.go:113-160`). This is the single most transferable idea-shaped piece: *views are queries over the account set, not a mode switch*. We would render account name/colour per row from the projection, exactly as aerion does.
3. **Identity selection as a pure function over (identities, message)** — `selectReplyFromIdentity` (`app/compose.go:996-1020`) has no local-first dependency at all: it is a deterministic preference order (addressed-to alias → default → first). Directly reusable, and it composes with our existing `identities` table (already `UNIQUE (user_id, address)`).
4. **Selection-as-sentinel (`accountId = 'unified'`)** maps well onto server-rendered URLs: `/mail/unified/inbox` vs `/mail/{accountID}/{folder}` — one route shape, one query switch, no client-side "current account" store to keep coherent. Cheap to adopt; it also avoids a server-side session field that would need invalidation when an account is deleted.
5. **Per-account connection admission control with the two-phase `pending` reservation before connecting** (`pool.go:170-200`) — a correct concurrency pattern for any shared resource; for us it becomes per-(user,account) pool with a global ceiling.

### Does not transfer / depends on local-first, single-user assumptions

1. **OS keychain per account id** (`internal/keyring/keyring.go`) — dead on a server. Also the fallback (`device.key` + PBKDF2 in the app data dir, `internal/crypto/crypto.go`) is per-installation, not per-tenant: every tenant's secrets would share one device key. Our vault model (`sessions.encrypted_password` + `key_id` naming a vault key) is the correct analogue and should be extended to `accounts.encrypted_password` + `key_id` per row, with envelope encryption + rotation, not aerion's single device key.
2. **"One process per user, therefore N accounts = N connections"** — the entire bound on resources is *implicit* in "one human runs this". There is no global connection ceiling, no cross-account scheduler semaphore, and no fairness; N due accounts spawn N goroutines each with up to 4 sockets. On a multi-tenant server with hundreds of tenants × several accounts, that model is a thundering-herd DoS against shared upstream servers and exhausts our own fd budget. **This is the least transferable thing in the repo**: the per-account caps are necessary but nowhere near sufficient; we need a *global* pool/queue with per-upstream-host budgets.
3. **One IDLE connection held open per enabled account, forever** (`app/background.go:83-96`, `idle.go:485-502`) — 1 socket + 1 goroutine per account × per process. Unsustainable for us; a server must use a shared, bounded polling/IDLE-fanout scheduler with admission control and eviction, and probably drop IDLE to short-lived polling per mailbox.
4. **Frontend-held cache as the authoritative UI state** (`accounts.svelte.ts` mirroring backend, Wails events, `syncProgress` maps) — no analogue in server-rendered HTML; replaced by per-request queries. The *eventual consistency* problem aerion solves with event listeners (e.g. "shield not-yet-started accounts from spurious progress clears", `accounts.svelte.ts:50-57`) simply does not exist for us, which is a simplification.
5. **Per-account sync cadence as a column the UI tunes per user** (`sync_interval`, `sync_period_days`) — fine as data, but a server must treat it as a *scheduling hint* aggregated with fairness, not as "spawn a goroutine at this interval".
6. **`shared_mailbox_parent_id` credential borrowing** (`app/compose.go:397-398`): the pattern (delegate account reads parent's credentials) transfers as a concept, but it presumes the operator holds the parent's password locally; on a server this becomes delegated OAuth/impersonation scopes with per-parent consent, i.e. an auth-model change, not a schema copy.
7. **Account `color`/`order_index` as UI disambiguation data on the account row** — trivially transferable, but note it only exists *because* the unified view mixes accounts; if we adopt unified inbox we should adopt this too (or derive colour deterministically).

### Practical read for our repo

Adopt (2), (3), (4), (5) and the flat-`account_id` schema; **do not** copy (1) or the resource model in (2)/(3) of the non-transferable list. The decisive design change is that our per-account limits must be complemented by a global, server-owned scheduler with per-upstream-host budgets — aerion has no such component because it never needed one, and its absence is the main reason its architecture is not directly portable.
