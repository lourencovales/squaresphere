# Roundcube and "multiple mail accounts per user" — verified

Verdict: **(c) — Roundcube core does NOT support multiple mail accounts per user.**
What core supports is multiple **identities** (send-as From addresses on ONE IMAP account). That is a
materially different thing: no per-identity host/port/credentials, no switching of the mailbox being read.

Multiple *accounts* exist only as **third-party plugins** (not shipped, not in the plugin list of the
distribution, not maintained by the Roundcube team). Two real ones are documented below as reference
implementations, because they show precisely which core seams a multi-account feature must hijack.

---

## 1. Clone / revision

| | |
|---|---|
| Repo | `https://github.com/roundcube/roundcubemail` → `/home/claude/roundcubemail` |
| Commit | `3b0246e0f697afe7a574da528abeb151cdac43f5` ("Update changelog", Tue Dec 1 11:21:58 2026 +0100) |
| Branch | `master` (shallow clone, `--depth 50`; no tags fetched, `git describe` empty) |
| Version | `program/include/iniset.php:30` → `define('RCMAIL_VERSION', '1.8-git')` |
| Latest released | 1.7.7 (`CHANGELOG.md`: "## Unreleased" above "## Release 1.7.7") |

## 2. The claim, tested

Search across the whole tree for the vocabulary of multi-account
(`multiaccount|multi-account|accountselector|account_selector|switch_account|switchaccount`) over
`*.php *.js *.md *.sql *.inc` → **zero matches** in core.

`plugins/` contains 33 plugins and none of them is a multi-account/account-switcher plugin:
`acl additional_message_headers archive attachment_reminder autologon autologout database_attachments
debug_logger emoticons enigma example_addressbook filesystem_attachments help hide_blockquote
http_authentication identicon identity_select jqueryui krb_authentication managesieve markasjunk
markdown_editor new_user_dialog new_user_identity newmail_notifier password reconnect redundant_attachments
show_additional_headers squirrelmail_usercopy subscriptions_option userinfo vcard_attachments virtuser_file
virtuser_query zipdownload`

So: **(c)**. Detail below.

### 2.1 A "user" in Roundcube *is* one mail account

`SQL/postgres.initial.sql:19-32`:

```sql
CREATE TABLE users (
    user_id integer DEFAULT nextval('users_seq'::text) PRIMARY KEY,
    username varchar(128) DEFAULT '' NOT NULL,
    mail_host varchar(128) DEFAULT '' NOT NULL,
    ...
    CONSTRAINT users_username_key UNIQUE (username, mail_host)
);
```

One row = one `(username, mail_host)` pair. There is no `accounts` table, no `user_id → N accounts`
relation. `rcube_user::create($username, $host)` (`program/lib/Roundcube/rcube_user.php:618`) inserts exactly
that one row at first successful IMAP login.

The login flow binds a session to exactly one server and one credential set:
`program/include/rcmail.php:687` `login($username, $password, $host = null, ...)` → `rcmail.php:815`
`$storage->connect($host, $username, $password, $port, $ssl)` → on success `rcmail.php:846-852`:

```php
$_SESSION['username']     = $user->data['username'];
$_SESSION['storage_host'] = $host;
$_SESSION['password']     = $this->encrypt($password);
```

Every later request reconnects from those session vars and nothing else —
`program/include/rcmail.php:2021-2042` `storage_connect()`:

```php
$host = $_SESSION['storage_host']; ... $pass = $this->decrypt($_SESSION['password']);
$storage->connect($host, $user, $pass, $port, $ssl);
```

There is no request parameter, header, or per-page selector that can change which account a request is
scoped to. Note also `CHANGELOG.md` (Unreleased): "Drop support for IMAP host input on logon (#10315)" —
the host is now purely config-derived (`imap_host`, optionally an array mapped by mail domain via
`rcmail::autoselect_host()`, `rcmail.php:971-1004`), which is a *hosting* concern, not multi-account.

### 2.2 What actually exists: identities (send-as)

`SQL/postgres.initial.sql:65-79`:

```sql
CREATE TABLE identities (
    identity_id ..., user_id integer NOT NULL REFERENCES users (user_id) ...,
    del smallint ..., standard smallint ..., name varchar(128) NOT NULL,
    organization varchar(128), email varchar(128) NOT NULL,
    "reply-to" varchar(128), bcc varchar(128), signature text, html_signature smallint
);
```

Columns that would be needed for an *account* and are absent: `mail_host`/`imap_host`, `imap_user`,
`imap_pass`, port, ssl/tls mode, SMTP host/user/pass. An identity is display name + From address +
reply-to + bcc + signature. `rcube_user::list_identities()` (`rcube_user.php:327`) selects
`WHERE user_id = ? AND del <> 1`; `unique (email, del)` is indexed but not enforced on `email`
(`initial.sql:82`) — i.e. it is just a From-address roster.

