# Deployment

This is the operator runbook for running Squaresphere against an existing
Postfix + Dovecot + Postgres stack.

Sections 0 to 5 are the install sequence, in order: [what you need](#0-what-you-need),
[install](#1-install), [put it behind TLS](#2-put-it-behind-tls),
[verify it works](#3-verify-it-works),
[stopping and restarting](#4-stopping-and-restarting-the-graceful-drain), and
[configure Dovecot](#5-configure-dovecot). Dovecot comes last of those because
the app starts without it and then misbehaves in ways that look like app bugs.

The unnumbered sections are tasks you come back to: backing up, upgrading,
running on SQLite, and migrating from SQLite to Postgres.

Squaresphere is a pure protocol client: it reads mail over IMAP and submits mail
over SMTP, and it keeps its own sessions/cache schema in a Postgres database
that is **separate from** the mail server's auth database. Nothing here requires
changing your mail storage or Dovecot/Postfix auth setup beyond the connection
budget in [Configure Dovecot](#5-configure-dovecot). A small single-instance
install can instead use the optional embedded **SQLite** backend in place of the
Postgres service; that runbook is [SQLite deployments](#sqlite-deployments).

Everything below is exercised by the same gate CI runs:

```sh
./scripts/ci.sh   # gofmt, build, vet, govulncheck, race tests, integration suite
```

## 0. What you need

| You need | Why | Runbook |
| --- | --- | --- |
| Go 1.27.1 or later and a checkout | to build the four binaries | [Install](#1-install) |
| A Postgres database, or local disk for SQLite | sessions, settings and the envelope/render caches; the mail itself stays in Dovecot | [Install](#1-install) |
| An IMAP account over TLS (993, or STARTTLS) | every page reads through it | [Configure Dovecot](#5-configure-dovecot) |
| An SMTP submission account (587 with STARTTLS, or 465 with implicit TLS) | sending, save-to-Sent, invitations | [Install](#1-install) |
| TLS to the browser (a certificate, or a reverse proxy with one) | the session cookies are `__Host-`-prefixed and only an HTTPS origin can set them | [Put it behind TLS](#2-put-it-behind-tls) |

Per-key configuration reference is [`docs/configuration.md`](configuration.md),
which is the complete list; this runbook carries only the values a production
run has to choose.

## 1. Install

The module targets Go 1.27.1 or later. From a clean checkout:

```sh
go build -o /usr/local/bin/squaresphere ./cmd/squaresphere
go build -o /usr/local/bin/squaresphere-migrate ./cmd/migrate
go build -o /usr/local/bin/squaresphere-migrate-store ./cmd/squaresphere-migrate-store
go build -o /usr/local/bin/squaresphere-rotate-key ./cmd/squaresphere-rotate-key
```

`cmd/squaresphere` is the server — and the only binary a routine deployment needs:
it applies pending Postgres migrations itself at startup (ADR-0033), so the
schema a server talks to is migrated by that very server. `cmd/migrate` is the
manual runner, off the required path (see the schema section below);
`cmd/squaresphere-migrate-store` copies a SQLite deployment's data into
Postgres ([Migrating SQLite to Postgres](#migrating-sqlite-to-postgres)) and is only needed for that one-time move;
`cmd/squaresphere-rotate-key` re-encrypts the session vault when you rotate the
session encryption key ([Rotating the session encryption key](configuration.md#rotating-the-session-encryption-key)),
run offline while the server is stopped — never on the request path. The frontend assets (htmx, CSS, JS, templates) are embedded in the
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

Create a dedicated role and database; Squaresphere owns its own schema and needs
no access to the mail server's auth tables.

```sh
sudo -u postgres psql -v ON_ERROR_STOP=1 <<'SQL'
CREATE ROLE squaresphere LOGIN PASSWORD 'change-me';
CREATE DATABASE squaresphere OWNER squaresphere;
SQL
```

Then apply the migrations — or rather, know that you usually don't have to:
since ADR-0033 the **server applies pending Postgres migrations itself at
startup** (the default; `storage.auto_migrate = false` declines it). The first
start against an empty database creates the full schema; a later start against
an older schema migrates it before the listener opens. The runner is
idempotent — it records applied versions in a `schema_migrations` table and
skips them on later runs — and takes the migration advisory lock inside its own
transaction, so a starting server and an explicit run serialize rather than
race. The manual run is still available, for an explicit, journaled DDL step or
when `auto_migrate` is off:

The environment form loads the full configuration exactly as the server does,
so it also enforces the one required value, `session.encryption_key`
([Configure the process](#configure-the-process) below). Generate the key now
and reuse it when you get there:

```sh
openssl rand -base64 32   # → SQUARESPHERE_SESSION_ENCRYPTION_KEY
```

```sh
SQUARESPHERE_SESSION_ENCRYPTION_KEY='<paste the base64 value>' \
SQUARESPHERE_POSTGRES_DSN='postgres://squaresphere:change-me@127.0.0.1:5432/squaresphere?sslmode=disable' \
  /usr/local/bin/squaresphere-migrate
```

The `-dsn` flag instead opens the database directly, without loading the
configuration, so that form needs no session key — only the DSN:

```sh
/usr/local/bin/squaresphere-migrate -dsn 'postgres://...'
```

The schema created by `migrations/postgres/0001_init.sql` …
`0015_user_theme.sql` (the SQLite set runs to
`0016_user_theme.sql`, offset by one because of its `0008` FTS
index) covers `users`, `sessions` (the encrypted password vault), `mailbox_index`
(with its `syncing` marker), the `envelope_cache`, login rate-limit counters,
the `identities` table, per-user settings — including the interface theme
(`theme`) — and `calendar_prefs` (per-calendar
colour and visibility; the calendar events themselves live on the CalDAV
server), and the persisted `message_render` cache. Because the server
migrates itself at startup, keep `squaresphere-migrate` in lockstep with the server
binary when you do run it by hand: both embed the migration set, and a migrate
binary older than the server reports "up to date" while the server knows
columns the database does not have.

### Configure the process

Configuration is one TOML file (path in `SQUARESPHERE_CONFIG`) plus `SQUARESPHERE_*`
environment overrides, which always win. Loading is strict: an unknown key, an
unreadable file, an unparseable value, or an invalid combination aborts startup
with an error naming the setting. Start from `config.example.toml`.

The **only required value** is `session.encryption_key`. It must be base64 of
exactly 32 bytes (AES-256) and is best supplied via the environment rather than
the file — if you followed the migration step above you already generated one:

```sh
openssl rand -base64 32   # → SQUARESPHERE_SESSION_ENCRYPTION_KEY
```

Secrets (`session.encryption_key`, and the Postgres password inside
`postgres.dsn`) must never be committed. In production put them in
`/etc/squaresphere/squaresphere.env` (chmod 600, owned by root) and point the unit's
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
| `session.key_id` | A label recorded with each vault ciphertext (e.g. `prod-2026-01`). Rotation is supported: see the keyring + `squaresphere-rotate-key` procedure in [`docs/configuration.md`](configuration.md#rotating-the-session-encryption-key). |
| `log.level` | `info` (the default) — one line per decision or outcome. `debug` adds the per-message, per-IMAP-command and per-folder records; set it while diagnosing, not permanently. `SQUARESPHERE_LOG_LEVEL`. |

### The full key reference

Every key, its environment override and its default is tabled in
[`docs/configuration.md`](configuration.md) — `[server]`, `[imap]`,
`[smtp]`, `[storage]`, `[postgres]`, `[sqlite]`, `[session]`,
`[limits]`, `[carddav]`, `[caldav]` and `[log]`. That document owns the
reference: it is updated when a key is added, and this runbook links to it
rather than restating it. The values above are the ones a production run has to
make a decision about; everything else can stay at its default.

Path and secret conventions for the file itself:

- `SQUARESPHERE_CONFIG` names the TOML file; without it the server runs on the
  built-in development defaults plus environment overrides.
- Secrets (`session.encryption_key`, and the password inside `postgres.dsn`)
  belong in the environment file, never in the TOML file and never in git.
- `[[session.retired_keys]]` is the rotation state — a decrypt-only key kept
  beside the active one. The rotation procedure is in
  [`docs/configuration.md`](configuration.md#rotating-the-session-encryption-key) and
  [ADR-0010](adr/0010-session-key-rotation-keyring.md).

### Install the systemd unit

`systemd/squaresphere.service` is the only copy of the unit; this document does not
restate its directives, it only installs the file. Read it there before you
install it — the hardening directives are the difference between a working
install and one that cannot write its database (`ProtectSystem=strict` leaves
only `StateDirectory` and any `ReadWritePaths` writable), and `UMask=0077` with
`StateDirectoryMode=0700` keeps the vault pages in the SQLite `-wal`/`-shm`
sidecars out of every other user's reach.

Install and start:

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

`/etc/squaresphere/squaresphere.env` holds only the overrides you need, for example:

```sh
SQUARESPHERE_CONFIG=/etc/squaresphere/config.toml
SQUARESPHERE_SERVER_LISTEN_ADDR=127.0.0.1:8080
SQUARESPHERE_SERVER_BASE_URL=https://mail.example.com
SQUARESPHERE_SERVER_TRUSTED_PROXIES=127.0.0.1/32
SQUARESPHERE_SESSION_ENCRYPTION_KEY=<openssl rand -base64 32>
SQUARESPHERE_POSTGRES_DSN=postgres://squaresphere:***@127.0.0.1:5432/squaresphere?sslmode=disable
```

## 2. Put it behind TLS

Two supported shapes. Both end with the browser talking HTTPS; the `__Host-`
cookie prefix makes that a requirement rather than a preference — a browser
accepts a `__Host-` cookie only from a `Secure` HTTPS origin, so a page served
over plain HTTP cannot set the session and a "successful" login lands back on
the sign-in page.

- **Behind nginx/caddy (recommended).** Leave `server.tls` off, bind to
  `127.0.0.1:8080`, set `server.base_url` to the public HTTPS URL, and set
  `server.trusted_proxies` to the proxy's address (same host: `127.0.0.1`) so
  login rate limiting sees the real client IP. The parts that should be there:

  ```caddyfile
  # Caddyfile — TLS and ACME are automatic; nothing else is needed.
  squaresphere.example.com {
  	reverse_proxy 127.0.0.1:8080
  }
  ```

  Caddy does not buffer `text/event-stream` responses by default, so the
  realtime stream at `/mail/events` arrives as it is sent. Under nginx the
  stream must not be buffered — the app sends `X-Accel-Buffering: no` on it,
  which nginx honours for proxied responses; nothing else is needed.

  ```nginx
  # nginx — the https server block for the public hostname; the certificate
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
          # /mail/events is an SSE stream; the app sends X-Accel-Buffering: no
          # on it, which nginx honours, so nothing else to set.
      }
  }
  ```

  Caddy sets `Host`, `X-Forwarded-For` and `X-Forwarded-Proto` itself; nginx
  needs the three headers above, and `X-Forwarded-Proto https` must actually
  say https — the message iframe CSP derives its origin from it, so a wrong
  value breaks HTML mail rather than the proxy handshake.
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
permissions) rather than Squaresphere.

## 4. Stopping and restarting: the graceful drain

`systemctl stop` (or any SIGTERM/SIGINT) is graceful: the server stops accepting,
gives in-flight requests up to **15 s** to finish — a send, an attachment
download, a page render — and then tears the storage backend, the IMAP pool and
the IDLE watchers down in dependency order and exits 0. Only then do Postgres
connections and IMAP connections close, so a restart does not leave the IMAP
server holding IDLE sockets until it times them out.

An `/mail/events` stream in flight is the one exception: it holds its response
open indefinitely, so it is closed when the grace window expires and the
browser's extension reconnects against the restarted process, re-syncing its
folder on the way in. Holding streams open across a restart is not worth it.
systemd's default `TimeoutStopSec`
(90 s) comfortably covers the drain.

## 5. Configure Dovecot

Squaresphere connects as a normal IMAP user with the credentials the user typed
at login; no master user or extra Dovecot auth configuration is required. The
following settings matter for a webmail workload.

### Connection budget

Squaresphere opens up to `imap.pool_size` connections per user (default 3) plus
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
IDLE-only behaviour. Enabling the list index also speeds up
`STATUS`/`SELECT`.

### Special-use folders

Squaresphere discovers special-use folders via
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

Because Squaresphere renders message lists from a Postgres envelope cache and
only re-derives fields when the cache is invalid, the batched `FETCH`es go out
less often. Telling Dovecot to persist the fields it can re-serve cheaply still
helps:

```conf
mail_always_cache_fields = imap.envelope imap.bodystructure
```

Mailbox format (`maildir` vs `sdbox`) is invisible to the client over IMAP, but
`sdbox` batches multi-message `FETCH`es better; there is no Squaresphere setting for
this, it is a Dovecot-side choice.

## Back up and restore

This section covers a Postgres-backed deployment. A SQLite deployment backs up
with `VACUUM INTO`, not `pg_dump`; see [SQLite deployments](#sqlite-deployments).

The only stateful component on the Squaresphere side is the Postgres database
(sessions, settings, and the envelope/render caches — the mail itself lives in
Dovecot). Back it up with `pg_dump`:

```sh
# custom format, compressed, restorable with pg_restore
pg_dump --format=custom --no-owner \
  'postgres://squaresphere:***@127.0.0.1:5432/squaresphere?sslmode=disable' \
  > squaresphere-$(date +%F).dump

# plain SQL, restorable with psql
pg_dump 'postgres://...' > squaresphere-$(date +%F).sql
```

Restore into a fresh database (create it and the role first, as in
[Create the database and schema](#create-the-database-and-schema)):

```sh
pg_restore --clean --if-exists --no-owner -d 'postgres://squaresphere:***@.../squaresphere' squaresphere-2026-01-01.dump
# or: psql 'postgres://...' < squaresphere-2026-01-01.sql
```

Restoring an **older** dump stamps its `schema_migrations` rows, so run
`squaresphere-migrate` after the restore to re-apply any migrations newer than the
dump. The caches are rebuildable: if you only care about sessions/settings, a
dump is complete, but a lost cache is re-populated from IMAP on the next visit,
so a pure cache backup is not necessary.

## Upgrading in place

Migrations are forward-only, and `migrations/schema_test.go`'s
`TestMigrationSetIsTheV1GoldenSet` fails the moment a migration is added, so a
release that ships one says so in its notes first.

1. Take a backup ([Back up and restore](#back-up-and-restore)) and keep it —
   the backup is your only rollback; no supported downgrade exists.
2. Stop the service: `sudo systemctl stop squaresphere`.
3. Replace the binaries ([Install](#1-install)). The server applies pending
   Postgres migrations itself at startup (ADR-0033) — no separate step. On
   SQLite the schema is applied at startup the same way; if you set
   `storage.auto_migrate = false`, run `/usr/local/bin/squaresphere-migrate` (or the
   unit's `ExecStartPre`) before starting, and keep it in lockstep with the
   server binary.
4. `sudo systemctl restart squaresphere`, then check that `GET /readyz` returns `200`
   ([Verify it works](#3-verify-it-works)) before returning the instance to
   rotation.
5. Keep the previous binary and that backup until you are satisfied.

There is no supported downgrade: restore the pre-upgrade dump.

## SQLite deployments

An embedded SQLite backend suits small single-instance installs. **Postgres
remains the default**, so an existing deployment is untouched. Choose SQLite in
config:

```toml
[storage]
driver = "sqlite"

[sqlite]
path = "/var/lib/squaresphere/squaresphere.sqlite3"
```

The equivalent environment overrides are `SQUARESPHERE_STORAGE_DRIVER=sqlite` and
`SQUARESPHERE_SQLITE_PATH=…`. A `config.toml` with no `[storage]` section still
starts on Postgres, because `storage.driver` defaults to `postgres`.

There is **no migration *into* SQLite**: SQLite is the fresh-install path.
Adopting it means pointing Squaresphere at the same Dovecot/Postfix accounts and
letting the envelope cache rebuild itself on first visit (the mail itself already
lives in Dovecot). An existing Postgres deployment is not moved to SQLite by the
app — Postgres is the scale answer, and the supported direction is the reverse
(SQLite → Postgres).

The app creates the schema on first start. The unit ships without an
`ExecStartPre` migrate step: the server migrates itself at startup (ADR-0033),
and on SQLite the schema application is part of opening the database file.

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
sudo install -d -m 0750 -o squaresphere -g squaresphere /var/lib/squaresphere
sudo install -m 0600 -o squaresphere -g squaresphere /dev/null /var/lib/squaresphere/squaresphere.sqlite3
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
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 \
  "VACUUM INTO '/var/backups/squaresphere-$(date +%F).sqlite3'"
```

`VACUUM INTO` is safe while the server runs. The result is an ordinary database
file: to restore, stop the server, replace `squaresphere.sqlite3`, delete any stale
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
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "PRAGMA optimize;"
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "ANALYZE;"
sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "PRAGMA integrity_check;"
```

- **Search index repair.** The FTS5 search index (`envelope_fts`) is maintained
  by triggers on every write, so it needs no periodic maintenance. If it is ever
  suspected wrong — the classic case is an in-place `VACUUM` that renumbered
  `envelope_cache` rowids — rebuild it on a **stopped** server by re-firing the
  same trigger the migration's backfill uses:

  ```sh
  sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 "UPDATE envelope_cache SET envelope = envelope;"
  ```

  The app has no call that does this — the statement above *is* the repair — and
  nothing wires a rebuild into the periodic sweep: it rewrites every row
  (O(rows) writes), not a no-op, so it stays an operator-run step. The
  documented backup path (`VACUUM INTO`) does not rewrite the source, so a
  normal backup never needs this.

## Migrating SQLite to Postgres

An instance that started on the embedded SQLite backend can graduate to
Postgres when it grows — more users, write concurrency, or a hosted database.
The direction is one-way: Postgres is the scale answer, and there is no
Postgres-to-SQLite tool. The `squaresphere-migrate-store` command does the copy; it
reuses the server's connection wiring and migration runner, but reads and writes
rows directly with raw SQL because the repositories cannot enumerate a table.

### Procedure

1. **Stop the server.** The copy is a consistent snapshot only while nothing is
   writing: `sudo systemctl stop squaresphere`.
2. **Keep the SQLite file.** Take a `VACUUM INTO` backup and migrate *from the
   backup*, so the live file is never touched and you keep a rollback point:

   ```sh
   sqlite3 /var/lib/squaresphere/squaresphere.sqlite3 \
     "VACUUM INTO '/var/backups/squaresphere-$(date +%F).sqlite3'"
   ```

   The tool brings the **source copy** up to the current SQLite schema before it
   copies a row, using the same additive migrations the server applies on open,
   so a backup taken by an older release needs no separate upgrade step. That
   writes to the file, so it must be writable — another reason to run against
   the backup rather than the live file.

3. **Run the tool.** It defaults to `sqlite.path` and `postgres.dsn` from the
   config; the flags below point it at the backup and the destination explicitly:

   ```sh
   squaresphere-migrate-store \
     -config /etc/squaresphere/config.toml \
     -sqlite /var/backups/squaresphere-2026-01-01.sqlite3 \
     -postgres-dsn 'postgres://squaresphere@db-host/squaresphere'
   ```

   Omitting `-sqlite` or `-postgres-dsn` makes the tool fall back to the config
   file, and loading that full server config requires
   `SQUARESPHERE_SESSION_ENCRYPTION_KEY` in the environment — even though the copy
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
   dsn = "postgres://squaresphere@db-host/squaresphere"
   ```

   The `[sqlite]` settings can stay; they are ignored unless the driver is
   `sqlite`.

6. **Start the server.** `sudo systemctl start squaresphere`. The server applies
   the pending Postgres migrations itself at startup (ADR-0033) — the store
   tool already brought the destination schema up, so this is an idempotent
   re-run — and logins resume against the same accounts, sessions, and
   preferences.

To roll back before anyone logs in on Postgres, stop the server, set
`storage.driver = "sqlite"` again, and start it — the original file and backup
are untouched by the migration.
