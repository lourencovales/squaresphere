# v1.11 backlog — recorded, not solved

Phase `webmail-v1.11` (ponytail audit) is a quality phase: its `spec.md` says it
"adds no feature and re-opens no settled design decision" except the ones named
under **Decided rules**. Nothing below is a v1.11 ticket. There is no issue file
for it, no lane letter and no number from `.scratch/ponytail/REPORT.md`, because
it is not one of the audit's findings: it is **future work**, recorded here so a
lane pass cannot design it in by accident.

## FUTURE WORK: multi-account support — **not in v1.11**

**What it is.** One signed-in user holding **more than one mail account** —
more than one mailbox on (possibly) more than one IMAP server, each with its own
credential — and switching between them inside one session. This is *not* the
existing multiple-identities feature and the glossary separates the two:
an **identity** is "a per-user send-as record … it never carries a second mail
credential" (`GLOSSARY.md:45-47`, storage `migrations/postgres/0006_identities.sql:1-5`,
unique key `(user_id, address)` at `:7-8,18`). Multi-account is the opposite
shape: a second credential, a second mailbox namespace, a second **IDLE
watcher** set (`GLOSSARY.md:104-105`), a second **mailbox index**
(`GLOSSARY.md:13-14`). Sending from a second address needs an identity; *reading
a second mailbox* needs this. **The glossary has no `Account` entry** — the
word appears only in identity's _Avoid_ line (`GLOSSARY.md:46-47`) — while the
code uses "account" for the credential + mailbox unit, one `users` row with one
vault password. That gap in the glossary is itself part of why this is written
down before it is built.

**Why recorded now, not built.** Three tickets in flight make single-account
assumptions that a later multi-account design would overturn: `05` (session cap,
`internal/server/login.go:243-259`), `11` (watcher eviction churn,
`internal/server/realtime_lifecycle.go:236-258`) and `10` (per-request auth
round trips, `internal/server/auth.go:198-244`). Lane D's schema tickets (`09`,
`18`) are restricted to lane D and would each need a second key column. Written
down now, a lane pass reads this and stops rather than quietly abstracting a
seam that was never specified. It has been out of scope at every phase that
touched it: `migrations/postgres/0006_identities.sql:2-5`, `docs/adr/0017-v1.5-interaction-model.md:156`
("one IMAP account per session; identities are send-as only"),
`.scratch/webmail-v1.5/spec.md:179` (deferred/out of scope).

**The seams it breaks.**

- **Session cap counts per user, not per user-per-account.**
  `CapSessionsPerUser(ctx, userID, max)` (`internal/session/session.go:140-160`,
  SQLite twin `internal/storage/sqlite/session.go:116-139`) deletes `WHERE user_id = $1`
  over the survivors ordered by `last_seen`. Today an "account" *is* a `users`
  row (one credential: `migrations/postgres/0001_init.sql:8-12`, and one vault
  password per session row, `:19-29`, `internal/session/session.go:32-43`). So
  either the user row gains several credentials — which the single
  `encrypted_password` column and `PasswordVault` binding to `sess.UserID`
  (`internal/server/auth.go:223`) forbid — or one login spans several user
  rows, and `session.max_per_user = 5` (`internal/config/config.go:266`,
  `internal/server/auth.go:104-106`) silently becomes 5 per account. Ticket
  `05` is mid-change on exactly this query.
- **IDLE watcher lifecycle is keyed by user + mailbox, with no account.**
  The manager's cap is `DefaultMaxWatchersPerUser = 2`, INBOX pinned plus the
  viewed folder (`internal/server/realtime_lifecycle.go:41-46`, `:136-141`), and
  the map is `u.watchers[mailbox]` (`:236-258`) — so account A's INBOX and
  account B's INBOX collide on one key. `Acquire` already carries a password
  per subscription (`:161`), but the cap arithmetic is per user: N accounts × M
  folders is only bounded if the budget is redefined, and the file's own comment
  says the cap "keeps them inside the pool registry's budget"
  (`:9-15`). One `imap.Watcher` is one connection per mailbox by construction
  (`internal/imap/watcher.go:81`).
- **Per-request auth is one lookup with one password.** `loadUser`
  (`internal/server/auth.go:198-244`) does one session read plus one
  `Vault.Decrypt` and hands the handlers a single `AuthUser{Password}`
  (`:234-243`). Multi-account makes that either N lookups per request or a
  session holding a credential per account — and on the IMAP side, `Registry`
  "owns at most one Pool per user" (`internal/imap/registry.go:40-44`) and
  "a password supplied after the first call is ignored: the pool keeps the
  credentials it was created with" (`:119-120`), so a second account cannot
  share the existing pool. Ticket `10` is mid-change on this path.
