# Multi-account feasibility: data model and storage layer (READ-ONLY recon)

Scope: read-only. Every claim below cites file:line in the repo at `/home/claude/webmail`.
No migrations, code, or config were modified. Repo-side scratch notes were intentionally
not written (the task is read-only); this file is the artifact.

---

## 1. Vocabulary (GLOSSARY.md)

| Concept | Project term | Evidence |
| --- | --- | --- |
| The `users` row | **User** — "the owner that sessions and cached mail belong to" | `internal/store/users.go:8-11`; table `users` (`migrations/postgres/0001_init.sql:9-13`) |
| A login | **Session** ("The server-side record identified by an HttpOnly cookie that holds the authenticated user and their password vault"). Login itself is "login", used only for rate-limit keys (`login:ip:…`). | `GLOSSARY.md` §Credentials and sessions; `internal/server/login.go:452` |
| A mail identity | **Identity** — "A per-user send-as record (display name, From address, optional Reply-To) that supplies the outgoing headers; **it never carries a second mail credential**." Explicitly `_Avoid_: alias, persona, account, profile`. | `GLOSSARY.md` §Identities and address book; `migrations/postgres/0006_identities.sql:1-8` |
| A mailbox | **Mailbox** (folder) with a **Mailbox index** row per mailbox; also **Envelope cache**, **UID** | `GLOSSARY.md` §Sync and cache; `internal/cache/index.go:31` |
| "An external mail account" | **No term exists.** The closest word, "account", is (a) an *Avoid* alias for Identity, and (b) used loosely in code comments for "the IMAP account behind the one configured server" (`internal/imap/pool.go:17`, `internal/imap/quota.go:10`, `internal/imap/sent.go:10`). The plan of record explicitly excludes the concept. | `GLOSSARY.md` (Identity entry); `docs/adr/0017-v1.5-interaction-model.md:156` — "**Unified inbox / multi-account.** Out of scope: one IMAP account per session; identities are send-as only." |

The earlier recon's claim is **confirmed**: "Account" exists in the glossary only as an
*Avoid* alias for Identity. There is no vocabulary slot for a second mail credential.

Two places *do* use "account" as a measurable noun, and both mean "one user row =
one mail account":
- `internal/store/store.go:179-181` — `countAccounts` comments "The users table **is the
  account register** — store.EnsureUser inserts the row on first login — so its row count
  is the quantity the read path fans out over."
- `internal/store/store.go:197` — log field `"accounts", accounts` (pool sizing).

That naming is a hazard for the new feature: the plan would need to introduce "account"
as a first-class term, which collides with the glossary's *Avoid* list for Identity and
with `countAccounts`.

---

## 2. Schema inventory (both dialects)

Dialects are kept in lockstep by `migrations/schema_test.go` (parses DDL, compares tables,
columns, PKs, indexes, nullability, FK delete actions; only SQLite-only exception is
`sqlite/0008_envelope_fts.sql`, documented at `migrations/schema_test.go:1-20` and
`migrations/sqlite/0008_envelope_fts.sql:125-130`). Any new migration must land in both sets.

| Table | Key columns | FK | Needs an account dimension? |
| --- | --- | --- | --- |
| `users` | `id` PK (identity); `username` UNIQUE | — | **No — it must stay the person.** Today it is also the mail account (created from the IMAP login). Becomes the parent of `accounts`. |
| `accounts` (does not exist) | — | — | The new table: `id`, `user_id` FK, host/port/tls per protocol, label. |
| `sessions` | `id` PK (random text) | `user_id` → users CASCADE | **Yes, and more than a column.** `sessions.encrypted_password` + `key_id` *are the vault* — one mail password per session row (`0001_init.sql:18-30`). Multi-account needs N secrets per user, i.e. a per-account vault table (or N session rows, which changes what a session means). |
| `mailbox_index` | PK `(user_id, mailbox)` | `user_id` CASCADE | **Yes.** `(user_id, mailbox)` is the de-facto mailbox identity today (`0001_init.sql:35-47`; `internal/cache/index.go:76-106`). Two servers both offering `INBOX` collide. |
| `envelope_cache` | PK `(user_id, mailbox, uidvalidity, uid)` | `user_id` CASCADE | **Yes.** Same collision: UIDVALIDITY is only comparable within one server; `(user, INBOX)` from two servers would overwrite each other's rows and the sync ladder would see spurious "UIDVALIDITY changed → wipe". |
| `message_render` | PK `(user_id, mailbox, uidvalidity, uid, sanitize_version, images_allowed)` | `user_id` CASCADE | **Yes** (same key). `0004_message_render.sql:13-28`. |
| `identities` | `id` PK; `UNIQUE (user_id, address)` | `user_id` CASCADE | **Yes, semantically**: an identity must know which account sends it, since SMTP auth would come from that account. `0006_identities.sql:1-8` states "multi-account stays out of scope and nothing credential-shaped is stored here". |
| `user_settings` | `user_id` PK | `user_id` CASCADE | **No.** Genuinely user-scoped (page size, body pref, remote policy, timezone, density, dark mail). `0003_user_settings.sql`, `0008`, `0011`. |
| `calendar_prefs` | PK `(user_id, calendar_path)` | `user_id` CASCADE | **No**, but note the DAV credential assumption (see §5). `0007_calendar_prefs.sql`. |
| `rate_limit` | PK `(key, window_start)` | — | **No column change**, but the key text is built from `ip` + `username`, not a user id: `internal/server/login.go:452` — `"login:ip:" + ip + "|user:" + lower(username)`. Fine as long as a login is still one username. |
| `envelope_fts` (SQLite only, FTS5 virtual table) | shares `envelope_cache` **rowid** | triggers on envelope_cache | **No**, as long as `envelope_cache` keeps a unique rowid. `sqlite/0008_envelope_fts.sql:40-60`. Note the index is rowid-joined (`internal/storage/sqlite/cache.go`, `Search`), so an `account_id` in the envelope PK is invisible here. |
| `schema_migrations` | `version` PK | — | No (runner bookkeeping). `internal/store/migrate.go:23-40`. |

