# Multi-account support is rejected: the reference implementation does not have it

**Status:** rejected (v1.12). Chosen over "deferred" deliberately: deferred
implies work that is scheduled and will return on its own, and nothing here is
scheduled. The premise the feature was waiting on failed, so a word that implies
a queue position would misrepresent it.

## Revisit criteria

This decision is reversed only by evidence that the *premise* changed, not by
someone finding the work tractable:

- **The product stops being a Roundcube replacement.** The whole argument below
  rests on matching a reference implementation that signs one person into one
  mailbox. A different product identity — a multi-tenant mail host's own UI, a
  unified-inbox client — removes the argument entirely and this ADR's cost
  analysis becomes the starting point rather than the answer.
- **A real need appears for one person to read two mailboxes at once**, with a
  named user and a described workflow. "It would be nice" is not that need; the
  questions at the end of this ADR are what a real one would have to answer.
- **Roundcube core ships the feature.** The operator's condition was "if
  Roundcube does it, I'd like to implement it as well". If a future core release
  gains accounts, the condition is satisfied and this ADR is obsolete — note
  that this needs a *core* feature, not a plugin, for the reason in the
  decisive-evidence section.

## Context

Multi-account support was on the project's future-work list — the v1.11 phase recorded it and
left it out of scope ([`record.md`](../../.scratch/webmail-v1.11/record.md)) —
on the strength of two beliefs, both of which turned out to be wrong: that the
project should follow Roundcube here, and that aerion — a multi-account Go mail
client whose design lessons this repo has borrowed before — was prior art for
doing it. A feasibility pass read the runtime, the data model and aerion's schema
at HEAD, and a verification pass read a Roundcube checkout. What they established
is inlined here rather than linked: the three structural findings below are the
cost record, each cited to the code itself; the Roundcube evidence is quoted
under *The decisive evidence*; and the aerion comparison sits under *Rejected
alternative, recorded with its cost*. The recon notes are not carried in the tree; they are in git history under the deleted
`multi-account/` scratch directory.

Three structural findings are kept here because they are the cost record, and
because one of them is an invariant the code relies on without asserting it. The
recons found every key in the runtime — the pool registry, the watcher map, the
sync single-flight, the per-username draft/sent mutexes and the ManageSieve
connection cache — built from the bare username, and no account column anywhere
in the three cache tables.

**1. The account is implied by the session, nowhere named.** Of the 65 routes
registered at [`internal/server/routes.go:38-157`](../../internal/server/routes.go),
57 go through `s.requireAuth(...)` (`:65-157`) and not one carries an account
selector — not in the path, not in the query, not in a form field. `loadUser`
([`internal/server/auth.go:198-243`](../../internal/server/auth.go)) reads one
session row, decrypts one vault record bound to `sess.UserID` (`:222`), loads one
`users` row, and puts a single `AuthUser{ID, Username, Password, SessionID,
CSRFToken}` (`:233-239`) in the request context. There is no field for a second
account's id or credential, so every handler that touches mail passes
`user.Username, user.Password` down and gets *the* account.

**2. The server is instance config, so the runtime identity of an account is
just the username string.** `Config` holds one `IMAP`, `SMTP`, `ManageSieve`,
`CardDAV`, `CalDAV` block ([`internal/config/config.go:48-57`](../../internal/config/config.go)),
and the DAV blocks state that "the session's mail credentials authenticate every
request" (`config.go:193-210`). The IMAP registry therefore keys its pools by
bare username — `e := r.pools[username]`
([`internal/imap/registry.go:241`](../../internal/imap/registry.go), stored at
`:253`, read by `CloseUser` at `:193`). At the time of this assessment it also
baked the credentials in at construction — a password supplied after the first
call was ignored, so account B's requests would have been served **over account
A's authenticated connection, on A's server, with A's password**, with no error
path. The v1.12 fix merged after this ADR closed that specific hole: an entry now
carries a SHA-256 fingerprint of the password its pool was built with
(`registry.go:86`, `:234`) and a mismatch rebuilds the pool, so two accounts
under one login are no longer served over each other's session. They thrash
instead — one rebuilding and closing what the other just built — at the cost
recorded under *The invariant the registry now enforces, and the cost it leaves*
below. The same single-key assumption repeats on the
watcher map, the single-flight key (`internal/server/syncflight.go:9-14`), the
per-username draft/sent mutexes and the ManageSieve connection cache.

