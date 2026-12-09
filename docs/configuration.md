# Configuration

Squaresphere reads one TOML file plus `SQUARESPHERE_*` environment overrides. The file is
optional; when `SQUARESPHERE_CONFIG` is empty the server runs on built-in development
defaults with only environment overrides applied. See `config.example.toml` for
a ready-to-copy file.

Loading is strict: unknown keys, unreadable files, unparseable values, and
invalid combinations abort startup with an error that names the offending
setting (and, for the file, the source line). Nothing is read lazily.

Environment overrides are applied last and always win. Names are
`SQUARESPHERE_` + section + field in `SCREAMING_SNAKE_CASE`, e.g.
`server.listen_addr` → `SQUARESPHERE_SERVER_LISTEN_ADDR`.

## `[server]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `listen_addr` | `SQUARESPHERE_SERVER_LISTEN_ADDR` | `:8080` | HTTP listen address. |
| `base_url` | `SQUARESPHERE_SERVER_BASE_URL` | `http://localhost:8080` | Absolute public URL; must include scheme and host. |
| `trusted_proxies` | `SQUARESPHERE_SERVER_TRUSTED_PROXIES` | `[]` | Comma-separated CIDR networks (or bare IPs, treated as `/32`/`/128`) whose `X-Forwarded-For` is trusted when deriving the client IP for login rate limiting. Empty means the transport peer is always used; only list a reverse proxy you control. |
| `tls.enabled` | `SQUARESPHERE_SERVER_TLS_ENABLED` | `false` | Enable listener TLS. |
| `tls.cert_file` | `SQUARESPHERE_SERVER_TLS_CERT_FILE` | — | Required when `tls.enabled` is true. |
| `tls.key_file` | `SQUARESPHERE_SERVER_TLS_KEY_FILE` | — | Required when `tls.enabled` is true. |

## `[imap]`

The default IMAP server users connect to.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `SQUARESPHERE_IMAP_HOST` | `localhost` | IMAP host. |
| `port` | `SQUARESPHERE_IMAP_PORT` | `993` | 1–65535. |
| `tls_mode` | `SQUARESPHERE_IMAP_TLS_MODE` | `implicit` | `implicit`, `starttls`, or `none`. |
| `pool_size` | `SQUARESPHERE_IMAP_POOL_SIZE` | `3` | Connections per user (keep below Dovecot `mail_max_userip_connections`). |

## `[smtp]`

The submission server used to send mail.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `SQUARESPHERE_SMTP_HOST` | `localhost` | SMTP host. |
| `port` | `SQUARESPHERE_SMTP_PORT` | `587` | 1–65535. |
| `tls_mode` | `SQUARESPHERE_SMTP_TLS_MODE` | `starttls` | `implicit` (TLS from the first byte, port 465), `starttls` (587), or `none`. Replaces the v2.0-beta `starttls` key.
| `timeout` | `SQUARESPHERE_SMTP_TIMEOUT` | `30s` | Overall command timeout. |
| `dial_timeout` | `SQUARESPHERE_SMTP_DIAL_TIMEOUT` | `10s` | Connection timeout. |

## `[storage]`

The persistence backend. **Postgres is the default**, so an existing
deployment is untouched by upgrading. SQLite is opt-in for small, single-instance
installs, using the CGO-free driver. See
[`docs/adr/0015-sqlite-storage-backend.md`](adr/0015-sqlite-storage-backend.md).

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `driver` | `SQUARESPHERE_STORAGE_DRIVER` | `postgres` | `postgres` or `sqlite`. Any other value fails validation. |
| `auto_migrate` | `SQUARESPHERE_AUTO_MIGRATE` | `true` | The server applies pending Postgres migrations itself at startup (ADR-0033), so a deployment is one binary. Set `false` to keep the DDL step an explicit `squaresphere-migrate` run. Governs the Postgres auto-apply; SQLite's schema application is part of opening the database file and cannot be declined. |

## `[postgres]`

Settings for the Postgres backend, used when `storage.driver = "postgres"`
(the default). `dsn` is required for that backend; the pool bounds are not
validated when another driver is selected.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `dsn` | `SQUARESPHERE_POSTGRES_DSN` | `postgres://squaresphere:squaresphere@localhost:5432/squaresphere?sslmode=disable` | libpq/pgx connection string. Required when `storage.driver = "postgres"`. |
| `max_conns` | `SQUARESPHERE_POSTGRES_MAX_CONNS` | `10` | Cap on the pool maximum, ≥ 1. The pool is otherwise sized from the account count (base 4 + 2 per account, at most 40); this value bounds it. |
| `min_conns` | `SQUARESPHERE_POSTGRES_MIN_CONNS` | `1` | Cap on the warm connection count, ≥ 0 and ≤ `max_conns`. The derivation keeps one connection warm per account, up to this value. |

## `[sqlite]`