`users` PK column is `GENERATED ALWAYS AS IDENTITY` in Postgres and `INTEGER PRIMARY KEY`
(rowid alias) in SQLite; `identities.id` is likewise an identity column
(`migrations/postgres/0006_identities.sql:11-20`).

---

## 3. Credentials

**Where stored:** `sessions.encrypted_password` (bytea/BLOB) + `sessions.key_id`, sealed
with AES-256-GCM by `internal/session/vault.go` (package doc `vault.go:1-20`; layout and
versioning `vault.go:23-45`; `NewVault` `vault.go:74-118`). Per-*session*, not per-user:
every login mints a new row with its own ciphertext (`internal/server/login.go:199-235`,
`createSession` → `Vault.Encrypt(password, strconv.FormatInt(userID,10))`). The AAD binds
the user id, so an envelope cannot be relocated to another user's session (`vault.go:44-46`,
`ErrEmptyBinding` `vault.go:57-62`).

**Decrypt path:** `internal/server/auth.go:222`
`c.Vault.Decrypt(sess.EncryptedPassword, sess.KeyID, strconv.FormatInt(sess.UserID, 10))`
→ `AuthUser.Password` (`auth.go:139-146`), held in memory only.

**The server is global, not per user.** `internal/config/config.go:46-56` `Config` has one
`IMAP`, one `SMTP`, one `ManageSieve`, one `CardDAV`, one `CalDAV`. Nothing user-scoped:

```go
// internal/config/config.go:106-134
// IMAP configures the default IMAP server the webmail connects to.
type IMAP struct {
	Host     string `toml:"host"`
	Port     int    `toml:"port"`
	TLSMode  string `toml:"tls_mode"` // implicit, starttls, or none
	PoolSize int    `toml:"pool_size"`
}
type ManageSieve struct { Host string; Port int; TLSMode string }
// SMTP configures the submission server used to send mail.
type SMTP struct {
	Host string; Port int; StartTLS bool; Timeout Duration; DialTimeout Duration
}
```

The same host is wired once for auth, for the IMAP registry, for ManageSieve, for SMTP, and
for DAV: `cmd/webmail/main.go:101-102, 114, 126, 139, 178`. So identity = **(global host,
username, password)**; a "mail account" is the pair (global server, login name).

**Therefore the model is strictly 1:1 user ↔ mail server, and 1:1 session ↔ credential.**
Every consumer takes `(username, password)` from `AuthUser` and never a host:
`imap.Registry.Acquire(ctx, username, password)` (`internal/imap/registry.go:122`),
`Registry.CloseUser(username)` (`registry.go:152`), `WatcherFactory(username, password,
mailbox, bus)` (`internal/server/realtime_lifecycle.go:63-71`),
`s.filters.Save(ctx, user.Username, user.Password, …)` (`internal/server/filters.go:173`),
`s.sender.Send(ctx, user.Username, user.Password, out)` (`internal/server/calendar_invite.go:210`),
`s.calendar.ForUser(user.Username, user.Password)` (`internal/server/calendar.go:1678`),
`s.contacts.ForUser(user.Username, user.Password)` (`internal/server/contacts.go:479`).
`imap.Config` deliberately carries no credentials (`internal/imap/client.go:39-44`).

---

## 4. Mailbox identity and the "one server per user" assumptions

