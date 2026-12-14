# Configuration

Squaresphere reads one TOML file plus `SQUARESPHERE_*` environment overrides. The
file is optional: when `SQUARESPHERE_CONFIG` is empty the server runs on built-in
development defaults with only environment overrides applied.
[`config.example.toml`](../config.example.toml) is a ready-to-copy file.

Loading is strict. Unknown keys, unreadable files, unparseable values and invalid
combinations abort startup with an error naming the offending setting (and the
source line, for a file). Environment overrides are applied last and always win;
their names are `SQUARESPHERE_` + section + field in `SCREAMING_SNAKE_CASE`
(`server.listen_addr` → `SQUARESPHERE_SERVER_LISTEN_ADDR`).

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

The IMAP server users connect to.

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
| `tls_mode` | `SQUARESPHERE_SMTP_TLS_MODE` | `starttls` | `implicit` (TLS from the first byte, port 465), `starttls` (587), or `none`. |
| `timeout` | `SQUARESPHERE_SMTP_TIMEOUT` | `30s` | Overall command timeout. |
| `dial_timeout` | `SQUARESPHERE_SMTP_DIAL_TIMEOUT` | `10s` | Connection timeout. |

## `[storage]`

The persistence backend. Postgres is the default; SQLite is opt-in for small
single-instance installs.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `driver` | `SQUARESPHERE_STORAGE_DRIVER` | `postgres` | `postgres` or `sqlite`. Any other value fails validation. |
| `auto_migrate` | `SQUARESPHERE_AUTO_MIGRATE` | `true` | Apply pending Postgres migrations at startup. Set `false` to run `squaresphere-migrate` explicitly. SQLite's schema is applied when the database file is opened and cannot be declined. |

## `[postgres]`

Settings for the Postgres backend. `dsn` is required when
`storage.driver = "postgres"`; the pool bounds are ignored for another driver.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `dsn` | `SQUARESPHERE_POSTGRES_DSN` | `postgres://squaresphere:squaresphere@localhost:5432/squaresphere?sslmode=disable` | libpq/pgx connection string. Required when `storage.driver = "postgres"`. |
| `max_conns` | `SQUARESPHERE_POSTGRES_MAX_CONNS` | `10` | Cap on the pool maximum, ≥ 1. The pool is sized from the account count (base 4 + 2 per account, at most 40); this value bounds it. |
| `min_conns` | `SQUARESPHERE_POSTGRES_MIN_CONNS` | `1` | Cap on the warm connection count, ≥ 0 and ≤ `max_conns`. The derivation keeps one connection warm per account, up to this value. |

## `[sqlite]`

Settings for the embedded SQLite backend. Put the file on local disk — SQLite's
WAL mode does not work over a network filesystem — and back it up with
`VACUUM INTO`, not a plain `cp`, while the server runs.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `path` | `SQUARESPHERE_SQLITE_PATH` | — (required for SQLite) | Path to the SQLite database file. Required when `storage.driver = "sqlite"`. |

## `[session]`

Server-side sessions and the encrypted IMAP/SMTP password vault.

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

The environment form is a comma-separated list of `key_id:base64key` pairs. A
`key_id` containing a comma cannot be expressed there — use the TOML file form:

```sh
SQUARESPHERE_SESSION_RETIRED_KEYS="2026-01:<BASE64_KEY>,2025-10:<BASE64_KEY>"
```

Each retired key id must be non-empty, distinct from the active `key_id` and
from the other retired ids, and decode to 32 bytes.

### Rotating the session encryption key

