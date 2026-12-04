# Deployment

This is the operator runbook for running the webmail against an existing
postfix + dovecot + postgres stack. For a first install read it top to bottom:
[what you need](#0-what-you-need), [install](#1-install), [put it behind
TLS](#2-put-it-behind-tls), [verify it works](#3-verify-it-works). The Dovecot
and Postfix sections come after those, because the app starts without them and
then misbehaves in ways that look like app bugs.

The webmail is a pure protocol client: it reads mail over IMAP and submits mail
over SMTP, and it keeps its own sessions/cache schema in a Postgres database
that is **separate from** the mail server's auth database. Nothing here requires
changing your mail storage or Dovecot/Postfix auth setup beyond the connection
budget in [Configure Dovecot](#4-configure-dovecot). A small single-instance
install can instead use the optional embedded **SQLite** backend in place of the
Postgres service; that runbook is [SQLite deployments](#8-sqlite-deployments).

Everything below is exercised by the same gate CI runs:

```sh
./scripts/ci.sh   # gofmt, build, vet, govulncheck, race tests, integration suite
```

## 0. What you need

| You need | Why | Runbook |
| --- | --- | --- |
| Go 1.27 and a checkout | to build the three binaries | [Install](#1-install) |
| A Postgres database, or local disk for SQLite | sessions, settings and the envelope/render caches; the mail itself stays in Dovecot | [Install](#1-install) |
| An IMAP account over TLS (993, or STARTTLS) | every page reads through it | [Configure Dovecot](#4-configure-dovecot) |
| An SMTP submission account (587, STARTTLS) | sending, save-to-Sent, invitations | [Verify Postfix submission](#5-verify-postfix-submission) |
| TLS to the browser (a certificate, or a reverse proxy with one) | the session cookies are `__Host-`-prefixed and only an HTTPS origin can set them | [Put it behind TLS](#2-put-it-behind-tls) |

Per-key configuration reference is [`docs/configuration.md`](configuration.md),
which is the complete list; this runbook carries only the values a production
run has to choose.

## 1. Install

The module targets Go 1.27. From a clean checkout:

```sh
go build -o /usr/local/bin/webmail ./cmd/webmail
go build -o /usr/local/bin/webmail-migrate ./cmd/migrate
go build -o /usr/local/bin/webmail-migrate-store ./cmd/webmail-migrate-store
```

`cmd/webmail` is the server; `cmd/migrate` applies pending Postgres migrations
and exits; `cmd/webmail-migrate-store` copies a SQLite deployment's data into
Postgres ([Migrating SQLite to Postgres](#9-migrating-sqlite-to-postgres)) and is only needed for that one-time move. The frontend assets (htmx, CSS, JS, templates) are embedded in the
server binary, so there is no asset-copy step and no npm build.

To verify a checkout before installing, the one-command gate is:

```sh
./scripts/ci.sh
```

It runs `gofmt -l .`, `go build ./...`, `go vet ./...`, `govulncheck ./...`,
the full unit suite under `-race` with a coverage profile, and the integration
suite. Without the dev mail stack and dev Postgres it still passes (those tests
skip); the vulnerability scan is the one step that needs network, because it
resolves the advisory database through the module proxy.

### Create the database and schema

Create a dedicated role and database; the webmail owns its own schema and needs
no access to the mail server's auth tables.

```sh
sudo -u postgres psql -v ON_ERROR_STOP=1 <<'SQL'
CREATE ROLE webmail LOGIN PASSWORD 'change-me';
CREATE DATABASE webmail OWNER webmail;
SQL
```

Then apply the migrations. They live in `migrations/postgres/` (embedded in the
`webmail-migrate` binary), are applied in ascending version order, and are
idempotent — the runner records applied versions in a `schema_migrations` table
and skips them on later runs.

```sh
WEBMAIL_POSTGRES_DSN='postgres://webmail:change-me@127.0.0.1:5432/webmail?sslmode=disable' \
  /usr/local/bin/webmail-migrate
```

The migration flag is `-dsn`, and it defaults to `$WEBMAIL_POSTGRES_DSN`, so the
two forms are equivalent:

```sh
/usr/local/bin/webmail-migrate -dsn 'postgres://...'
```

The schema created by `migrations/postgres/0001_init.sql` …
`0013_render_cache_lifecycle.sql` (the SQLite set runs to
`0014_render_cache_lifecycle.sql`, offset by one because of its `0008` FTS
index) covers `users`, `sessions` (the encrypted password vault), `mailbox_index`
(with the v0.2 `syncing` marker), the `envelope_cache`, login rate-limit
counters, per-user settings, the persisted `message_render` cache, the v0.2
`identities` table, the v0.3 `calendar_prefs` table (per-calendar colour
and visibility; the calendar events themselves live on the CalDAV server), and
the v1.5 `list_density` column on `user_settings`. The
server does **not** run migrations itself,
so always run `webmail-migrate` before starting a new binary (the provided
systemd unit does this in `ExecStartPre`).

### Configure the process

Configuration is one TOML file (path in `WEBMAIL_CONFIG`) plus `WEBMAIL_*`
environment overrides, which always win. Loading is strict: an unknown key, an
unreadable file, an unparseable value, or an invalid combination aborts startup
with an error naming the setting. Start from `config.example.toml`.

The **only required value** is `session.encryption_key`. It must be base64 of
exactly 32 bytes (AES-256) and is best supplied via the environment rather than
the file:

```sh
openssl rand -base64 32   # → WEBMAIL_SESSION_ENCRYPTION_KEY
```

Secrets (`session.encryption_key`, and the Postgres password inside
`postgres.dsn`) must never be committed. In production put them in
`/etc/webmail/webmail.env` (chmod 600, owned by root) and point the unit's
`EnvironmentFile` at it; only non-secret defaults belong in the TOML file.

### Production values

| Setting | Production guidance |
| --- | --- |
| `server.listen_addr` | `127.0.0.1:8080` behind a reverse proxy, or `:443` with TLS enabled. |
| `server.base_url` | The absolute public URL, e.g. `https://mail.example.com` (scheme + host required). |
| `server.tls.enabled` / `cert_file` / `key_file` | Set all three for direct TLS; leave off behind nginx/caddy. |
| `server.trusted_proxies` | The proxy network(s) whose `X-Forwarded-For` is trusted for per-IP login rate limiting, e.g. `["127.0.0.1/32", "::1/128"]`. Empty means the transport peer is always used. |
| `imap.*` / `smtp.*` | Your Dovecot IMAP (993) and Postfix submission (587) endpoints. |
| `postgres.dsn` | The DSN for the database created in [Create the database and schema](#create-the-database-and-schema). |
| `session.encryption_key` | Required; see above. |
| `session.key_id` | A label recorded with each vault ciphertext (e.g. `prod-2026-01`). Rotation is supported: see the keyring + `webmail-rotate-key` procedure in [`docs/configuration.md`](configuration.md#rotating-the-session-encryption-key). |
| `log.level` | `info` (the default) — one line per decision or outcome. `debug` adds the per-message, per-IMAP-command and per-folder records; set it while diagnosing, not permanently. `WEBMAIL_LOG_LEVEL`. |

### The full key reference

Every key, its environment override and its default is tabled in
[`docs/configuration.md`](configuration.md) — `[server]`, `[imap]`,
`[managesieve]`, `[smtp]`, `[storage]`, `[postgres]`, `[sqlite]`, `[session]`,
`[limits]`, `[carddav]`, `[caldav]` and `[log]`. That document owns the
reference: it is updated when a key is added, and this runbook links to it
rather than restating it. The values above are the ones a production run has to
make a decision about; everything else can stay at its default.

Path and secret conventions for the file itself:

- `WEBMAIL_CONFIG` names the TOML file; without it the server runs on the
  built-in development defaults plus environment overrides.
- Secrets (`session.encryption_key`, and the password inside `postgres.dsn`)
  belong in the environment file, never in the TOML file and never in git.
- `[[session.retired_keys]]` is the rotation state — a decrypt-only key kept
  beside the active one. The rotation procedure is in
  [`docs/configuration.md`](configuration.md#rotating-the-session-encryption-key) and
  [ADR-0010](adr/0010-session-key-rotation-keyring.md).

### Install the systemd unit

`systemd/webmail.service` is a ready unit (also shown here so this doc is
self-contained):

```ini
[Unit]
Description=Webmail (self-hosted IMAP/SMTP webmail)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=webmail
Group=webmail
EnvironmentFile=/etc/webmail/webmail.env
ExecStartPre=/usr/local/bin/webmail-migrate
ExecStart=/usr/local/bin/webmail
Restart=on-failure
RestartSec=5s
# /var/lib/webmail: ProtectSystem=strict leaves only this writable, yet the
# documented SQLite deployment keeps sqlite.path there. 0700 and UMask=0077 keep
# the -wal/-shm sidecars, which carry vault pages, out of every other user's
# reach.
StateDirectory=webmail
StateDirectoryMode=0700
UMask=0077
NoNewPrivileges=true
PrivateDevices=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=true
RestrictRealtime=true
LockPersonality=true
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
```

Install and start:

```sh
sudo useradd --system --no-create-home --shell /usr/sbin/nologin webmail
sudo install -d -m 0750 -o root -g webmail /etc/webmail
sudo install -m 0600 -o root -g webmail /dev/null /etc/webmail/webmail.env   # then edit it
sudo install -m 0644 systemd/webmail.service /etc/systemd/system/webmail.service
sudo systemctl daemon-reload
sudo systemctl enable --now webmail
systemctl status webmail
journalctl -u webmail -f
```

`/etc/webmail/webmail.env` holds only the overrides you need, for example:

```sh
WEBMAIL_CONFIG=/etc/webmail/config.toml
WEBMAIL_SERVER_LISTEN_ADDR=127.0.0.1:8080
WEBMAIL_SERVER_BASE_URL=https://mail.example.com
WEBMAIL_SERVER_TRUSTED_PROXIES=127.0.0.1/32
WEBMAIL_SESSION_ENCRYPTION_KEY=<openssl rand -base64 32>
WEBMAIL_POSTGRES_DSN=postgres://webmail:***@127.0.0.1:5432/webmail?sslmode=disable
```

## 2. Put it behind TLS

Two supported shapes. Both end with the browser talking HTTPS; the `__Host-`
cookie prefix makes that a requirement rather than a preference — a browser
accepts a `__Host-` cookie only from a `Secure` HTTPS origin, so a page served
over plain HTTP cannot set the session and a "successful" login lands back on
the sign-in page.

- **Behind nginx/caddy (recommended).** Leave `server.tls` off, bind to
  `127.0.0.1:8080`, set `server.base_url` to the public HTTPS URL, and set
  `server.trusted_proxies` to the proxy's address so login rate limiting sees
  the real client IP. Caddy needs nothing beyond `reverse_proxy 127.0.0.1:8080`
  for a public hostname; nginx needs the usual `proxy_set_header Host`,
  `X-Forwarded-For`, and `X-Forwarded-Proto https` (the message iframe CSP
  derives its origin from `X-Forwarded-Proto`, so this must be correct).
- **Direct TLS.** Set `server.tls.enabled = true` with `tls.cert_file` and
  `tls.key_file`, and `listen_addr` on the public interface. The listener then
  speaks TLS 1.2+ and nothing else: a certificate or key that cannot be loaded
  aborts the start with an error instead of serving cleartext, because a
  cleartext port would also make the browser drop the `Secure` session cookie.

Listener TLS is applied by the server itself (`srv.ServeTLS`), so
`server.tls.enabled` is not a hint for a proxy to act on: either this process
terminates TLS or your proxy does, and a config that sets both is a config with
two certificates, one of them unused.

## 3. Verify it works

Installation is done when both endpoints answer. These are the only two HTTP
surfaces meant for a machine rather than a browser, so a probe never needs a
session:

| Endpoint | Meaning | Behaviour |
| --- | --- | --- |
| `GET /healthz` | **Liveness** — is the process serving? | Always `200 ok`. It deliberately does not touch the database: a liveness probe that depends on a backing service turns that service's outage into a restart loop that destroys in-flight work without fixing anything. |
| `GET /readyz` | **Readiness** — can it serve usefully? | `200 ok` when the storage backend answers within 2s; `503 unavailable` otherwise. |

Both answer with a constant body and nothing else. They are unauthenticated by
necessity, so they disclose no version, no dependency name and no error text; a
readiness failure is logged with its request id instead.

What to wire them to:

- **systemd**: use `/healthz` for a watchdog or `ExecStartPre` check. Do *not*
  restart on `/readyz` — a database outage should not bounce the process.
- **A load balancer or reverse proxy**: probe `/readyz` and take the instance out
  of rotation on `503`, then alert if it stays not-ready.
- **Uptime monitoring**: `/healthz` answers "is it up", `/readyz` answers "is it
  useful".

`200` from `/healthz` together with `503` from `/readyz` means the process is
fine and its database is not: check Postgres (or, on SQLite, disk space and file
permissions) rather than the webmail.

### Stopping and restarting: the graceful drain

`systemctl stop` (or any SIGTERM/SIGINT) is graceful: the server stops accepting,
gives in-flight requests up to **15 s** to finish — a send, an attachment
download, a page render — and then tears the storage backend, the IMAP pool and
the IDLE watchers down in dependency order and exits 0. Only then do Postgres
connections and IMAP connections close, so a restart does not leave the IMAP
server holding IDLE sockets until it times them out.

A `/mail/updates` long poll in flight is the one exception: it holds its response
for up to 25 s, longer than the 15 s drain, so it is closed when the grace window
expires and the browser re-arms against the restarted process. Waiting out a whole
poll cycle on every restart is not worth it. systemd's default `TimeoutStopSec`
(90 s) comfortably covers the drain.

## 4. Configure Dovecot

The webmail connects as a normal IMAP user with the credentials the user typed
at login; no master user or extra Dovecot auth configuration is required. The
following settings matter for a webmail workload.

### Connection budget

The webmail opens up to `imap.pool_size` connections per user (default 3) plus
**up to two IDLE watchers** per user (INBOX plus the folder the browser is
viewing), plus transient workers. Dovecot's per-user, per-IP cap is
`mail_max_userip_connections` (default 10), so the default budget fits, but
raise the cap if you raise `imap.pool_size`. Size it to
`imap.pool_size + 2` with headroom for transient connections:

```conf
# dovecot: 20-imap.conf (or conf.d/10-mail.conf)
imap {
  mail_max_userip_connections = 10
  imap_idle_notify_interval = 2 mins
}
```

Dovecot ≤ 2.3 uses the older `protocol imap { … }` block in
`conf.d/20-imap.conf` instead: `protocol imap { mail_max_userip_connections = 10 }`
(the `imap { … }` settings block is 2.4+ syntax).

`imap_idle_notify_interval` is how often Dovecot sends IDLE notifications /
keep-alives. Longer means fewer wake-ups but more latency before the UI sees
new mail; the default (2 mins) is fine.

### Realtime and NOTIFY

The realtime UI is driven by IMAP `IDLE`, with a live watcher on INBOX plus the
folder the browser is viewing (at most two per user); other folders update on
the next fetch. Dovecot may also advertise the `NOTIFY` extension (RFC 5465),
which **requires the mailbox list index**:

```conf
mailbox_list_index = yes
```

Without it, Dovecot does not offer `NOTIFY`, and the watcher falls back to
IDLE-only behaviour (which is all v0.2 uses anyway, but enabling the list index
also speeds up `STATUS`/`SELECT`).

### Special-use folders

The webmail discovers special-use folders via
`LIST (SPECIAL-USE) RETURN (SPECIAL-USE)` and falls back to name heuristics, but
for a correct Sent/Drafts/Trash/Junk mapping the mailboxes should be declared:

```conf
# dovecot 2.4 mailbox defaults, or explicit mailbox blocks
namespace inbox {
  mailbox Sent   { special_use = \Sent; auto = subscribe }
  mailbox Drafts { special_use = \Drafts; auto = subscribe }
  mailbox Trash  { special_use = \Trash; auto = subscribe }
  mailbox Junk   { special_use = \Junk; auto = subscribe }
}
```

Without the flags the client still works, but "save to Sent after sending" and
the folder badges rely on the special-use mapping.

### List/bodystructure caching

Because the webmail renders message lists from a Postgres envelope cache and
only re-derives fields when the cache is invalid, the batched `FETCH`es go out
less often. Telling Dovecot to persist the fields it can re-serve cheaply still
helps:

```conf
mail_always_cache_fields = imap.envelope imap.bodystructure
```

Mailbox format (`maildir` vs `sdbox`) is invisible to the client over IMAP, but
`sdbox` batches multi-message `FETCH`es better; there is no webmail setting for
this, it is a Dovecot-side choice.

### Quota and ManageSieve are unsupported

Two features ship but are **unsupported from 1.0 onward**, because neither live
path has ever been exercised against a server that provides it:

| Feature | What ships | Why unsupported |
| --- | --- | --- |
| Quota footer (`QUOTA` / `GETQUOTAROOT`) | The client and the footer, with a tested graceful-unavailable path | The reference server runs without the Dovecot quota plugin, so live verification has never run |
| Rules editing (ManageSieve, port 4190) | The client, the rules builder and the raw Sieve editor, config-gated | The reference server refuses 4190, so the client is verified against fakes only |

Both are standard on a postfix + dovecot stack — the Dovecot quota plugin, and
Pigeonhole on 4190 — so the code is kept, and a deployment that has them can use
it. That use is **on you**: a bug in either path will not be caught here.

What *is* tested is the degradation, which is what a deployment without them
hits. A server that does not advertise `QUOTA` produces an unavailable footer
rather than a failed folder load, and a refused ManageSieve port reports the
rules page as unavailable rather than showing no scripts. Neither path hangs:
both are bounded by a timeout.

[`docs/compatibility.md`](compatibility.md) records this in the support envelope,
and the plan of record marks both `unsupported` rather than `deferred`, because
nothing is planned to close them.

## 5. Verify Postfix submission

The webmail submits through the same account it reads with, over STARTTLS on
587, and authenticates with `AUTH PLAIN`/`LOGIN`. Verify the submission service
independently before blaming the webmail.

Advertised ESMTP features on 587 (note `250-STARTTLS` and that `AUTH` appears
only after `STARTTLS`):

```sh
openssl s_client -starttls smtp -crlf -connect mail.example.com:587 -quiet
# EHLO example.com
# → 250-mail.example.com
# → 250-STARTTLS
# → 250-AUTH PLAIN LOGIN
# → 250 8BITMIME
```

End-to-end authentication and a relay-allowed destination:

```sh
openssl s_client -starttls smtp -crlf -connect mail.example.com:587 -quiet
# EHLO example.com
# AUTH PLAIN <base64(\0user\0password)>
# → 235 2.7.0 Authentication successful
# MAIL FROM:<user@example.com>
# RCPT TO:<someone@elsewhere.example>
# → 250 2.1.5 Ok
# DATA ... .
```

The relevant Postfix policy (chrooted Dovecot SASL over `private/auth`):

```conf
submission inet n - y - - smtpd
  -o smtpd_tls_security_level=encrypt
  -o smtpd_sasl_auth_enable=yes
  -o smtpd_sasl_type=dovecot
  -o smtpd_sasl_path=private/auth
  -o smtpd_sasl_security_options=noanonymous
  -o smtpd_sasl_local_domain=$myhostname
  -o smtpd_relay_restrictions=permit_mynetworks,permit_sasl_authenticated,reject_unauth_destination
  -o smtpd_sender_login_maps=pgsql:/etc/postfix/pgsql-virtual.cf
  -o smtpd_sender_restrictions=reject_sender_login_mismatch
```

Two failure modes worth knowing:

- `235 Authentication successful` followed by a relay/AUTH rejection is a
  **policy** problem (`smtpd_relay_restrictions`, `smtpd_sender_login_maps`),
  not an auth problem.
- A webmail send that hangs at dial is usually the network path to 587 being
  blocked or STARTTLS not offered; check `250-STARTTLS` above.

## 6. Back up and restore

This section covers a Postgres-backed deployment. A SQLite deployment backs up
with `VACUUM INTO`, not `pg_dump`; see [SQLite deployments](#8-sqlite-deployments).

The only stateful component on the webmail side is the Postgres database
(sessions, settings, and the envelope/render caches — the mail itself lives in
Dovecot). Back it up with `pg_dump`:

```sh
# custom format, compressed, restorable with pg_restore
pg_dump --format=custom --no-owner \
  'postgres://webmail:***@127.0.0.1:5432/webmail?sslmode=disable' \
  > webmail-$(date +%F).dump

# plain SQL, restorable with psql
pg_dump 'postgres://...' > webmail-$(date +%F).sql
```

Restore into a fresh database (create it and the role first, as in
[Create the database and schema](#create-the-database-and-schema)):

```sh
pg_restore --clean --if-exists --no-owner -d 'postgres://webmail:***@.../webmail' webmail-2026-01-01.dump
# or: psql 'postgres://...' < webmail-2026-01-01.sql
```

Restoring an **older** dump stamps its `schema_migrations` rows, so run
`webmail-migrate` after the restore to re-apply any migrations newer than the
dump. The caches are rebuildable: if you only care about sessions/settings, a
dump is complete, but a lost cache is re-populated from IMAP on the next visit,
so a pure cache backup is not necessary.

## 7. Upgrade and downgrade

Add a row here for every release that ships migrations, and take the backup
column literally.

| Release | Migration pair (Postgres / SQLite) | Adds or drops | Reversible in place? |
| --- | --- | --- | --- |
| v1.0 | none (the v0.9 set) | nothing — the schema is unchanged | yes: binary swap |
| v1.5 | `0008_user_density` / `0009_user_density` | adds `user_settings.list_density` | no: restore the dump |
| v1.9 | `0009_snippet` / `0010_snippet` | adds `envelope_cache.snippet` | no: restore the dump |
| v1.11 | `0010_envelope_decode_state` / `0011_envelope_decode_state` | adds four `envelope_cache` decode columns | no: restore the dump |
| v1.11 quality phase | `0012_date_index` / `0013_date_index` | replaces `envelope_cache_date_idx`, drops seven unread columns | **no**: the dropped data is gone |
| v1.12 | `0011_user_dark_mail` / `0012_user_dark_mail` | adds `user_settings.dark_mail` | no: restore the dump |
| v2.0 | `0013_render_cache_lifecycle` / `0014_render_cache_lifecycle` | adds two `message_render` indexes | yes: binary swap |

The SQLite set is offset by one throughout, because it carries a `0008` FTS
index the Postgres set does not. The per-release sections below say what each
pair does and why; the rationale for a particular column lives in that
release's notes.

**Supported sources: v0.9 only.** An installation older than v0.9 upgrades
through v0.9 first, then to v1.0. Anything further back is not a tested source
(see [`docs/compatibility.md`](compatibility.md)); an untested multi-version jump
is where data loss happens.

To upgrade from v0.9:

1. Take a backup (`pg_dump`, or `VACUUM INTO` on SQLite) — [Back up and restore](#6-back-up-and-restore).
2. Stop the service.
3. Build the new binaries ([Build the binaries](#build-the-binaries)) or drop the release binaries in place.
4. Run migrations: `/usr/local/bin/webmail-migrate` (or let the unit's
   `ExecStartPre` do it). On SQLite the schema is applied at startup instead.
5. `sudo systemctl restart webmail`.
6. Check `GET /readyz` returns `200` before putting the instance back in rotation.
7. Keep the v0.9 binaries and that backup until you are satisfied.

### The v1.0 upgrade changes no schema

**v1.0 adds no migration.** The migration set is byte-for-byte the v0.9 set (seven
shared migrations, plus the SQLite-only FTS index), so step 4 is a no-op that
succeeds and writes nothing, and the schema is identical before and after. The
upgrade is therefore a **binary replacement**: no data migration, no downtime
beyond the restart, and no re-sync (sessions and caches live in the database, so
users stay signed in — the vault ciphertext is untouched).

### Downgrading to v0.9

Because the schema did not change, **a v0.9 binary reads a v1.0 database as-is.**
Downgrading is:

1. Stop the service.
2. Put the v0.9 binaries back.
3. Start it. There is no schema rollback to perform, because none happened.

Two things to know:

- **Migrations are forward-only**, so this safety comes from v1.0 having added
  none — not from being able to undo one. A future 1.x release that adds a
  migration ends the plain binary-swap downgrade; that release's notes must say
  so, and `migrations/schema_test.go`'s `TestMigrationSetIsTheV1GoldenSet` fails
  the moment a migration is added, precisely so that cannot go unnoticed.
- **A session vault key rotated under v1.0 needs its retired key available to a
  v0.9 binary** if you want old rows readable. v0.9 supports
  `[[session.retired_keys]]` the same way, so this means keeping the config,
  not changing it.

### Rolling back without downgrading

If v1.0 misbehaves, the schema lets you stop rather than revert: stop the
service, restore your pre-upgrade dump only if you need the data as it was, and
otherwise simply keep running v0.9 against the current database.

### v1.5 adds a migration, so the plain binary swap ends here

**v1.5 adds two migrations** — `migrations/postgres/0008_user_density.sql` and,
because that set already carries the SQLite-only 0008 FTS index,
`migrations/sqlite/0009_user_density.sql`. Both add one column to
`user_settings`: `list_density text NOT NULL DEFAULT 'auto'`. The column is
additive and defaulted, so an existing row reads back as `auto` — the shape it
already had — and the upgrade itself needs no data step.

What changes is the downgrade story:

- **The v1.5 binary-swap guarantee is retired.** Migrations are forward-only, so
  once `webmail-migrate` has run, nothing obliges a future column to be one an
  older binary tolerates. This particular column is additive and defaulted, and a
  pre-v1.5 binary happens to read the migrated database fine — its explicit
  column lists still name only columns that exist — but that is luck, not a
  compatibility promise, and it does not extend to the next migration. Take a
  `pg_dump` (or `VACUUM INTO` on SQLite) before upgrading and keep the pre-v1.5
  binaries beside it; if a future migration does change a shape an older binary
  reads, rolling back means restoring that dump, not just swapping the binaries.
- The v1.0 binary-swap property above still describes the v0.9 → v1.0 step and
  is left as written for that reason. It does not extend past v1.5.
- `migrations/schema_test.go`'s `TestMigrationSetIsTheV1GoldenSet` pins the set;
  it was extended deliberately here, and it fails again the moment another
  migration lands without the same decision being taken on purpose.

### v1.9 adds a migration too

**v1.9 adds one more migration pair** — `migrations/postgres/0009_snippet.sql`
and `migrations/sqlite/0010_snippet.sql` (the SQLite set is offset by one because
of its 0008 FTS index). Both add one nullable column to `envelope_cache`:
`snippet text`. It holds the list row's preview line, which the message-open path
backfills opportunistically from a body it has already decoded, so it is
additive and needs no data step: an existing row simply has no preview and
renders its subject alone until the message is opened.

The v1.5 downgrade rule stands unchanged: take a `pg_dump` (`VACUUM INTO` on
SQLite) before `webmail-migrate`, and roll back by restoring it rather than by
swapping binaries, because a pre-v1.9 binary's explicit column lists are the only
reason it still reads the migrated database.

### v1.11 adds a migration too

**v1.11 adds one more migration pair** —
`migrations/postgres/0010_envelope_decode_state.sql` and
`migrations/sqlite/0011_envelope_decode_state.sql` (the SQLite set is offset by
one because of its 0008 FTS index). Both add four columns to `envelope_cache`:
`decode_state smallint NOT NULL DEFAULT 0`, `decode_error text NOT NULL DEFAULT
''`, `decode_attempts integer NOT NULL DEFAULT 0` and a nullable
`decode_last_attempt`. They record a message whose header block could not be
parsed: it is no longer dropped from its sync batch, so its row says what was
lost instead of looking like a message with no subject and no sender.

Additive with defaults and no backfill: an existing row reads as a message that
decoded cleanly, which is what every row written before this release did (an
undecodable one used to fail its whole batch and never be cached). The columns
are gone again in the v1.11 migration — no page, handler or query ever read
them, and the mark they recorded was wrong twice over (an empty header section
counted as a clean decode, and a failure mark outlived every later resync while
the attempt count could only ever be 1). Salvage itself did not change: an
unparseable message is still cached from the headers that did parse, and the
sync log still names what was dropped. See "The v1.11 migration pair is the
first one that drops anything" above for the upgrade consequence.

The downgrade rule stands unchanged: take a `pg_dump` (`VACUUM INTO` on SQLite)
before `webmail-migrate`, and roll back by restoring it rather than by swapping
binaries.

### v1.12 adds a migration too

**v1.12 adds one more migration pair** —
`migrations/postgres/0011_user_dark_mail.sql` and
`migrations/sqlite/0012_user_dark_mail.sql` (the SQLite set is offset by one
because of its 0008 FTS index). Both add one column to `user_settings`:
`dark_mail`, a NOT NULL boolean (an INTEGER 0/1 on SQLite) defaulting to true.

It is the reader's dark-mail setting: with it on — the default — a light HTML
email that hard-codes its own white background is inverted inside the sandboxed
message frame when the browser reports a dark colour scheme. Additive with a
default and no backfill: an existing row reads back as true, the behaviour the
release ships, and a reader who wants the old unchanged rendering switches it off
on the settings page (or per message, from the message view).

The downgrade rule stands unchanged: take a `pg_dump` (`VACUUM INTO` on SQLite)
before `webmail-migrate`, and roll back by restoring it rather than by swapping
binaries.

### The v1.11 quality-phase pair (0012/0013) is the first one that drops anything

**The v1.11 quality phase adds one migration pair** —
`migrations/postgres/0012_date_index.sql` and
`migrations/sqlite/0013_date_index.sql` (the SQLite set is offset by one because
of its 0008 FTS index). Every migration before it only added tables, columns or
indexes; this one also removes. It makes two changes:

- **It replaces `envelope_cache_date_idx`.** The index was
  `(user_id, mailbox, uidvalidity, internaldate DESC)`, but every message list
  and every search page with
  `ORDER BY internaldate DESC NULLS LAST, uid DESC`. Postgres puts a `DESC`
  index key's NULLs *first* unless told otherwise and the old key carried no
  `uid` tiebreak, so it could not serve that order and the planner sorted the
  whole folder before applying `LIMIT`. Its replacement is
  `(user_id, mailbox, uidvalidity, internaldate DESC NULLS LAST, uid DESC)`.
  The old index is dropped rather than kept beside the new one: its key is a
  prefix of the new one. SQLite sorts NULLs last under `DESC` already and
  rejects the clause in an index, so its file spells the same key without it.
- **It drops seven columns nothing read.** Four on `envelope_cache`
  (`decode_state`, `decode_error`, `decode_attempts`, `decode_last_attempt`) and
  three on `mailbox_index` (`uid_list`, `sort_field`, `valid`). The decode
  columns recorded per-message salvage bookkeeping that no page, handler or
  query ever read — and recorded it wrongly: an empty header section counted as
  a clean decode, and a failure mark survived every later resync while the
  attempt count could only ever be 1. The `mailbox_index` three were never
  written at all. The salvage behaviour itself is unchanged: an unparseable
  message is still cached from its salvageable headers, with a log line, rather
  than failing its sync batch.

**This one is not reversible in place.** The two index statements could be
replayed backwards, but the seven `DROP COLUMN` statements cannot: their data is
gone, and no down-migration can rebuild decode marks for rows that were never
fully parsed. An operator who needs the previous schema restores the `pg_dump`
(`VACUUM INTO` on SQLite) taken before the upgrade — the same remedy
`webmail-migrate` names when it refuses a schema from a newer build. Take that
dump before running this migration; `webmail-migrate` does not take one for you.

The migration is a drop-and-recreate of one index plus metadata-only column
drops. It rewrites no table, so the downtime is the migration transaction, not a
`VACUUM FULL`; on SQLite, `ALTER TABLE … DROP COLUMN` rewrites the table, which
is why the file says `VACUUM INTO` for the backup.

### v2.0 adds the render-cache lifecycle indexes

**v2.0 adds one migration pair** —
`migrations/postgres/0013_render_cache_lifecycle.sql` and
`migrations/sqlite/0014_render_cache_lifecycle.sql` (the SQLite set is offset by
one because of its `0008` FTS index). It adds two indexes to `message_render`
and changes no column and no row: `message_render_mailbox_uid_idx` on
`(user_id, mailbox, uid)`, which is the lookup that deletes a render alongside
its envelope (the composite primary key also carries the sanitize version, the
images-allowed answer and the UIDVALIDITY, so it cannot answer that), and
`message_render_updated_at_idx` on `(updated_at)`, which is the maintenance
sweep's age bound. Before this pair the cache had no lifecycle: every message
ever opened left a row that nothing removed.

Additive with no backfill — an existing cache keeps every row it has and the
previous binary still reads and writes the table, so the binary swap is
reversible and the backup rule of taking a `pg_dump` (`VACUUM INTO` on SQLite)
before `webmail-migrate` is the whole backup story.

## 8. SQLite deployments

The v0.7 release adds an embedded SQLite backend for small single-instance
installs. **Postgres remains the default**, so an existing deployment is
untouched. Choose SQLite in config:

```toml
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/webmail/webmail.sqlite3"
```

The equivalent environment overrides are `WEBMAIL_STORAGE_DRIVER=sqlite` and
`WEBMAIL_SQLITE_PATH=…`. A `config.toml` with no `[storage]` section still
starts on Postgres, because `storage.driver` defaults to `postgres`.

There is **no migration *into* SQLite**: SQLite is the fresh-install path.
Adopting it means pointing the webmail at the same Dovecot/Postfix accounts and
letting the envelope cache rebuild itself on first visit (the mail itself already
lives in Dovecot). An existing Postgres deployment is not moved to SQLite by the
app — Postgres is the scale answer, and the supported direction is the reverse
(SQLite → Postgres).

The app creates the schema on first start, so `ExecStartPre=/usr/local/bin/webmail-migrate`
in the systemd unit is a harmless idempotent re-run for SQLite; keep it.

### Hard constraints

- **Local disk only.** WAL mode does not work over a network filesystem, and
  SQLite's own checklist warns that network-filesystem locking bugs can corrupt
  a database. Put the file on local storage (a local disk or block device),
  never NFS/SMB.
- **One instance per file.** SQLite allows one writer at a time. The app is
  already single-process, so this fits; do not run two servers against the same
  file, and there is no horizontal scale-out.

### File permissions

The `sessions` table holds the **AES-GCM-encrypted password vault**, so treat
the database file like the Postgres credentials: `0600`, owned by the service
user, in a directory only that user can write. The `-wal` and `-shm` sidecars
must be owned by the same user.

```sh
sudo install -d -m 0750 -o webmail -g webmail /var/lib/webmail
sudo install -m 0600 -o webmail -g webmail /dev/null /var/lib/webmail/webmail.sqlite3
```

The app creates the schema and the sidecar files on first start.

### Runtime defaults

The backend pins its connection parameters through the DSN, so they apply to
every pooled connection: `journal_mode=WAL` (readers do not block the writer),
`busy_timeout(5000)` (a contended writer waits up to 5 s rather than failing),
`foreign_keys(1)` (the schema's `ON DELETE` cascades are enforced),
`_txlock=immediate` (write transactions lock up front), and `synchronous=NORMAL`
(the usual WAL pairing: durable across a process crash, with a small window
across power loss). The pool is bounded (8 open / 8 idle).

The app enables **OFD locks** itself, before the first connection opens, on
Linux. That matters because a POSIX record lock belongs to the `(process,
inode)` pair: an unrelated `os.File.Close()` anywhere in the process can
silently strip SQLite's transaction locks, while an OFD lock belongs to the open
file description and survives the close. No configuration is required for this.
Where OFD locks are unavailable (any platform but Linux, or a kernel that
rejects them) startup continues on POSIX locks; the mode actually in effect is
logged at debug level just after the connection opens, so a surprise fallback is
visible. `MODERNC_SQLITE_OFD_LOCK` stays a real escape hatch: setting it takes
precedence over the app's default, so `MODERNC_SQLITE_OFD_LOCK=0` switches OFD
locks back off.

### Backup

Do **not** `cp` the file while the server runs. The `-wal` and `-shm` files are
part of the database state, so a copy of the `.sqlite3` alone can lose
committed transactions. Use SQLite's online backup, which takes a consistent
snapshot and also compacts it:

```sh
sqlite3 /var/lib/webmail/webmail.sqlite3 \
  "VACUUM INTO '/var/backups/webmail-$(date +%F).sqlite3'"
```

`VACUUM INTO` is safe while the server runs. The result is an ordinary database
file: to restore, stop the server, replace `webmail.sqlite3`, delete any stale
`-wal`/`-shm` sidecars, and start the service.

`sqlite3` here is the standard SQLite command-line tool, which is a separate
package from the app binary; the app links the CGO-free Go driver and ships no
CLI.

### Maintenance

- **`PRAGMA optimize` on shutdown** (and/or periodically) keeps the query
  planner's statistics current. Run it against a stopped server, or take the
  backup first.
- **`ANALYZE` after large syncs** — a big cold sync changes the index
  statistics the planner uses.
- **`PRAGMA integrity_check`** as a periodic health check; anything other than
  `ok` needs investigation before the next backup.

```sh
sqlite3 /var/lib/webmail/webmail.sqlite3 "PRAGMA optimize;"
sqlite3 /var/lib/webmail/webmail.sqlite3 "ANALYZE;"
sqlite3 /var/lib/webmail/webmail.sqlite3 "PRAGMA integrity_check;"
```

- **Search index repair.** The FTS5 search index (`envelope_fts`) is maintained
  by triggers on every write, so it needs no periodic maintenance. If it is ever
  suspected wrong — the classic case is an in-place `VACUUM` that renumbered
  `envelope_cache` rowids — rebuild it on a **stopped** server by re-firing the
  same trigger the migration's backfill uses:

  ```sh
  sqlite3 /var/lib/webmail/webmail.sqlite3 "UPDATE envelope_cache SET envelope = envelope;"
  ```

  The app has no call that does this — the statement above *is* the repair — and
  nothing wires a rebuild into the periodic sweep: it rewrites every row
  (O(rows) writes), not a no-op, so it stays an operator-run step. The
  documented backup path (`VACUUM INTO`) does not rewrite the source, so a
  normal backup never needs this.

## 9. Migrating SQLite to Postgres

An instance that started on the embedded SQLite backend can graduate to
Postgres when it grows — more users, write concurrency, or a hosted database.
The direction is one-way: Postgres is the scale answer, and there is no
Postgres-to-SQLite tool. The `webmail-migrate-store` command does the copy; it
reuses the server's connection wiring and migration runner, but reads and writes
rows directly with raw SQL because the repositories cannot enumerate a table.

### Procedure

1. **Stop the server.** The copy is a consistent snapshot only while nothing is
   writing: `sudo systemctl stop webmail`.
2. **Keep the SQLite file.** Take a `VACUUM INTO` backup and migrate *from the
   backup*, so the live file is never touched and you keep a rollback point:

   ```sh
   sqlite3 /var/lib/webmail/webmail.sqlite3 \
     "VACUUM INTO '/var/backups/webmail-$(date +%F).sqlite3'"
   ```

   The tool brings the **source copy** up to the current SQLite schema before it
   copies a row, using the same additive migrations the server applies on open,
   so a backup taken by an older release needs no separate upgrade step. That
   writes to the file, so it must be writable — another reason to run against
   the backup rather than the live file.

3. **Run the tool.** It defaults to `sqlite.path` and `postgres.dsn` from the
   config; the flags below point it at the backup and the destination explicitly:

   ```sh
   webmail-migrate-store \
     -config /etc/webmail/config.toml \
     -sqlite /var/backups/webmail-2026-01-01.sqlite3 \
     -postgres-dsn 'postgres://webmail@db-host/webmail'
   ```

   Omitting `-sqlite` or `-postgres-dsn` makes the tool fall back to the config
   file, and loading that full server config requires
   `WEBMAIL_SESSION_ENCRYPTION_KEY` in the environment — even though the copy
   itself never needs the key. Passing both flags explicitly, as above, avoids
   loading the server config and so needs no key. A `-postgres-schema` flag
   directs the migration into a named Postgres schema (its `search_path`); the
   schema must already exist and the tool creates its tables there, so omit it
   for the default `public`.

   It copies `users`, `sessions`, `identities`, `user_settings`,
   `calendar_prefs`, `mailbox_index`, and `envelope_cache`. The session rows move
   as-is: the stored password vault is AES-GCM ciphertext keyed by `key_id`, so
   nothing is re-encrypted and the same key configuration keeps working. Two
   tables are skipped by default and can be opted in:

   - `message_render` — a cache; the app sanitizes and re-renders on first open.
     Copy it with `-include-render-cache` if you want the cache warm.
   - `rate_limit` — transient login counters that expire on their own. Copy it
     with `-include-rate-limit` only if you care about the current windows.

4. **Check the report.** The tool prints a per-table source/destination row
   count and advances the Postgres identity sequences so the next created user
   or identity gets a fresh id. If any table's counts disagree it prints the
   table and both counts and **exits non-zero** without claiming success.

   The copy is **idempotent and resumable**: every table upserts on its primary
   key, so if a run is interrupted (or the row-count check fails), fix the cause
   and run the same command again — it continues instead of duplicating. Run it
   against an empty destination, or one already holding the same dataset; a
   destination with unrelated rows can make a count mismatch (or an overwrite on
   a colliding primary key).

5. **Point the config at Postgres.** Set `storage.driver = "postgres"` (or
   delete the `[storage]` section, since `postgres` is the default) and make sure
   `[postgres] dsn` names the destination:

   ```toml
   [storage]
   driver = "postgres"

   [postgres]
   dsn = "postgres://webmail@db-host/webmail"
   ```

   The `[sqlite]` settings can stay; they are ignored unless the driver is
   `sqlite`.

6. **Start the server.** `sudo systemctl start webmail`. The unit's
   `ExecStartPre=/usr/local/bin/webmail-migrate` re-applies the Postgres
   migrations (the store tool already did, but this is idempotent), and logins
   resume against the same accounts, sessions, and preferences.

To roll back before anyone logs in on Postgres, stop the server, set
`storage.driver = "sqlite"` again, and start it — the original file and backup
are untouched by the migration.

## 10. Optional: coming from Roundcube

There is no import tool in v0.1 — the data models differ (Roundcube's unified
`users`/`cache_*` tables versus this app's per-user cache keyed on
`(user_id, mailbox, uidvalidity, uid)`). In practice a migration only needs the
mail itself, which already lives in Dovecot, so the simplest path is to point
the webmail at the same Dovecot and Postfix and let users log in; the envelope
cache rebuilds itself on first visit (see the cold-sync caveat in
`docs/benchmarks.md`). Roundcube contacts/identities do not carry over:
contacts live on the CardDAV server and identities in this app's own tables, and
nothing imports Roundcube's cache tables.

## 11. Release dry run

Releases publish from the separate `Release` workflow
(`.gitea/workflows/release.yaml`), triggered only by `v*` tags and with no
path filters, so a tag can never be skipped by `paths-ignore` (gitea#34223, a
Gitea bug where path filters are evaluated on tag pushes too).

A release is cut only after `./scripts/ci.sh` passes, and that gate includes
`govulncheck ./...`, so a tag is never published while an advisory is reachable
from this module's call graph. The `Release` workflow itself does not run
`govulncheck`: a tag build has no advisory-database availability guarantee, and
the workflow keeps to the job-scoped `GITEA_TOKEN` with no repository secret.

To exercise the path before cutting a real release:

1. Pick a code commit (a release tag sits on code, not a docs-only change) and
   add a throwaway `## [v0.0.0-dryrun]` section to `CHANGELOG.md`. **Commit that
   edit** before tagging — the tag points at the commit tree, so tagging HEAD
   without committing leaves the section out and the run fails at the release
   notes check. Then push the tag:
   `git tag v0.0.0-dryrun && git push origin v0.0.0-dryrun`.
2. In Gitea, confirm the `Release` workflow actually starts — this proves path
   filters do not skip tag runs.
3. Check the release body matches the `## [v0.0.0-dryrun]` CHANGELOG section,
   and that the built binary reports the tag:
   `./webmail-linux-amd64 -version`.
4. Delete the throwaway tag and release:
   `git push --delete origin v0.0.0-dryrun` and remove the release in the Gitea
   UI, then revert the temporary `CHANGELOG.md` section.

