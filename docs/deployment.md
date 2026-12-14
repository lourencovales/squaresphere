# Deployment

This is the operator runbook for running Squaresphere against an existing
Postfix + Dovecot + Postgres stack.

Sections 0 to 5 are the install sequence, in order. Configure Dovecot last: the
app starts without it and then misbehaves in ways that look like app bugs. The
unnumbered sections are tasks you come back to: backing up, upgrading, running
on SQLite, and migrating from SQLite to Postgres.

Squaresphere is a pure protocol client: it reads mail over IMAP and submits mail
over SMTP, and keeps its own sessions and cache schema in a database separate
from the mail server's auth database. Nothing here requires changing your mail
storage or Dovecot/Postfix auth setup beyond the connection budget in
[Configure Dovecot](#5-configure-dovecot). A small single-instance install can
use the embedded **SQLite** backend instead of Postgres; see
[SQLite deployments](#sqlite-deployments).

Per-key configuration reference is [`configuration.md`](configuration.md). This
runbook carries only the values a production run has to choose.

## 0. What you need

| You need | Why | Runbook |
| --- | --- | --- |
| Go 1.27.1 or later and a checkout | to build the binaries | [Install](#1-install) |
| A Postgres database, or local disk for SQLite | sessions, settings and the envelope/render caches; the mail itself stays in Dovecot | [Install](#1-install) |
| An IMAP account over TLS (993, or STARTTLS) | every page reads through it | [Configure Dovecot](#5-configure-dovecot) |
| An SMTP submission account (587 with STARTTLS, or 465 with implicit TLS) | sending, save-to-Sent, invitations | [Install](#1-install) |
| TLS to the browser (a certificate, or a reverse proxy with one) | the session cookies are `__Host-`-prefixed and only an HTTPS origin can set them | [Put it behind TLS](#2-put-it-behind-tls) |

## 1. Install

From a clean checkout:

```sh
go build -o /usr/local/bin/squaresphere ./cmd/squaresphere
go build -o /usr/local/bin/squaresphere-migrate ./cmd/migrate
go build -o /usr/local/bin/squaresphere-migrate-store ./cmd/squaresphere-migrate-store
go build -o /usr/local/bin/squaresphere-rotate-key ./cmd/squaresphere-rotate-key
```

`cmd/squaresphere` is the server and the only binary a routine deployment needs:
it applies pending Postgres migrations itself at startup. `cmd/migrate` is the
manual runner; `cmd/squaresphere-migrate-store` copies a SQLite deployment's
data into Postgres ([Migrating SQLite to Postgres](#migrating-sqlite-to-postgres));
`cmd/squaresphere-rotate-key` re-encrypts the session vault when you rotate the
session encryption key ([Rotating the session encryption key](configuration.md#rotating-the-session-encryption-key)),
run offline while the server is stopped. Frontend assets are embedded in the
server binary; there is no asset-copy step and no npm build.

### Create the database and schema

Create a dedicated role and database; Squaresphere owns its own schema and needs
no access to the mail server's auth tables.

```sh
sudo -u postgres psql -v ON_ERROR_STOP=1 <<'SQL'
CREATE ROLE squaresphere LOGIN PASSWORD 'change-me';
CREATE DATABASE squaresphere OWNER squaresphere;
SQL
```

The server applies pending migrations at startup by default (`storage.auto_migrate
= false` declines it). The first start against an empty database creates the
schema; a later start migrates an older schema before the listener opens. The
runner records applied versions in `schema_migrations` and takes a migration
advisory lock, so a starting server and an explicit run serialize.

The manual run is available for an explicit DDL step or when `auto_migrate` is
off. The environment form loads the full configuration and therefore needs the
required `session.encryption_key`:

```sh
openssl rand -base64 32   # → SQUARESPHERE_SESSION_ENCRYPTION_KEY

SQUARESPHERE_SESSION_ENCRYPTION_KEY='<paste the base64 value>' \
SQUARESPHERE_POSTGRES_DSN='postgres://squaresphere:change-me@127.0.0.1:5432/squaresphere?sslmode=disable' \
  /usr/local/bin/squaresphere-migrate
```

The `-dsn` flag instead opens the database directly, without loading the
configuration, so it needs no session key:

```sh
/usr/local/bin/squaresphere-migrate -dsn 'postgres://...'
```

The schema covers accounts, sessions (the encrypted password vault), settings,
identities, per-calendar preferences, the envelope cache and the persisted
render cache. Keep `squaresphere-migrate` in lockstep with the server binary when
you run it by hand: both embed the migration set, and an older migrate binary
can report "up to date" while the server expects columns the database does not
have.

### Configure the process

Configuration is one TOML file (path in `SQUARESPHERE_CONFIG`) plus
`SQUARESPHERE_*` environment overrides, which always win. Loading is strict: an
unknown key, an unreadable file, an unparseable value or an invalid combination
aborts startup with an error naming the setting. Start from
[`../config.example.toml`](../config.example.toml).

The only required value is `session.encryption_key`: base64 of exactly 32 bytes
(AES-256). Prefer the environment over the file. Secrets (`session.encryption_key`
and the Postgres password in `postgres.dsn`) must never be committed; in
production put them in `/etc/squaresphere/squaresphere.env` (chmod 600, owned by
root) and point the unit's `EnvironmentFile` at it. Only non-secret defaults
belong in the TOML file.

Production values to decide:

| Setting | Production guidance |
| --- | --- |
| `server.listen_addr` | `127.0.0.1:8080` behind a reverse proxy, or `:443` with TLS enabled. |
| `server.base_url` | The absolute public URL, e.g. `https://mail.example.com` (scheme + host required). |
| `server.tls.enabled` / `cert_file` / `key_file` | Set all three for direct TLS; leave off behind nginx/caddy. |
| `server.trusted_proxies` | The proxy network(s) whose `X-Forwarded-For` is trusted for login rate limiting, e.g. `["127.0.0.1/32", "::1/128"]`. Empty means the transport peer is always used. |
| `imap.*` / `smtp.*` | Your Dovecot IMAP (993) and Postfix submission (587) endpoints. |
| `postgres.dsn` | The DSN for the database created above. |
| `session.encryption_key` | Required; see above. |
| `session.key_id` | A label recorded with each vault ciphertext (e.g. `prod-2026-01`); rotation is in [`configuration.md`](configuration.md#rotating-the-session-encryption-key). |
| `log.level` | `info` (default) — one line per decision or outcome. `debug` adds per-message and per-IMAP-command records; set it while diagnosing, not permanently. |

Every other key, override and default is in
[`configuration.md`](configuration.md).

### Install the systemd unit

[`../systemd/squaresphere.service`](../systemd/squaresphere.service) is the only
copy of the unit; this document does not restate its directives. Read it before
installing: `ProtectSystem=strict` makes only `StateDirectory` and any
`ReadWritePaths` writable, and `UMask=0077` with `StateDirectoryMode=0700` keeps
SQLite sidecar files out of every other user's reach.

```sh
sudo useradd --system --no-create-home --shell /usr/sbin/nologin squaresphere
sudo install -d -m 0750 -o root -g squaresphere /etc/squaresphere
sudo install -m 0600 -o root -g squaresphere /dev/null /etc/squaresphere/squaresphere.env   # then edit it
sudo install -m 0644 systemd/squaresphere.service /etc/systemd/system/squaresphere.service
sudo systemctl daemon-reload
sudo systemctl enable --now squaresphere
systemctl status squaresphere
journalctl -u squaresphere -f
```

`/etc/squaresphere/squaresphere.env` holds only the overrides you need, for
example:

```sh
SQUARESPHERE_CONFIG=/etc/squaresphere/config.toml
SQUARESPHERE_SERVER_LISTEN_ADDR=127.0.0.1:8080
SQUARESPHERE_SERVER_BASE_URL=https://mail.example.com
SQUARESPHERE_SERVER_TRUSTED_PROXIES=127.0.0.1/32
SQUARESPHERE_SESSION_ENCRYPTION_KEY=<openssl rand -base64 32>
SQUARESPHERE_POSTGRES_DSN=postgres://squaresphere:***@127.0.0.1:5432/squaresphere?sslmode=disable
```

## 2. Put it behind TLS

Both supported shapes end with the browser talking HTTPS. The `__Host-` cookie
prefix makes that a requirement: a browser accepts a `__Host-` cookie only from
a `Secure` HTTPS origin, so a page served over plain HTTP cannot set the session
and a login lands back on the sign-in page.

- **Behind nginx/caddy (recommended).** Leave `server.tls` off, bind to
  `127.0.0.1:8080`, set `server.base_url` to the public HTTPS URL, and set
  `server.trusted_proxies` to the proxy's address so login rate limiting sees
  the real client IP.

  ```caddyfile
  # Caddyfile — TLS and ACME are automatic; nothing else is needed.
  squaresphere.example.com {
  	reverse_proxy 127.0.0.1:8080
  }
  ```

  Caddy does not buffer `text/event-stream` responses by default. Under nginx
  the stream at `/mail/events` must not be buffered; the app sends
  `X-Accel-Buffering: no` on it, which nginx honours for proxied responses.

  ```nginx
  # nginx — the https server block for the public hostname; certificate
  # directives are the usual ones and are not repeated here.
  server {
      listen 443 ssl;
      server_name squaresphere.example.com;

      location / {
          proxy_pass http://127.0.0.1:8080;
          proxy_set_header Host $host;
          proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
          # The message iframe's CSP derives its origin from this header:
          proxy_set_header X-Forwarded-Proto $scheme;
      }
  }
  ```

  Caddy sets `Host`, `X-Forwarded-For` and `X-Forwarded-Proto` itself; nginx
  needs the three headers above, and `X-Forwarded-Proto https` must actually say
  https — the message iframe CSP derives its origin from it.

- **Direct TLS.** Set `server.tls.enabled = true` with `tls.cert_file` and
  `tls.key_file`, and `listen_addr` on the public interface. The listener then
  speaks TLS 1.2+ and nothing else: a certificate or key that cannot be loaded
  aborts the start instead of serving cleartext.

Either this process terminates TLS or your proxy does; setting `server.tls` and
a TLS-terminating proxy is two certificates, one of them unused.

## 3. Verify it works

| Endpoint | Meaning | Behaviour |
| --- | --- | --- |
| `GET /healthz` | **Liveness** — is the process serving? | Always `200 ok`. It deliberately does not touch the database: a liveness probe that depends on a backing service turns that service's outage into a restart loop. |
| `GET /readyz` | **Readiness** — can it serve usefully? | `200 ok` when the storage backend answers within 2s; `503 unavailable` otherwise. |

Both answer with a constant body and no version, dependency name or error text;
a readiness failure is logged with its request id.

Wire `/healthz` to a systemd watchdog or `ExecStartPre` check; do not restart on
`/readyz`. A load balancer should probe `/readyz` and take the instance out on
`503`. `200` from `/healthz` with `503` from `/readyz` means the process is fine
and its database is not: check Postgres (or, on SQLite, disk space and file
permissions) rather than Squaresphere.

## 4. Stopping and restarting: the graceful drain

`systemctl stop` (or SIGTERM/SIGINT) stops accepting, gives in-flight requests
up to **15 s** to finish, then tears down the storage backend, the IMAP pool and
the IDLE watchers in dependency order and exits 0. Postgres and IMAP connections
close only then, so a restart does not leave the IMAP server holding IDLE
sockets until it times them out.

A `/mail/events` stream is the one exception: it holds its response open
indefinitely, so it is closed when the grace window expires and the browser
reconnects against the restarted process. systemd's default `TimeoutStopSec`
(90 s) covers the drain.

## 5. Configure Dovecot

Squaresphere connects as a normal IMAP user with the credentials the user typed
at login; no master user or extra Dovecot auth configuration is required. These
settings matter for a mail workload:

### Connection budget

Squaresphere opens up to `imap.pool_size` connections per user (default 3) plus
**up to two IDLE watchers** per user (INBOX plus the folder the browser is
viewing), plus transient workers. Dovecot's per-user, per-IP cap is
`mail_max_userip_connections` (default 10), so the default budget fits; raise it
if you raise `imap.pool_size`. Size it to `imap.pool_size + 2` with headroom:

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

`imap_idle_notify_interval` is how often Dovecot sends IDLE notifications and
keep-alives; longer means fewer wake-ups and more latency before the UI sees
new mail.

### Realtime

The realtime UI is driven by IMAP `IDLE`, with a live watcher on INBOX plus the
folder the browser is viewing (at most two per user); other folders update on
the next fetch.

### Special-use folders

Squaresphere discovers special-use folders via
`LIST (SPECIAL-USE) RETURN (SPECIAL-USE)` and falls back to name heuristics, but
declare the mailboxes for a correct Sent/Drafts/Trash/Junk mapping:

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
the folder badges rely on the mapping.

### List/bodystructure caching

Squaresphere renders message lists from its envelope cache and only re-derives
fields when the cache is invalid, so batched `FETCH`es go out less often.
Telling Dovecot to persist the fields it can re-serve cheaply still helps:

```conf
mail_always_cache_fields = imap.envelope imap.bodystructure
```

Mailbox format (`maildir` vs `sdbox`) is invisible to the client over IMAP, but
`sdbox` batches multi-message `FETCH`es better; that is a Dovecot-side choice.

## Back up and restore

This section covers a Postgres-backed deployment. A SQLite deployment backs up
with `VACUUM INTO`; see [SQLite deployments](#sqlite-deployments).

The only stateful component on the Squaresphere side is the Postgres database
(sessions, settings and the envelope/render caches — the mail itself lives in
Dovecot). Back it up with `pg_dump`:

```sh
# custom format, compressed, restorable with pg_restore
pg_dump --format=custom --no-owner \
  'postgres://squaresphere:***@127.0.0.1:5432/squaresphere?sslmode=disable' \
  > squaresphere-$(date +%F).dump

# plain SQL, restorable with psql
pg_dump 'postgres://...' > squaresphere-$(date +%F).sql
```

Restore into a fresh database (create it and the role first, as above):

```sh
pg_restore --clean --if-exists --no-owner -d 'postgres://squaresphere:***@.../squaresphere' squaresphere-2026-01-01.dump
# or: psql 'postgres://...' < squaresphere-2026-01-01.sql
```

Restoring an **older** dump stamps its `schema_migrations` rows, so run
`squaresphere-migrate` after the restore to re-apply any migrations newer than
the dump. Caches are rebuildable: a lost cache is re-populated from IMAP on the
next visit, so a pure cache backup is not necessary.

## Upgrading in place

Migrations are forward-only; there is no supported downgrade.

1. Take a backup ([Back up and restore](#back-up-and-restore)) and keep it —
   the backup is your only rollback.
2. Stop the service: `sudo systemctl stop squaresphere`.
3. Replace the binaries ([Install](#1-install)). The server applies pending
   Postgres migrations itself at startup — no separate step. On SQLite the
   schema is applied at startup the same way; if you set
   `storage.auto_migrate = false`, run `/usr/local/bin/squaresphere-migrate` (or
   the unit's `ExecStartPre`) before starting, and keep it in lockstep with the
   server binary.
4. `sudo systemctl restart squaresphere`, then check that `GET /readyz` returns
   `200` ([Verify it works](#3-verify-it-works)) before returning the instance
   to rotation.
5. Keep the previous binary and backup until you are satisfied.

## SQLite deployments

SQLite suits small single-instance installs. Postgres remains the default, so an
existing deployment is untouched. Choose SQLite in config:

```toml
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"
```

The equivalent environment overrides are `SQUARESPHERE_STORAGE_DRIVER=sqlite` and
`SQUARESPHERE_SQLITE_PATH=…`. A `config.toml` with no `[storage]` section still
starts on Postgres.

There is **no migration into SQLite**: SQLite is the fresh-install path.
Adopting it means pointing Squaresphere at the same Dovecot/Postfix accounts and
letting the envelope cache rebuild on first visit. The supported direction is
the reverse ([SQLite to Postgres](#migrating-sqlite-to-postgres)).

The app creates the schema when it opens the database file.

### Hard constraints

- **Local disk only.** WAL mode does not work over a network filesystem, and
  network-filesystem locking bugs can corrupt a database. Use local storage,
  never NFS/SMB.
- **One instance per file.** SQLite allows one writer at a time. Do not run two
  servers against the same file, and there is no horizontal scale-out.

### File permissions

The `sessions` table holds the encrypted password vault, so treat the database
file like the Postgres credentials: `0600`, owned by the service user, in a
directory only that user can write. The `-wal` and `-shm` sidecars must be owned
by the same user.

```sh
sudo install -d -m 0750 -o squaresphere -g squaresphere /var/lib/squaresphere
sudo install -m 0600 -o squaresphere -g squaresphere /dev/null /var/lib/squaresphere/squaresphere.sqlite3
```

The app creates the schema and the sidecar files on first start.

### Runtime defaults

The DSN pins the connection parameters: `journal_mode=WAL`, `busy_timeout(5000)`,
`foreign_keys(1)`, `_txlock=immediate` and `synchronous=NORMAL`. The pool is
bounded at 8 open / 8 idle. On Linux the app enables OFD locks before the first
connection opens; setting `MODERNC_SQLITE_OFD_LOCK` overrides that choice.

### Backup

Do **not** `cp` the file while the server runs. The `-wal` and `-shm` files are
part of the database state, so a copy of the `.sqlite3` alone can lose committed
transactions. Use SQLite's online backup:

```sh
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 \
  "VACUUM INTO '/var/backups/squaresphere-$(date +%F).sqlite3'"
```

`VACUUM INTO` is safe while the server runs. To restore, stop the server,
replace `squaresphere.sqlite3`, delete any stale `-wal`/`-shm` sidecars, and
start the service.

`sqlite3` is the standard SQLite command-line tool, a separate package from the
app binary.

### Maintenance

Run `PRAGMA optimize` periodically or on shutdown, `ANALYZE` after large syncs,
and `PRAGMA integrity_check` as a periodic health check:

```sh
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "PRAGMA optimize;"
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "ANALYZE;"
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "PRAGMA integrity_check;"
```

- **Search index repair.** The FTS5 search index (`envelope_fts`) is maintained
  by triggers on every write. If it is ever suspected wrong — the classic case
  is an in-place `VACUUM` that renumbered `envelope_cache` rowids — rebuild it on
  a **stopped** server:

  ```sh
  sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "UPDATE envelope_cache SET envelope = envelope;"
  ```

  This rewrites every row, so it is an operator-run step, not routine
  maintenance. The documented backup path (`VACUUM INTO`) does not rewrite the
  source, so a normal backup never needs it.

## Migrating SQLite to Postgres

An instance that started on SQLite can move to Postgres when it grows — more
users, write concurrency, or a hosted database. The direction is one-way.
`squaresphere-migrate-store` does the copy.

1. **Stop the server.** The copy is a consistent snapshot only while nothing is
   writing: `sudo systemctl stop squaresphere`.
2. **Keep the SQLite file.** Take a `VACUUM INTO` backup and migrate *from the
   backup*, so the live file is never touched:

   ```sh
   sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 \
     "VACUUM INTO '/var/backups/squaresphere-$(date +%F).sqlite3'"
   ```

   The tool brings the source copy up to the current SQLite schema before it
   copies a row, so a backup taken by an older release needs no separate
   upgrade step. That writes to the file, so run against the backup rather than
   the live file.

3. **Run the tool.** It defaults to `sqlite.path` and `postgres.dsn` from the
   config; the flags below point it at the backup and destination explicitly:

   ```sh
   squaresphere-migrate-store \
     -config /etc/squaresphere/config.toml \
     -sqlite /var/backups/squaresphere-2026-01-01.sqlite3 \
     -postgres-dsn 'postgres://squaresphere@db-host/squaresphere'
   ```

   Omitting `-sqlite` or `-postgres-dsn` falls back to the config file, and
   loading the full server config requires `SQUARESPHERE_SESSION_ENCRYPTION_KEY`
   in the environment — even though the copy never needs the key. Passing both
   flags explicitly avoids loading the server config. `-postgres-schema` directs
   the copy into a named Postgres schema (its `search_path`); the schema must
   already exist. Omit it for the default `public`.

   It copies `users`, `sessions`, `identities`, `user_settings`,
   `calendar_prefs`, `mailbox_index` and `envelope_cache`. Session rows move
   as-is: the stored password vault is keyed by `key_id`, so nothing is
   re-encrypted and the same key configuration keeps working. Two tables are
   skipped by default:

   - `message_render` — a cache; copy it with `-include-render-cache` if you
     want the cache warm.
   - `rate_limit` — transient login counters; copy it with
     `-include-rate-limit` only if you care about the current windows.

4. **Check the report.** The tool prints a per-table source/destination row
   count and advances the Postgres identity sequences so the next created user
   or identity gets a fresh id. If any table's counts disagree it prints the
   table and both counts and exits non-zero.

   The copy is idempotent and resumable: every table upserts on its primary key,
   so if a run is interrupted, fix the cause and run the same command again. Run
   it against an empty destination or one holding the same dataset.

5. **Point the config at Postgres.** Set `storage.driver = "postgres"` (or
   delete the `[storage]` section) and make sure `[postgres] dsn` names the
   destination:

   ```toml
   [storage]
   driver = "postgres"

   [postgres]
   dsn = "postgres://squaresphere@db-host/squaresphere"
   ```

   `[sqlite]` settings can stay; they are ignored unless the driver is `sqlite`.

6. **Start the server.** `sudo systemctl start squaresphere`. The server applies
   pending Postgres migrations at startup; the store tool already brought the
   destination schema up, so this is an idempotent re-run. Logins resume against
   the same accounts, sessions and preferences.

To roll back before anyone logs in on Postgres, stop the server, set
`storage.driver = "sqlite"` again, and start it — the original file and backup
are untouched by the migration.