Settings for the embedded SQLite backend, used when
`storage.driver = "sqlite"`. Put the file on local disk — SQLite's WAL mode does
not work over a network filesystem — and back it up with `VACUUM INTO`, not a
plain `cp`, while the server runs.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `path` | `SQUARESPHERE_SQLITE_PATH` | — (required for SQLite) | Path to the SQLite database file. Required when `storage.driver = "sqlite"`. |

## `[session]`

Server-side session and password vault (see `docs/adr/0003-session-password-vault.md`).

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `cookie_name` | `SQUARESPHERE_SESSION_COOKIE_NAME` | `squaresphere_session` | Session cookie name. |
| `ttl` | `SQUARESPHERE_SESSION_TTL` | `24h` | Absolute session lifetime. |
| `idle_ttl` | `SQUARESPHERE_SESSION_IDLE_TTL` | `12h` | Idle expiry; a session unused for this long is dropped. |
| `max_per_user` | `SQUARESPHERE_SESSION_MAX_PER_USER` | `5` | Concurrent sessions allowed per user; ≥ 1. |
| `key_id` | `SQUARESPHERE_SESSION_KEY_ID` | `dev` | Identifier recorded alongside vault ciphertext, so the key can be rotated later. |
| `encryption_key` | `SQUARESPHERE_SESSION_ENCRYPTION_KEY` | — (required) | base64 of exactly 32 bytes (AES-256). Never commit a real key. |
| `[[session.retired_keys]]` | `SQUARESPHERE_SESSION_RETIRED_KEYS` | — | Decryption-only keys kept after a rotation; each entry has `key_id` and `encryption_key`. |

Generate a key with `openssl rand -base64 32`. Because the value is a secret,
prefer `SQUARESPHERE_SESSION_ENCRYPTION_KEY` over the file. Validation rejects a
missing key, non-base64 text, or a decoded length other than 32 bytes.

`retired_keys` is an array of tables in the file:

```toml
[session]
key_id = "2026-07"
encryption_key = "<new active key>"

[[session.retired_keys]]
key_id = "2026-01"
encryption_key = "<previous key>"
```

The environment form is a comma-separated list of `key_id:base64key` pairs. Because the list is comma-separated, a `key_id` containing a comma cannot be expressed here — use the TOML file form for such ids:

```sh
SQUARESPHERE_SESSION_RETIRED_KEYS="2026-01:<BASE64_KEY>,2025-10:<BASE64_KEY>"
```

Each retired key id must be non-empty, distinct from the active `key_id` and
from the other retired ids, and decode to 32 bytes.

### Rotating the session encryption key