`identities_level` (`config/defaults.inc.php:810-813`) is the only knob, and it is about *how many
identities a user may edit*, not about accounts:

```
// 0 - many identities with possibility to edit all params
// 2 - one identity with possibility to edit all params
// 4 - one identity with possibility to edit only signature
```

The identity switcher in the UI is a **From dropdown inside the compose window only**, not a global
account switcher: `rcmail_sendmail::identity_select()` (`program/include/rcmail_sendmail.php:1578`),
rendered into compose (`rcmail_sendmail.php:1543`), with the `identity_select` plugin
(`plugins/identity_select/identity_select.php`) only auto-picking the identity that matches a recipient
or a `Received`/`To` header. It never changes which mailbox is being read.

Corroborating: the bundled `virtuser_query` plugin can turn one login into *many identities* —
`plugins/virtuser_query/virtuser_query.php:18-19`:
"The email query can return more than one record to create more identities. This requires
`identities_level` option to be set to value less than 2." Not accounts.

### 2.3 The plugin family (not shipped, third-party)

Searched GitHub for `roundcube multiaccount` and `roundcube account switch plugin`. Two real hits:

| Repo | Stars | Status |
|---|---|---|
| `captainerd/roundcube-plugin-multiaccount` (dir `multiaccount_switcher`) | 20 | third-party, elastic skin only, credentials in **cookies** |
| `toteph42/identity_switch` | 24 | third-party, elastic skin only, credentials in the **identities table** |

Neither is in the distribution, neither is in the `roundcube/roundcubemail` tree, and the official plugin
repository endpoint (`plugins.roundcube.net/api/1.0/...`) returns 404 for every documented path I tried, so
I could not verify curated-repo listing status. Flagged as unknown; what *is* verified is that it is not
in the shipped `plugins/` directory or in `composer.json`'s dependencies.

---

## 3. Reference implementation A — `toteph42/identity_switch` (commit `005b9c9c5521f9ab557bf57219fa518592ebb7a0`)

The more interesting of the two: it bolts full account parameters onto the existing `identities` table.

**Roster.** No new table. It `ALTER TABLE identities ADD COLUMN identity_switch_prefs TEXT`
(`SQL/postgres.initial.sql` in that repo) and stores a JSON blob per identity row:
`UPDATE identities SET identity_switch_prefs = ? WHERE identity_id = ? AND user_id = ?`
(`identity_switch_cfg.php:271-274`). Keys are prefixed `isw_`: `isw_imap_host`, `isw_imap_port`,
`isw_imap_auth` (ssl/tls), `isw_imap_user`, `isw_imap_pass`, `isw_imap_delimiter`, `isw_imap_timeout`,
`isw_imap_driver`, `isw_imap_force_caps`, … plus the same family for `isw_smtp_*`, plus UI prefs
(`isw_label`, `isw_check_all_folders`). Effectively: **one row per account, keyed by `identity_id`,
scoped by `user_id`, with the credential columns smuggled into a JSON column.** `isw_smtp_user = '%u'` /
`isw_smtp_pass = '%p'` are supported as "same as IMAP" sentinels (`identity_switch.php:322-328`).

**Active account.** Session state, two places: the plugin's own `$_SESSION['identity_switch']['cfg']['iid']`
(`identity_switch_cfg.php:351+`, `set()`/`get()`, self-described as "where to store data in `$_SESSION`"),
and it overwrites the core session vars on switch — `identity_switch.php:461-463`:
`$_SESSION['username'] = $rec['isw_imap_user']; $_SESSION['password'] = $rec['isw_imap_pass'];`, then redirects
to `?_task=mail&_mbox=INBOX`. Note the core `users` row (`$_SESSION['user_id']`) never changes: the session's
*identity* is a lie relative to `users.username`, which the plugin papers over
(`identity_switch.php:94`, `:235` compare `$_SESSION['username']` against `$rc->user->data['username']`).

**Credential protection.** Core symmetric crypto with the global `des_key`:
`$prefs[$k] = rcmail::get_instance()->encrypt($v)` on save (`identity_switch_prefs.php:359`),
`rcmail::decrypt($rec['isw_imap_pass'])` on connect (`identity_switch.php:280, 338`). **Not** derived from
the login password — see §4.