**3. The cache cannot tell two INBOXes apart.** Every envelope read is scoped
`WHERE user_id = $1 AND mailbox = $2 AND uidvalidity = $3`
([`internal/cache/envelopes.go:201`](../../internal/cache/envelopes.go)), with no
account column in the key anywhere ([ADR-0002](0002-envelope-cache-in-postgres.md)).
Two accounts' `INBOX` are literally the same rows, and because UIDVALIDITY is
only comparable within one server, the sync validation ladder would read account
B's INBOX as a UIDVALIDITY change against account A's and wipe it.

**Verification limits.** The recons had no mail server, no Postgres cluster and
no running app, so everything above is read from code, not measured. The 65/57
route count and the `auth.go`, `registry.go`, `config.go` and `envelopes.go` line
numbers were re-checked while writing this. The per-request statement counts in
[`.scratch/webmail-v1.11/record.md#10-auth-round-trips`](../../.scratch/webmail-v1.11/record.md#10-auth-round-trips)
come from the repo's own recorded measurement and were not re-traced.

## The decisive evidence: Roundcube does not do this

The feature was conditional. The operator's position was: *if Roundcube does it,
I'd like to implement it as well.* The verification (Roundcube `master` at
`3b0246e0`, `RCMAIL_VERSION` = `1.8-git`, latest release 1.7.7) found that
**Roundcube core does not support multiple mail accounts per
user**, so the condition failed. This, not the implementation cost, is why the
feature is rejected.

**A "user" in Roundcube *is* one mail account.** `users` is one row per
`(username, mail_host)` pair with `UNIQUE (username, mail_host)`
(`SQL/postgres.initial.sql:19-32`); there is no accounts table and no
`user_id → N accounts` relation. `identities` (`:65-79`) is the send-as roster —
name, From address, Reply-To, BCC, signature — with no host, port, IMAP user,
IMAP password, TLS mode or SMTP credential columns anywhere in it.

**The session binds one host and one credential.** On successful login,
`program/include/rcmail.php:846-852` writes `$_SESSION['username']`,
`$_SESSION['storage_host']` and `$_SESSION['password']` (encrypted), and every
later request reconnects from exactly those three (`rcmail.php:2021-2042`,
`storage_connect`). There is no request parameter, header or per-page control
that can change which account a request is scoped to — the same shape finding 1
describes in this codebase, arrived at independently.

**The switcher people remember is a compose dropdown.** The only identity
selection in core is `rcmail_sendmail::identity_select()`
(`program/include/rcmail_sendmail.php:1578`, rendered into compose at `:1543`) —
a From dropdown inside the compose window, with the `identity_select` plugin
auto-picking the identity that matches a recipient or a `Received`/`To` header.
It never changes which mailbox is being read. A full sanity check agrees: a tree-wide
search for the multi-account vocabulary returns zero matches, and none of the 33
shipped plugins is an account switcher.

**Multi-account exists only as two third-party plugins, and both are cautionary.**
`captainerd/roundcube-plugin-multiaccount` keeps the account roster in a
browser cookie (AES-256-CBC under a key derived from the global `des_key` plus a
hardcoded pepper and the `User-Agent`, ten-year expiry) and switches by killing
and recreating the session. `toteph42/identity_switch` smuggles a whole IMAP/SMTP
parameter set into an `identity_switch_prefs` JSON column bolted onto
`identities`, and on switch overwrites `$_SESSION['username']` and
`$_SESSION['password']` (`identity_switch.php:461-463`) while the core `users`
row never changes — so the session's identity becomes a lie relative to
`users.username`, which the plugin then papers over by comparing the two
(`:94`, `:235`). Neither is shipped, neither is maintained by the Roundcube team,
and both are elastic-skin-only. They are evidence about where the seams are, not
precedent to follow. *(Unverified in that pass: whether either is listed in the
curated `plugins.roundcube.net` repository — the API returned 404 for every
documented path. What is verified is that neither is in the shipped `plugins/`
directory or in `composer.json`.)*

**Why this settles it.** This project's stated goal is to be a **Roundcube
replacement**: the same one-person-one-mailbox product, with the interaction and
reliability defects fixed. Exceeding the reference implementation's scope is a
product decision, not a coding one, and the operator made it the other way: no
reference implementation, no feature. Copying the plugins rather than core would
mean adopting two designs whose credential handling this project's vault and
keyring (ADR-0003, ADR-0010) exist specifically to avoid.