`squaresphere-rotate-key` re-encrypts every session vault row under the active key.
The binary is built from the same checkout as the server (`go build -o
squaresphere-rotate-key ./cmd/squaresphere-rotate-key`, or the full install block in
[`deployment.md`](deployment.md#1-install)); run it against a **stopped or
quiesced server**:

1. Generate the new key: `openssl rand -base64 32`.
2. Stop the Squaresphere server.
3. Set `session.key_id` to a new label and `session.encryption_key` to the new
   key, and move the old key and its label into `[[session.retired_keys]]`.
4. **Dry-run first**: `squaresphere-rotate-key -dry-run`. It reports how many rows are
   sealed under each key, how many it would rewrite, and how many the keyring
   **cannot open** — and exits non-zero if any row is unreadable. It writes
   nothing.
5. Run `squaresphere-rotate-key` (it reads the same `SQUARESPHERE_CONFIG` as the server).
   It logs the number of rows re-encrypted and exits non-zero on any failure.
6. Start the server. It opens rows under the active key and any retired key.
7. Once rotation has succeeded, remove the retired entry and restart.

The dry run is a check rather than a formality: an unreadable row means the
configured keyring is missing a key (a retired entry removed too early, or the
wrong key supplied), and a real rotation would have stopped part-way through.

The vault never seals under a retired key, only opens with it, so a rotation
interrupted partway leaves every row readable. The command skips a version-2
row already under the active key and re-seals a version-1 row as version 2 (so
it gains the binding-authenticated envelope), so you can repeat a failed or
interrupted run.

## `[limits]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `max_message_size` | `SQUARESPHERE_LIMITS_MAX_MESSAGE_SIZE` | `26214400` (25 MiB) | Largest message fetched or sent, in bytes. |
| `max_attachments` | `SQUARESPHERE_LIMITS_MAX_ATTACHMENTS` | `50` | Maximum attachments per message. |
| `max_recipients` | `SQUARESPHERE_LIMITS_MAX_RECIPIENTS` | `100` | Maximum envelope recipients per send; ≥ 1. |
| `page_size` | `SQUARESPHERE_LIMITS_PAGE_SIZE` | `50` | Messages per list page (fetched as `page_size + 1` to detect more pages). |

## `[carddav]`

The address book endpoint. Contacts live on the CardDAV server (Radicale);
Squaresphere is a client, keeps no local contacts table, and authenticates each
request with the signed-in user's mail username/password from the session
password vault — there is no second credential.

Squaresphere discovers the user's address book per RFC 6764: it probes
`/.well-known/carddav`, resolves `current-user-principal` and
`addressbook-home-set`, and falls back to enumerating the principal's children
when the home set is absent (Radicale). If the user has no address book, it
creates one with an Extended MKCOL (RFC 5689). Only when discovery cannot run
at all is the configured `url` path used directly, and that fallback is logged.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `SQUARESPHERE_CARDDAV_URL` | `https://dav.example.com/radicale/` | Absolute URL of the CardDAV endpoint, either a host/base URL or a collection URL. The user's address book is discovered from it via `/.well-known/carddav` and the DAV principal; if discovery is unsupported, the path is treated as the collection directly. |
| `address_book_name` | `SQUARESPHERE_CARDDAV_ADDRESS_BOOK_NAME` | `contacts` | Name of the address book collection created (Extended MKCOL) when the user has none. It has no effect once a collection is discovered, and must be a single path segment. |

## `[caldav]`

The calendar endpoint. Calendars and events live on the CalDAV server
(Radicale); Squaresphere is a client, keeps no local event table, and
authenticates each request with the signed-in user's mail username/password
from the session password vault — there is no second credential.

Squaresphere discovers the user's calendar per RFC 6764: it probes
`/.well-known/caldav`, resolves `current-user-principal` and
`calendar-home-set`, and enumerates the calendars under the home set. If the
user has no calendar, it creates one with an Extended MKCOL (RFC 5689). Only
when discovery cannot run at all is the configured `url` path used directly,
and that fallback is logged. The agenda reads with a live `calendar-query`
time-range REPORT per render: there is no local mirror and no reconciliation.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `SQUARESPHERE_CALDAV_URL` | `https://dav.example.com/radicale/` | Absolute URL of the CalDAV endpoint, either a host/base URL or a collection URL. The user's calendar is discovered from it via `/.well-known/caldav` and the DAV principal; if discovery is unsupported, the path is treated as the collection directly. |
| `calendar_name` | `SQUARESPHERE_CALDAV_CALENDAR_NAME` | `calendar` | Name of the calendar collection created (Extended MKCOL) when the user has none. It has no effect once a collection is discovered, and must be a single path segment without slashes or dot segments. |

## `[push]`

Web Push reminders (ticket 6). With both VAPID keys set, the settings page
offers a per-device reminder subscription and a background sweep delivers each
due `VALARM` as an encrypted push (RFC 8030/8291/8292). With the keys empty —
the default — reminders fire only while a Squaresphere tab is open, and the
subscribe endpoint says so instead of accepting a subscription.

The keypair is an ECDSA P-256 pair. The config does not read the `.pem` file
itself — it wants the two key components exported as base64url strings. Generate
and extract them:

```sh
openssl ecparam -name prime256v1 -genkey -noout | openssl pkcs8 -topk8 -nocrypt -out vapid-key.pem

# public key: base64url of the 65-byte uncompressed P-256 point (86 chars, starts with "B")
openssl pkey -in vapid-key.pem -pubout -outform DER | tail -c 65 \
  | base64 -w 0 | tr '+/' '-_' | tr -d '='

# private key: base64url of the 32-byte P-256 private scalar (43 chars)
openssl pkey -in vapid-key.pem -noout -text \
  | sed -n '/priv:/,/pub:/p' | grep -oE '[0-9a-f]{2}' \
  | tr -d '\n' | xxd -r -p | base64 | tr '+/' '-_' | tr -d '='
```

Paste the two outputs into `vapid_public_key` and `vapid_private_key`. If the
lengths differ from those above, the generated key was not P-256 — regenerate
with the `openssl ecparam -name prime256v1` line shown.

`vapid_subject` is the contact push services reach on abuse or endpoint
expiry, a `mailto:` address (RFC 8292 §2.2). It becomes the `sub` claim of the
VAPID JWT on every push and is never shown to users; any mailbox you administer
will do.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `vapid_public_key` | `SQUARESPHERE_PUSH_VAPID_PUBLIC_KEY` | `""` | base64url of the 65-byte P-256 public point. Set together with the private key to enable Web Push reminders. |
| `vapid_private_key` | `SQUARESPHERE_PUSH_VAPID_PRIVATE_KEY` | `""` | base64url of the 32-byte P-256 private scalar. |
| `vapid_subject` | `SQUARESPHERE_PUSH_VAPID_SUBJECT` | `""` | `mailto:` contact the push services reach on abuse or expiry. |

## `[log]`

The process logger. The level is a written policy, not a preference (`info` is
one line per decision or outcome — a sync branch that rebuilt, a connection
replaced, a pool sized; `debug` is the per-message, per-IMAP-command,
per-batch, per-timer and per-folder work that costs nothing to skip; `warn` and
`error` mean a degraded path was carried on or a request broke). The default is
the quietest level the app ships at, so a local run shows the app working while
per-message work stays invisible.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `level` | `SQUARESPHERE_LOG_LEVEL` | `info` | One of `debug`, `info`, `warn`, `error` (case- and whitespace-insensitive). Anything else fails startup, so a typo cannot silently leave the logger at the default. |