**Connection handling.** No pool, one connection at a time. Per request the core storage connection is
retargeted by hooking `storage_connect` / `smtp_connect` and rewriting host/user/port/ssl/pass from the
active identity's JSON (`identity_switch.php:246-340`). To count unseen mail for *other* accounts it
brute-forces sequentially: null out `$rc->storage`, temporarily point `cfg.iid` at the other identity,
`connect('', '', '')` (args come from the hook), `count($mbox, 'UNSEEN')`, `close()`, restore
(`identity_switch.php:472-520`). Its README admits: "It heavily depends on the number of identities you're
using" and new-mail counts lag behind login. Cap: none; cost is O(accounts) IMAP logins per poll.

**UI.** Replaces the account label in the elastic skin header with a `<select>` of identities, plus an
async new-mail counter per identity. No unified inbox — each account keeps its own mailbox tree; switching
is a full page reload into `INBOX`.

## 4. Reference implementation B — `captainerd/roundcube-plugin-multiaccount` (commit `88be680ec3e34391bf2bda00c61beb7c67c67ca7`)

**Roster.** Not in the DB at all (there is dead `CREATE TABLE ... _connections` code at
`multiaccount_switcher.php:297` that is never called). The roster is a **cookie**:
`multiaccount_connections` = base64(AES-256-CBC(json `{connections: [emails], timestamp}`)) encrypted with
the global `des_key`, 10-year expiry (`libs/utils.php` `store_connections()`). `get_connections()` also
refuses to return the list unless the *current* `$_SESSION['username']` is in it — a same-browser
multi-user guard.

**Active account.** Not a variable at all — switching **destroys and recreates the session**:
`libs/AccountSwitcher.php` `switch_account()` calls `$this->rcmail->kill_session()`, then
`$this->rcmail->login($username, $password)`, `session->regenerate_id(false)`, redirect to INBOX. So the
"active account" is just whichever core session is live; it inherits core semantics for free and leaks no
folder cache between accounts (explicit design note in the plugin CHANGELOG v2).

**Credential protection.** Per-account cookie `multiaccount_<sha256(email)>` holding AES-256-CBC(password)
under a key **derived** as `hash_hmac('sha256', username . browser_fingerprint, des_key, true)` where the
fingerprint is a *hardcoded pepper* + `HTTP_USER_AGENT` (`libs/utils.php` `derive_key()` /
`get_browser_fingerprint()`). The "remember me" session cookie is the same construction over the username.
Honest assessment: encryption key is global-secret + guessable UA, and the ciphertext lives client-side for
10 years — this is "remembered password in a cookie", not a server-side vault. Multiple accounts per user =
multiple independent `users` rows (each account is its own login).

**Connection handling.** Validation only: `new rcube_imap(); $imap->connect($host, $user, $pass, $port, $ssl)`
against the *global* configured `imap_host` (`multiaccount_switcher.php:171-238`), then `close()`. It cannot
add an account on a different server. Cap: **10 accounts**, trimmed (`multiaccount_switcher.php:264-267`).

**UI.** `<select>` injected by regex over the elastic header title (`add_account_switcher()`), an "Accounts"
taskbar button, and a manage/add-account modal. README is explicit: "It does **not** merge all emails into
one inbox." No unified inbox.

---

## 5. What is copyable into a Go server-rendered multi-tenant webmail

This repo (`/home/claude/webmail`) already mirrors Roundcube's session model — one session row carrying an
AES-GCM password vault (see `GLOSSARY.md` §"Password vault", `internal/session`). That is the single most
copyable idea, and it is *already copied*. Consequences for multi-account:

**Directly copyable**

1. **"Active account = live session state, credentials re-derived per request."** Both plugins converge on
   this; it is the design Roundcube's core accidentally enforces. Pick exactly one account per request at
   session/auth time and carry `(account_id, host, port, tls, user)` in the session — never a request
   param, never a click-through switcher that trusts its own input.
2. **Accounts are rows, identities are rows, and they are different tables.** `users`/`accounts`
   (`username, mail_host, unique`) vs `identities` (`user_id, name, email, reply-to, bcc, signature,
   standard, del`). If you add multi-account, add an `accounts` table with `user_id` FK and per-account
   credential columns — do **not** overload `identities` with a JSON column the way `identity_switch` did.
   Its `identity_switch_prefs` JSON blob is exactly the anti-pattern: unqueryable, unvalidatable, and it
   makes an "identity" secretly mean "account" only sometimes (rows without the blob are pure identities).
3. **Switch = re-authenticate, not mutate.** `AccountSwitcher::switch_account()`'s `kill_session()` +
   `login()` + `regenerate_id()` is the correct primitive: a switch is a new session, so no per-request
   cache (folder list, search state, thread state, envelope cache) can bleed across accounts. In Go:
   delete/rotate the session row + cookie, create a fresh one bound to the new account, 303 to INBOX.
   Your envelope cache / mailbox index tables must be keyed by `account_id` (or `(session user, account)`)
   for the same reason.