## Decision

**Multi-account support is not being pursued.**

Four consequences worth naming, because they are what "rejected" means in
practice:

- **One session remains exactly one account.** Nothing in the routing surface,
  the vault, or the cache gains an account dimension.
- **No glossary change is required.** `Account` stays an `_Avoid_` alias for
  Identity ([`GLOSSARY.md:47`](../../GLOSSARY.md)), `Identity` stays send-as only
  and credential-free, and `countAccounts`
  ([`internal/store/store.go:179-188`](../../internal/store/store.go)) keeps
  meaning "one user row". Introducing `Account` as a real term would have
  collided with both: the `_Avoid_` line forbids it for identities, and
  `countAccounts` is `SELECT count(*) FROM users` — a name that is only confusing
  in the light of a feature that now does not exist. No term is added, and
  nothing is renamed.
- **The v1.5 scope lines and ADR-0003's one-password session stand as written.**
- **A second mailbox for one human is, today, a second `users` row.** That is not
  endorsed as a workflow; it is the shape the code has, and the reason finding 2
  above is a latent invariant rather than a live bug.

## The one shape considered viable — recorded, not endorsed

Of the shapes examined, exactly one was judged potentially compatible with the
application: **an account picker in which exactly one account is active at a
time.** The user adds accounts, selects one, and the session acts on that one;
there is no simultaneous liveness across accounts, so the per-account connection
and watcher costs stay where they are today.

It is recorded so a future attempt does not re-derive it, and it is *not*
endorsed. The requirement attached to it is that it be "very well thought
through", and the following questions are what that would mean concretely. None
is answered here:

- **Credential model.** One session = one account, so the vault stays a
  `sessions` column and a switch re-decrypts the selected account's secret — or a
  spanning session whose vault becomes an `account_credentials` table keyed
  `(account_id, key_id)`. The first is far smaller and forces a re-supply of the
  password or a second stored envelope; the second is the model a unified inbox
  would need. The vault's AAD currently binds the user id (`auth.go:222`), so
  either choice touches envelope binding and therefore key rotation (ADR-0010).
- **What a switch does to the ≤3-connection pool cap.** `maxPoolMaxConns = 3`
  ([`internal/imap/pool.go:25`](../../internal/imap/pool.go)) with credentials
  fixed at pool construction: does a switch tear the pool down and pay a full
  authenticated dial, or must the registry key by account?
- **What a switch does to the per-user watcher budget.**
  `DefaultMaxWatchersPerUser` is 2
  ([`internal/server/realtime_lifecycle.go:46`](../../internal/server/realtime_lifecycle.go)),
  with INBOX pinned. Do the old account's watchers stop on a switch (costing a
  reconcile to re-arm later), or outlive it (making the budget per-account
  without ever naming it so)?
- **The cache-key change.** `(user_id, mailbox)` → `(account_id, mailbox)` across
  `mailbox_index`, `envelope_cache` and `message_render`: is drop-and-rebuild
  acceptable, given the three are declared caches (ADR-0002), or must rows be
  migrated?
- **Does the entity stop at mail?** Do CardDAV, CalDAV and ManageSieve follow
  mail into accounts, or stay global? They use the session credential today
  (`config.go:193-210`, [ADR-0011](0011-carddav-address-book.md)), so "mail only"
  means a second mail account shares the first account's address book and
  calendar.
- **Per-request auth cost on a switch.** `loadUser` already pays a session read,
  a local decrypt, a `GetUser` and a settings read (`auth.go:198-243`). If the
  selection lives in the session, a switch is one write and no new reads; if it
  lives in a request parameter, every mail request pays a second read and a
  second decrypt.
- **Switcher UX.** A chrome control, a choice at login, or a re-auth prompt.
  `DESIGN.md`'s layout grammar is two columns and `templates/base.html` has no
  header slot, so a persistent control is a grammar change and a hidden one is a
  state nobody can discover.
- **OAuth2 / `auth_type`.** A per-account `auth_type` changes the credential
  model's *shape*, not just its contents: the vault would hold tokens with
  refresh and expiry rather than a password, and the IMAP/SMTP libraries
  currently authenticate with a password only.

## Rejected alternative, recorded with its cost