De-facto mailbox identity is **`(user_id, mailbox)`** — `mailbox_index` PK
(`0001_init.sql:45`), and every cache read/write is prefixed by it
(`internal/cache/index.go:76-140`, `internal/cache/envelopes.go:86-376`,
`internal/storage/sqlite/cache.go:28-457`). The message identity extends it with
`uidvalidity, uid`: `internal/cache/index.go:5` — "Envelope rows are keyed by
`(user_id, mailbox, uidvalidity, uid)` — never by …".

A UIDVALIDITY shared across *folders* of one server is fine and is what the ladder relies
on (`GLOSSARY.md` §Sync and cache: "valid only for one UIDVALIDITY"). A UIDVALIDITY shared
across *servers* is not: nothing in the schema or code distinguishes server A's `INBOX`
from server B's, so the two would share one `mailbox_index` row and one UIDVALIDITY space.

Places that explicitly assume one mail server per user:

1. **The user row is created from the IMAP login.** `internal/server/login.go:202`
   `s.auth.Users.EnsureUser(ctx, username)` after `s.auth.Auth.Authenticate(ctx, username,
   password)` (an IMAP LOGIN against the one global host — `internal/auth/auth.go:1-8`).
   `internal/store/users.go:16-30` upserts on `username` UNIQUE. So `users.username` *is* a
   mail login, and one human with two accounts today has two unrelated user rows.
2. **The IMAP pool registry is keyed by username alone**, one pool per user:
   `internal/imap/registry.go:44-46` — "Registry owns **at most one Pool per user**";
   `pools map[string]*entry` (`registry.go:55`), `getOrCreate(username, password)`
   (`registry.go:192`, `Acquire` ignores a later password: `registry.go:117-121`).
   Two accounts whose logins differ would get two pools — but both would dial the same
   global `cfg` host (`registry.go:87-91`, `NewRegistry(cfg, …)`).
3. **Pool sizing counts users as accounts**: `internal/store/store.go:179-191`
   `countAccounts` = `SELECT count(*) FROM users`, feeding `poolLimits`
   (`store.go:160-200`, log at `store.go:196-201`). With a second account per user this
   derivation silently under-sizes the pool.