`squaresphere-rotate-key` re-encrypts every session vault row under the active
key. Build it from the same checkout as the server (`go build -o
squaresphere-rotate-key ./cmd/squaresphere-rotate-key`, or the install block in
[`deployment.md`](deployment.md#1-install)) and run it against a **stopped or
quiesced server**:

1. Generate the new key: `openssl rand -base64 32`.
2. Stop the Squaresphere server.
3. Set `session.key_id` to a new label and `session.encryption_key` to the new
   key, and move the old key and its label into `[[session.retired_keys]]`.
4. **Dry-run first**: `squaresphere-rotate-key -dry-run`. It reports how many
   rows are sealed under each key, how many it would rewrite, and how many the
   keyring **cannot open**, then exits non-zero if any row is unreadable. It
   writes nothing.
5. Run `squaresphere-rotate-key` (it reads the same `SQUARESPHERE_CONFIG` as the
   server). It logs the number of rows re-encrypted and exits non-zero on any
   failure.
6. Start the server. It opens rows under the active key and any retired key.
7. Once rotation has succeeded, remove the retired entry and restart.

An unreadable row in the dry run means the configured keyring is missing a key (a
retired entry removed too early, or the wrong key supplied), and a real rotation
would stop part-way through.

A retired key only opens, never seals, so an interrupted rotation leaves every
row readable. The command skips a row already under the active key and re-seals a
legacy row into the current bound envelope, so a failed or interrupted run can
simply be repeated.

## `[limits]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `max_message_size` | `SQUARESPHERE_LIMITS_MAX_MESSAGE_SIZE` | `26214400` (25 MiB) | Largest message fetched or sent, in bytes. |
| `max_attachments` | `SQUARESPHERE_LIMITS_MAX_ATTACHMENTS` | `50` | Maximum attachments per message. |
| `max_recipients` | `SQUARESPHERE_LIMITS_MAX_RECIPIENTS` | `100` | Maximum envelope recipients per send; ≥ 1. |
| `page_size` | `SQUARESPHERE_LIMITS_PAGE_SIZE` | `50` | Messages per list page (fetched as `page_size + 1` to detect more pages). |

## `[carddav]`

The address book endpoint. Contacts live on the CardDAV server; Squaresphere is
a client, keeps no local contacts table, and authenticates with the signed-in
user's mail username and password from the session vault.

Squaresphere discovers the address book per RFC 6764
(`/.well-known/carddav`, `current-user-principal`, `addressbook-home-set`) and
creates the collection with an Extended MKCOL (RFC 5689) if the user has none.
If discovery cannot run at all, the configured `url` path is used directly and
the fallback is logged.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `SQUARESPHERE_CARDDAV_URL` | `https://dav.example.com/radicale/` | Absolute URL of the CardDAV endpoint, either a host/base URL or a collection URL. |
| `address_book_name` | `SQUARESPHERE_CARDDAV_ADDRESS_BOOK_NAME` | `contacts` | Name of the address book collection created when the user has none. No effect once a collection is discovered; must be a single path segment. |

## `[caldav]`

The calendar endpoint. Calendars and events live on the CalDAV server;
Squaresphere is a client, keeps no local event table, and authenticates with the
signed-in user's mail username and password from the session vault. Views read
with a live `calendar-query` time-range REPORT per render; there is no local
mirror.

Discovery works the same way as CardDAV, with `/.well-known/caldav` and
`calendar-home-set`.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `SQUARESPHERE_CALDAV_URL` | `https://dav.example.com/radicale/` | Absolute URL of the CalDAV endpoint, either a host/base URL or a collection URL. |
| `calendar_name` | `SQUARESPHERE_CALDAV_CALENDAR_NAME` | `calendar` | Name of the calendar collection created when the user has none. No effect once a collection is discovered; must be a single path segment without slashes or dot segments. |

## `[push]`

Web Push reminders. With both VAPID keys set, the settings page offers a
per-device reminder subscription and a background sweep delivers each due
`VALARM` as an encrypted push. With the keys empty — the default — reminders
fire only while a Squaresphere tab is open, and the subscribe endpoint says so.

The keypair is an ECDSA P-256 pair. The config wants the two key components as
base64url strings, not a `.pem` file. Generate and extract them:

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

If the lengths differ from those above, the generated key was not P-256 —
regenerate with the `openssl ecparam -name prime256v1` line shown.

`vapid_subject` is the contact push services reach on abuse or endpoint expiry,
a `mailto:` address (RFC 8292 §2.2). It becomes the `sub` claim of the VAPID JWT
on every push and is never shown to users.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `vapid_public_key` | `SQUARESPHERE_PUSH_VAPID_PUBLIC_KEY` | `""` | base64url of the 65-byte P-256 public point. Set together with the private key to enable Web Push reminders. |
| `vapid_private_key` | `SQUARESPHERE_PUSH_VAPID_PRIVATE_KEY` | `""` | base64url of the 32-byte P-256 private scalar. |
| `vapid_subject` | `SQUARESPHERE_PUSH_VAPID_SUBJECT` | `""` | `mailto:` contact the push services reach on abuse or expiry. |

## `[log]`

The process logger. `info` is one line per decision or outcome; `debug` adds the
per-message, per-IMAP-command, per-batch and per-folder records; `warn` and
`error` mean a degraded path was carried on or a request broke.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `level` | `SQUARESPHERE_LOG_LEVEL` | `info` | One of `debug`, `info`, `warn`, `error` (case- and whitespace-insensitive). Anything else fails startup. |