**A session spanning all accounts** — one session holding credentials for every
account, the natural shape for a unified inbox. It is the heaviest option and the
reason the picker shape was the only one left standing: N live pools per session
at `maxPoolMaxConns = 3` authenticated connections each, N watcher sets against a
per-user cap of 2, and Postgres sizing that derives from the account count
(`PoolLimits`, [`internal/store/store.go:55-76`](../../internal/store/store.go),
fed by `countAccounts`'s `SELECT count(*) FROM users` at `:184`) would
double-count one person as two while still under-counting real demand.

Two further alternatives were considered and rejected. **Copying aerion's model**
is the wrong template: aerion is a single-user desktop client — one process per
user, local SQLite, the OS keychain, and no tenant column anywhere. Its flat,
account-keyed schema (an `accounts` row carrying host/port/security/auth type/order,
`account_id` on every mail table with `ON DELETE CASCADE`) is
good design *for that product* and non-transferable to this one: a multi-tenant
server needs a global connection and watcher budget aerion never had, which is
exactly the axis on which its per-account limits do not compose. **Letting a
second login serve a second mailbox** was rejected as a support burden that does
not fix the invariant below — two `users` rows that share a login name still
collide in the registry, which keys on the username string.

## The invariant the registry enforces, and the cost it leaves

This is the actionable remnant of the assessment, and it survives the rejection
because it is true of the code that ships today.

**The invariant:** *one username maps to exactly one host and one credential.*
The registry keys pools by username (`registry.go:241`, `:253`, read by
`CloseUser` at `:193`), the watcher map keys by username and mailbox, and the
ManageSieve cache keys by username. Every one of those is correct only while the
invariant holds. It holds today for a reason outside the code: the host is a
process-wide constant, so a username cannot name two servers, and there is one
vault password per session, so a username cannot name two credentials.

**What the registry now asserts (v1.12), and what it still assumes.** The
credential half is asserted rather than assumed: an entry carries a SHA-256
fingerprint of the password its pool was built with (`registry.go:86`, `:234`),
a mismatching `Acquire` closes the stale pool and builds a new one
(`registry.go:241-268`, one `info` line naming the user), and an attempt whose
pool was closed underneath it by such a rebuild retries, bounded by
`maxAcquireAttempts` (`registry.go:34`). The host half is untouched and still
assumed: nothing compares a host, because the config fixes one.

**The accepted cost of that keying.** Because the key is the bare username, two
differing credentials for one username **flip-flop**: each request rebuilds the
pool with its own password and closes the pool the other request just built, and
the retry then rebuilds again. The bound makes each request pay at most
`maxAcquireAttempts` rebuilds and then fail with an error naming the user and the
attempt count — but the churn is **unbounded over time** under continuous
mixed-credential traffic for one username, and transiently two pools (≤3
connections each, `maxPoolMaxConns`, [`pool.go:25`](../../internal/imap/pool.go))
can exist at once, the closed one draining as its checked-out connections are
released. This is an **accepted consequence of the current keying, not a fixed
defect**: it is the price of serving a changed password correctly while the key
stays the username. Account-scoped keying — one entry per (account, credential)
— would remove it outright, and that is the rejected feature.

**The guard not yet written:** the host half. A test that fails if one username
ever reaches two hosts — a second server block in config, an alias table, a
per-user server override — is still absent, and until it exists that failure
stays silent: the second account's requests are served over the first account's
authenticated connection, on the first account's server.

## Supersedes and relates

**Nothing is superseded.** [ADR-0017](0017-v1.5-interaction-model.md) already put
this out of scope at `:156` — "**Unified inbox / multi-account.** Out of scope:
one IMAP account per session; identities are send-as only" — and
[ADR-0003](0003-session-password-vault.md) already made the vault one password on
the session row. `migrations/postgres/0006_identities.sql:1-5` already recorded
that multi-account stays out of scope and that nothing credential-shaped is
stored on an identity. Those lines stand unchanged; this ADR adds the evidence
that keeps them, so the out-of-scope note now has a reason rather than an
assertion.

## Follow-ups

| Item | Position |
| --- | --- |
| Document and enforce the one-username-one-credential invariant at the registry | Credential half shipped in v1.12: commented key, fingerprint, bounded retry, tests in `internal/imap/registry_test.go`. The host half is still only assumed |
| Account picker | Not planned; re-opening needs a new ADR that answers the eight questions above |
| Unified inbox across accounts | Not planned; the spanning-session model is a prerequisite |
| `countAccounts` rename, `Account` glossary entry, account-scoped cache keys | Withdrawn with the feature; no work |