4. **The two hijack seams are the whole feature.** Roundcube exposes only two: `storage_connect`
   (`program/lib/Roundcube/rcube_imap.php:143`, args `host,user,pass,port,ssl`) and `smtp_connect`
   (`program/lib/Roundcube/rcube_smtp.php:82`, args `smtp_host,smtp_user,smtp_pass,...`). In Go the
   analogue is: make the IMAP/SMTP dialer take its config from one `AccountConn` struct resolved once per
   request from the session, and make the SMTP send path resolve `From`/credentials from the *same*
   account — `identity_switch` had to duplicate this logic twice (`on_storage_connect` + `on_smtp_connect`)
   and both plugins still get it slightly wrong (`smtp_*` only partially covered).
5. **Domain-mapped host selection is enough for "one login, many mailboxes" in hosting scenarios.**
   `rcmail::autoselect_host()` (`rcmail.php:971`) maps mail domains → IMAP hosts from config. For a
   shared-DB multi-tenant deployment where every tenant is "username@domain", this is cheap and needs no
   schema change. It does not give one user two accounts.

**PHP / single-request-lifecycle specific — do not port**

- `des_key` in `config.inc.php` as the sole global crypto key (`rcube::encrypt/decrypt`,
  `program/lib/Roundcube/rcube.php:897, 940`; default cipher `DES-EDE3-CBC`,
  `rcube_config.php:559-562`). Your keyring + rotation design (`cmd/webmail-rotate-key`) is strictly better;
  Roundcube can rotate only by re-encrypting sessions' stored passwords, and a `des_key` change invalidates
  every session password.
- Storing the account password **in `$_SESSION['password']` encrypted with a global key**
  (`rcmail.php:851`, `rcmail.php:2030`). That is a per-request re-decrypt; in Go the vault row + one decrypt
  per request is equivalent, but you should keep the row encrypted per tenant, not under one global key.
- `$_SESSION` as the scratchpad for the active account (`$_SESSION['identity_switch']['cfg']['iid']`) —
  fine in PHP, but in Go it must be a session column, and it must be validated against
  `accounts.user_id` on every read (the plugin only validates on the switch action,
  `AccountSwitcher::switch_account()`; `identity_switch` does not validate `iid` ownership at all, which is
  an IDOR waiting to happen — see §"Risks").
- Sequential per-account IMAP login to count unseen mail (`identity_switch.php:472-520`) — the PHP
  request lifecycle makes this "acceptable". In Go you want a background poller per account with a bounded
  worker pool (your pgx pool sized from user count makes unbounded per-account connections a real risk),
  and a per-account unseen counter cache, not a synchronous fan-out inside a page render.
- Cookie-based credential storage with a UA-derived key (`libs/utils.php`) — hardcoded pepper in source,
  10-year client-side ciphertext. Do not port under any circumstances.
- Regex-mangling the skin HTML (`preg_replace('/<span class="header-title username">.*?<\/span>/i', ...)`)
  to inject the switcher. Your `templates/` are real Go templates; the switcher belongs in a layout partial.
- `identity_select`-style auto-From from headers (`rcmail_sendmail.php:1689` hook) is worth copying
  *conceptually* (pick From by recipient/thread), but it is the only place core touches identity selection
  and it is compose-only.

**Bottom line for your doc/ADR:** do not cite Roundcube as prior art for multiple accounts. Cite it as prior
art for (i) one encrypted password in a server-side session, and (ii) identities as a send-as roster
separate from the mailbox account. If you want multiple accounts, you are designing it yourself; the only
Roundcube-adjacent material is two elastic-only third-party plugins at ~20 stars each, one of which stores
passwords in browser cookies.

## 6. Unknowns / flags

- Whether `captainerd/roundcube-plugin-multiaccount` or `toteph42/identity_switch` are listed in the
  curated plugins.roundcube.net repo: **unverified** (API 404s; I did not scrape the SPA).
- Shallow clone: release tags not fetched, so "shipped in 1.7.x" is inferred from `CHANGELOG.md` +
  `plugins/` directory contents, not from tag diffing.
- I did not run either plugin; all plugin behaviour above is read from source, and both are documented
  elastic-skin-only by their authors.
- `identity_switch` writes `$_SESSION['password'] = $rec['isw_imap_pass']` — the **encrypted** blob, not
  plaintext (`identity_switch.php:463`), relying on `storage_connect` to decrypt-and-override later. That
  ordering works but is fragile; flagged rather than described as a bug because I did not execute it.