4. **IDLE watchers are keyed user+mailbox and capped per user**:
   `internal/server/realtime_lifecycle.go:2-9` ("bounded set of imap.Watchers per user,
   keyed by user+mailbox … DefaultMaxWatchersPerUser (2) per user. INBOX is pinned"),
   `realtime_lifecycle.go:63-71, 89-91, 102-120`. Two accounts' INBOXes are one key.
5. **Render caches key on user + folder + UID + UIDVALIDITY**:
   `internal/server/message.go:496-507`
   `identity := userID \x00 folder \x00 uid \x00 uidvalidity` (in-memory,
   `internal/sanitize/cache.go:147-164`) and the persisted key
   `renderCacheKeyPersisted(user.ID, folder, uid, policy)` (`message.go:471`). Same collision
   as the envelope cache, in two layers.
6. **Draft marker is the account name**: `internal/imap/drafts.go:10-30` —
   `DraftMarkerHeader = "X-Webmail-Draft"`, "**Its value is the account name**"
   (`compose.go:209` passes `user.Username`). Harmless across servers (drafts live on each
   server) but worth stating: the marker is not per-account-unique by construction.
7. **Auth/DAV/filters use the session's single credential** for IMAP, SMTP, ManageSieve,
   CardDAV and CalDAV (`cmd/webmail/main.go:114, 139`; config comments
   `config.go:193-211`: "the session's mail credentials authenticate every request").
   So "account" cannot be introduced for IMAP alone without deciding what happens to DAV
   and Sieve, which have one server per user too.
8. **`GLOSSARY.md` Identity** — send-as only, "never carries a second mail credential";
   `docs/adr/0017-v1.5-interaction-model.md:156` records "one IMAP account per session" as
   an explicit non-goal.

---

## 5. Config model

`internal/config` has **no per-user, per-account, or table-driven server model** at all: no
`[]Account`, no map keyed by username, no DB-backed server lookup. The only lookups are the
five singletons quoted in §3 (`config.go:46-56`), validated once at startup
(`config.go:541-580`: `c.IMAP.Host` must be non-empty, `tls_mode` one of
implicit/starttls/none, `pool_size >= 1`, likewise SMTP). Environment overrides are
single-valued (`config.go:444-469`, `WEBMAIL_IMAP_HOST`, `WEBMAIL_SMTP_HOST`, …), and
`Config` is passed by value into the registry/auth/SMTP constructors.

Consequence: introducing per-account servers is a **config-shape change** (either an
`accounts` table the server reads, or a `[[accounts]]` TOML array), not a field addition.
The stricter reading is that per-user servers cannot live in config at all when users are
created dynamically by first login — they must live in the database.

---

## 6. Migration cost

`internal/storage/migratestore/tables.go:65-197` lists every copied table with explicit
column kinds and upsert conflict keys:

`users` (conflict `id`, identity col), `sessions` (conflict `id`), `mailbox_index`
(`user_id, mailbox`), `envelope_cache` (`user_id, mailbox, uidvalidity, uid`),
`user_settings` (`user_id`), `identities` (`id`, identity col), `calendar_prefs`
(`user_id, calendar_path`), `rate_limit` (transient: `key, window_start`),
`message_render` (persistedCache: `user_id, mailbox, uidvalidity, uid, sanitize_version,
images_allowed`). A copy tool addition would mean: a new `accounts` entry placed **before**
`sessions`/`mailbox_index` in FK order, `account_id` added to the column lists of five
tables, and the conflict keys rewritten — `insertSQL` builds `ON CONFLICT (<conflict>) DO
UPDATE` from those lists (`tables.go:210-232`), so a stale conflict key would fail the
upsert, not silently dupe rows. `internal/storage/migratestore/migratestore.go:114-153`
also drives a report over `allTables`, and `store/migrate.go`'s schema gate plus
`migrations/schema_test.go`'s parity check must both learn the new migration.

**Verdict: additive in durable data, but not a pure `ALTER TABLE ADD COLUMN`.**

Additive, no row rewrite:
- a new `accounts` table with `user_id` FK CASCADE, backfilled one row per existing `users`
  row (host = the current global `imap.host`/`smtp.host`), which is exactly reproducible
  from config at migration time;
- `user_settings` and `calendar_prefs` need nothing.

Requires a primary-key change (schema rewrite, data preserved, no semantic reinterpretation):
- `mailbox_index`, `envelope_cache`, `message_render` — `(user_id, …)` → `(account_id, …)`.
  **Cheap escape hatch:** these three are a *cache*; they can be dropped and rebuilt by the
  sync ladder on next login (`internal/cache/index.go:5`, ADR-0002). No row-by-row data
  migration of message data is needed, which removes the largest volume risk.
- `identities` — gains `account_id`; the `UNIQUE (user_id, address)` key becomes
  `(account_id, address)` (or stays and gets a second constraint). Rows must be backfilled
  to the default account; durable, so this is a real data step.
- `sessions` — **the genuinely deep part.** `sessions.encrypted_password` is the vault
  (`0001_init.sql:18-30`). One column cannot hold N accounts' secrets. Either a new
  `account_credentials`/vault table (preferred; the vault already supports versioned
  envelopes and a keyring, `internal/session/vault.go:23-45`, ADR-0010) keyed by
  `(account_id, key_id)`, or the session keeps pointing at the *selected* account. Either
  way existing `sessions` rows need `account_id` backfilled to that user's default account.

Nothing keys so deep that existing **cache** rows must be migrated, and nothing keys on a
mailbox path or a session id in a way that a new dimension cannot be prefixed onto. The
blocker is not the tables — it is (a) the vault being a column on `sessions` and (b) the
credential-bearing side services (SMTP, ManageSieve, CardDAV, CalDAV) all resolving to one
global host with the session's one password.

---

## 7. Residual risks / open questions (unverified here)

- **What does "user" become?** Recommend: `users` stays the person; `accounts` becomes the
  mail identity; the glossary's Identity keeps its send-as meaning and gains `account_id`.
  That needs a glossary + ADR decision (`docs/adr/0017:156` currently forbids it), and it
  collides with `countAccounts`/`"accounts"` log field (`internal/store/store.go:179-201`).
- **Session semantics.** Is a session one account (user picks an account at login, vault
  holds one secret) or does one session span accounts (vault becomes a table)? The 1:1
  session↔password coupling (`auth.go:210-240`) is the deciding constraint; the first option
  is a much smaller change but breaks "unified inbox", the second is the Roundcube-style
  model only for the vault.
- **Watcher cap and pool sizing** are per-user numbers (`DefaultMaxWatchersPerUser = 2`,
  `PoolOptions.MaxConns`) that would need re-deriving per account, or a doubled IMAP
  connection budget appears.
- **DAV/Sieve scope.** If accounts are IMAP/SMTP-only, a user with two accounts has one
  address book, one calendar, one Sieve server — is that acceptable? Config comments
  (`config.go:193-211`) treat DAV creds as the session's, so today they follow the account.
- **`rate_limit` keys embed the username**, not a user id (`login.go:452`). If login becomes
  (account, password) the key becomes ambiguous across servers with the same login name.
- Unverifiable in this VM: which of the two dialects a given deployment runs
  (`storage.driver`), and whether any operator has hand-created rows; both affect the
  backfill script but not the analysis above.
