# Multi-account support: assessment record

**Verdict: rejected — the premise failed.** The operator's condition was *if
Roundcube does it, I'd like to implement it as well*. Roundcube core does not
support multiple mail accounts per user, so the condition failed and the feature
was dropped. The decision and its reasoning are
[ADR-0019](../../docs/adr/0019-multi-account.md) (status: rejected); this page
keeps the assessment that led there, so a future attempt starts from the cost and
the evidence rather than from scratch.

Sources: the [runtime recon](runtime.md), the [data-model recon](data-model.md),
the [aerion comparison](aerion.md), and the [Roundcube verification](roundcube.md)
— the decisive one.

## The decisive evidence: Roundcube core does not do this

Verified against `roundcube/roundcubemail` `master` at `3b0246e0`
(`RCMAIL_VERSION` = `1.8-git`; latest release 1.7.7):

- **A user is one mail account.** `users` is one row per `(username, mail_host)`,
  `UNIQUE (username, mail_host)` (`SQL/postgres.initial.sql:19-32`). No accounts
  table, no `user_id → N accounts` relation.
- **`identities` is send-as only.** `SQL/postgres.initial.sql:65-79` has name,
  From address, Reply-To, BCC, signature — no host, port, IMAP user/password,
  TLS mode or SMTP credential columns.
- **The session binds one host and one password:** `rcmail.php:846-852` writes
  `$_SESSION['username']`, `storage_host` and the encrypted password; every later
  request reconnects from exactly those (`rcmail.php:2021-2042`). No request
  parameter can resscope a request to another account.
- **The identity switcher is a compose-window From dropdown**
  (`rcmail_sendmail.php:1578`, rendered at `:1543`). It never changes which
  mailbox is being read.
- **Multi-account is two third-party plugins, and both are cautionary.**
  `captainerd/roundcube-plugin-multiaccount` keeps the roster and credentials in
  browser cookies (ten-year ciphertext under a global key plus a `User-Agent`
  pepper) and switches by killing the session;
  `toteph42/identity_switch` smuggles IMAP/SMTP parameters into an
  `identity_switch_prefs` JSON column on `identities` and overwrites
  `$_SESSION['username']`/`password` on switch while the core `users` row never
  changes — the session's identity becomes a lie relative to `users.username`,
  which the plugin then has to paper over (`identity_switch.php:94`, `:235`,
  `:461-463`). Neither is shipped or maintained by the Roundcube team; both are
  elastic-skin-only.

Because this project's goal is to be a **Roundcube replacement**, exceeding the
reference implementation's scope is a product decision, not a coding one.
*Unverified in the verification pass:* whether either plugin is listed in the
curated `plugins.roundcube.net` repository (the API 404'd) — what is verified is
that neither is in the shipped `plugins/` directory or in `composer.json`.

## The three findings (kept as the cost record)

1. **The account is implied by the session cookie.** 57 of the 65 routes in
   `internal/server/routes.go:38-157` are `requireAuth`-guarded (`:65-157`) and
   none carries an account selector; `loadUser`
   (`internal/server/auth.go:198-243`) resolves one session into one username +
   one password and puts a single `AuthUser` in the request context. Nowhere to
   name a second account.
2. **The server is instance-wide config, so the runtime identity of an account is
   just the username string** (`internal/config/config.go:48-57`, DAV credential
   note `:193-210`). The IMAP registry keys pools by bare username
   (`internal/imap/registry.go:198`, `:205`, `:154`) and fixes credentials at
   construction (`registry.go:118-120`), so two accounts under one login would be
   served silently over the first account's authenticated connection — no error
   path. A correctness failure, not a capacity one.
3. **The cache cannot tell two INBOXes apart.** Every envelope read is
   `WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3`
   (`internal/cache/envelopes.go:201`); two accounts' INBOX are the same rows, and
   the sync ladder would read the second as a UIDVALIDITY change and wipe the
   first.

## The one candidate shape, recorded and not endorsed

**An account picker with exactly one account active per session.** No
simultaneous liveness, so the per-account connection and watcher costs stay where
they are today. It would have to answer, before it could be called well thought
through:

- **Credential model:** one session = one account (vault stays a `sessions`
  column, a switch re-decrypts) vs a spanning session (vault becomes an
  `account_credentials` table keyed `(account_id, key_id)`). The vault AAD binds
  the user id (`auth.go:222`), so either touches envelope binding and rotation.
- **Watcher budget:** `DefaultMaxWatchersPerUser = 2`
  (`internal/server/realtime_lifecycle.go:46`) with INBOX pinned — do the old
  account's watchers stop on a switch, or outlive it?
- **Pool cap:** `maxPoolMaxConns = 3` (`internal/imap/pool.go:25`) with
  credentials fixed at construction — tear the pool down per switch and pay a
  dial, or key the registry by account.
- **Cache key:** `(user_id, mailbox)` → `(account_id, mailbox)` across
  `mailbox_index`, `envelope_cache`, `message_render`, and whether the
  declared-cache tables can be dropped and rebuilt rather than migrated.
- **Entity scope:** mail only, or CardDAV/CalDAV/ManageSieve too? They use the
  session credential today (`config.go:193-210`, ADR-0011), so "mail only" means
  a second mail account sharing the first account's calendar and address book.
- **Auth cost per switch:** `loadUser` already pays session read + decrypt +
  `GetUser` + settings read (`auth.go:198-243`); a session-held selection costs
  one write, a request-parameter selection costs a read and a decrypt per request.
- **Switcher UX:** chrome control, login choice, or re-auth prompt. `DESIGN.md`
  is a two-column grammar and `base.html` has no header slot, so a persistent
  control is a grammar change and a hidden one is undiscoverable.
- **`auth_type` / OAuth2:** changes the credential model's shape (tokens with
  refresh and expiry), not just its contents.

## Alternatives recorded

- **Spanning session** (one session, credentials for every account): heaviest
  option — N pools × 3 connections, N watcher sets against a cap of 2, and
  Postgres sizing from the account count (`PoolLimits`,
  `internal/store/store.go:55-76`, fed by `SELECT count(*) FROM users` at `:184`)
  double-counting one person while still under-counting demand.
- **Aerion's flat account-keyed schema:** good prior art for a single-user
  desktop client (one process per user, local SQLite, OS keychain, no tenant
  column) and the wrong template for a multi-tenant server, which needs a global
  connection and watcher budget aerion never had. Not transferable as a design.

## The actionable remnant: a latent invariant

Today one user = one account, so the username-keyed pool is only *accidentally*
correct. The code relies on, and does not assert: **one username maps to exactly
one host and one credential.** The pool registry, the watcher map, the
ManageSieve cache and `Acquire`'s discarded password argument all assume it; it
holds only because the host is a process-wide constant and the session carries
one password.

**Suggested guard (not implemented):** state the invariant where the registry is
constructed, and add one test that fails if a second pool is ever created for a
username with different credentials or a different host. No schema change, no
product decision, and it converts a silent cross-account read into a loud test
failure.

## What this assessment is not

No mail server, no Postgres cluster and no running app existed in the recon
environment, so every figure is read from code rather than measured. Route counts
and cited line numbers were re-checked while writing the ADR; the per-request
statement counts were not re-traced (they come from
`.scratch/webmail-v1.11/issues/10-auth-round-trips.md`). Which storage driver a
deployment runs, and whether an operator has hand-edited rows, are unverified —
neither changes the conclusion.