- **Storage schema keys on `user_id` everywhere.** Every cache table is
  `(user_id, mailbox, uidvalidity, uid)` and the mailbox index
  `(user_id, mailbox)` (`migrations/postgres/0001_init.sql:5-6,45,60`); settings,
  identities, calendar prefs and render cache likewise
  (`0003_user_settings.sql:6`, `0006_identities.sql:7-8`, `0007_calendar_prefs.sql:12`,
  `0004_message_render.sql:24`, all under `migrations/postgres/`). A new account-scoped table
  would have to key on an account id first — `(account_id, …)` with `user_id` as
  the owner — because two accounts can legitimately hold the same mailbox name,
  the same UIDVALIDITY and the same UID. Whether that is a new `accounts` table
  with `user_id` FK, or a rewrite of every key, is the largest decision here.
- **The connection pool is sized from an "account count" that means users.**
  `PoolLimits` adds `ConnsPerAccount = 2` per account
  (`internal/store/store.go:22-30,38-42,55-76`) and `countAccounts` is literally
  `SELECT count(*) FROM users` (`:188-194`). Multi-account either shares the one
  pool (and the derivation under-counts, since demand is now per account rather
  than per user) or gives each account its own pool (and `MaxDerivedConns = 40`
  is spent faster). The IMAP side already answers "own pool per user", so the
  two halves would disagree.

**Aerion inspiration — what this repo actually contains.** Aerion's source is
**not in this repo**; the repo holds only our notes about it,
`.scratch/aerion-analysis.md`, `.scratch/aerion-go-verification.md` and
`.scratch/aerion-lessons/`. Those notes cite paths inside aerion but nothing here
lets that be re-read, so treat the following as *what our notes claim*, and
verify against aerion before borrowing any of it: an account is a first-class
stored entity with its own package (`internal/account/{model,store,errors}.go`,
`.scratch/aerion-analysis.md:148`), a `NewEngine(pool, accountStore, …)`
constructor (`.scratch/aerion-analysis.md:178`,
`.scratch/aerion-go-verification.md:74`), a typed `ErrAccountNotFound`
(`.scratch/aerion-analysis.md:201`) and an `AccountForm` UI
(`.scratch/aerion-analysis.md:189`); a unified inbox colour-coded by account
(`.scratch/aerion-analysis.md:135`); a concurrency gate keyed by account
(`bodyFetchConcurrency = 3`, `.scratch/aerion-go-verification.md:70`,
`.scratch/aerion-lessons/report.md:114`); and a pool re-tuned when accounts are
added or removed (`UpdateIdleConns(numAccounts)`,
`.scratch/aerion-lessons/report.md:125`,
`.scratch/aerion-go-verification.md:239-241`; we took the *idea* of deriving the
pool from the account count, not the SQLite numbers —
`internal/store/store.go:22-30`). **Gap:** none of these notes documents account
*switching* inside one session, the identity-versus-account distinction, session
keying, or per-account watcher budgets. Do not fill that gap from memory; it is
unrecorded.

**Open questions for the maintainer.** None of these is decided here.

- Is one *user* allowed several accounts at all, or is multi-account one
  account per browser session (a picker, one active account at a time)?
- Does an account become a new row (`accounts`, FK to `users`), or do several
  `users` rows link under one login? The session cap, the vault binding and
  every composite key read differently under each.
- Does `session.max_per_user` cap sessions per user or per user-per-account —
  and what should a second account's login count against?
- Do the tabs of one user on two accounts share one watcher budget of 2, or does
  each account get its own INBOX pin? What is the instance-wide ceiling?
- One IMAP pool per user with per-account credentials inside it, or one pool per
  `(user, account)`? Who owns the derived pool sizing then?
- Is a unified inbox part of this, or only an account switcher? The v1.5 notes
  bundle them (`.scratch/webmail-v1.5/spec.md:179`,
  `docs/research/06-external-mail-client-ui-patterns.md:444`); they are separable.
- Does a second account need its own contact/calendar sources, or do CalDAV and
  CardDAV stay per user?

**No lever and no done-criterion yet.** Those belong to a spec, and writing them
now would be designing the thing this entry exists to keep undesigned.
