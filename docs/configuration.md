# Configuration

Webmail reads one TOML file plus `WEBMAIL_*` environment overrides. The file is
optional; when `WEBMAIL_CONFIG` is empty the server runs on built-in development
defaults with only environment overrides applied. See `config.example.toml` for
a ready-to-copy file.

Loading is strict: unknown keys, unreadable files, unparseable values, and
invalid combinations abort startup with an error that names the offending
setting (and, for the file, the source line). Nothing is read lazily.

Environment overrides are applied last and always win. Names are
`WEBMAIL_` + section + field in `SCREAMING_SNAKE_CASE`, e.g.
`server.listen_addr` → `WEBMAIL_SERVER_LISTEN_ADDR`.

## `[server]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `listen_addr` | `WEBMAIL_SERVER_LISTEN_ADDR` | `:8080` | HTTP listen address. |
| `base_url` | `WEBMAIL_SERVER_BASE_URL` | `http://localhost:8080` | Absolute public URL; must include scheme and host. |
| `trusted_proxies` | `WEBMAIL_SERVER_TRUSTED_PROXIES` | `[]` | Comma-separated CIDR networks (or bare IPs, treated as `/32`/`/128`) whose `X-Forwarded-For` is trusted when deriving the client IP for login rate limiting. Empty means the transport peer is always used; only list a reverse proxy you control. |
| `tls.enabled` | `WEBMAIL_SERVER_TLS_ENABLED` | `false` | Enable listener TLS. |
| `tls.cert_file` | `WEBMAIL_SERVER_TLS_CERT_FILE` | — | Required when `tls.enabled` is true. |
| `tls.key_file` | `WEBMAIL_SERVER_TLS_KEY_FILE` | — | Required when `tls.enabled` is true. |

## `[imap]`

The default IMAP server users connect to.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `WEBMAIL_IMAP_HOST` | `localhost` | IMAP host. |
| `port` | `WEBMAIL_IMAP_PORT` | `993` | 1–65535. |
| `tls_mode` | `WEBMAIL_IMAP_TLS_MODE` | `implicit` | `implicit`, `starttls`, or `none`. |
| `pool_size` | `WEBMAIL_IMAP_POOL_SIZE` | `3` | Connections per user (keep below Dovecot `mail_max_userip_connections`). |

## `[managesieve]`

The ManageSieve (RFC 5804) server the filter editor uses. Each connection
authenticates with the session's vault password, never a second credential.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `WEBMAIL_MANAGESIEVE_HOST` | `localhost` | ManageSieve host. |
| `port` | `WEBMAIL_MANAGESIEVE_PORT` | `4190` | 1–65535. |
| `tls_mode` | `WEBMAIL_MANAGESIEVE_TLS_MODE` | `implicit` | `implicit`, `starttls`, or `none`. |

## `[smtp]`

The submission server used to send mail.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `WEBMAIL_SMTP_HOST` | `localhost` | SMTP host. |
| `port` | `WEBMAIL_SMTP_PORT` | `587` | 1–65535. |
| `starttls` | `WEBMAIL_SMTP_STARTTLS` | `true` | Require STARTTLS. |
| `timeout` | `WEBMAIL_SMTP_TIMEOUT` | `30s` | Overall command timeout. |
| `dial_timeout` | `WEBMAIL_SMTP_DIAL_TIMEOUT` | `10s` | Connection timeout. |

## `[storage]`

The persistence backend. **Postgres is the default**, so an existing
deployment is untouched by upgrading. SQLite is opt-in for small, single-instance
installs, using the CGO-free driver. See
[`docs/adr/0015-sqlite-storage-backend.md`](adr/0015-sqlite-storage-backend.md).

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `driver` | `WEBMAIL_STORAGE_DRIVER` | `postgres` | `postgres` or `sqlite`. Any other value fails validation. |

## `[postgres]`

Settings for the Postgres backend, used when `storage.driver = "postgres"`
(the default). `dsn` is required for that backend; the pool bounds are not
validated when another driver is selected.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `dsn` | `WEBMAIL_POSTGRES_DSN` | `postgres://webmail:webmail@localhost:5432/webmail?sslmode=disable` | libpq/pgx connection string. Required when `storage.driver = "postgres"`. |
| `max_conns` | `WEBMAIL_POSTGRES_MAX_CONNS` | `10` | Cap on the pool maximum, ≥ 1. The pool is otherwise sized from the account count (base 4 + 2 per account, at most 40); this value bounds it. |
| `min_conns` | `WEBMAIL_POSTGRES_MIN_CONNS` | `1` | Cap on the warm connection count, ≥ 0 and ≤ `max_conns`. The derivation keeps one connection warm per account, up to this value. |

## `[sqlite]`

Settings for the embedded SQLite backend, used when
`storage.driver = "sqlite"`. Put the file on local disk — SQLite's WAL mode does
not work over a network filesystem — and back it up with `VACUUM INTO`, not a
plain `cp`, while the server runs.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `path` | `WEBMAIL_SQLITE_PATH` | — (required for SQLite) | Path to the SQLite database file. Required when `storage.driver = "sqlite"`. |

## `[session]`

Server-side session and password vault (see `docs/adr/0003-session-password-vault.md`).

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `cookie_name` | `WEBMAIL_SESSION_COOKIE_NAME` | `webmail_session` | Session cookie name. |
| `ttl` | `WEBMAIL_SESSION_TTL` | `24h` | Absolute session lifetime. |
| `idle_ttl` | `WEBMAIL_SESSION_IDLE_TTL` | `12h` | Idle expiry; a session unused for this long is dropped. |
| `max_per_user` | `WEBMAIL_SESSION_MAX_PER_USER` | `5` | Concurrent sessions allowed per user; ≥ 1. |
| `key_id` | `WEBMAIL_SESSION_KEY_ID` | `dev` | Identifier recorded alongside vault ciphertext, so the key can be rotated later. |
| `encryption_key` | `WEBMAIL_SESSION_ENCRYPTION_KEY` | — (required) | base64 of exactly 32 bytes (AES-256). Never commit a real key. |
| `[[session.retired_keys]]` | `WEBMAIL_SESSION_RETIRED_KEYS` | — | Decryption-only keys kept after a rotation; each entry has `key_id` and `encryption_key`. |

Generate a key with `openssl rand -base64 32`. Because the value is a secret,
prefer `WEBMAIL_SESSION_ENCRYPTION_KEY` over the file. Validation rejects a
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

```
WEBMAIL_SESSION_RETIRED_KEYS="2026-01:<base64 key>,2025-10:<base64 key>"
```

Each retired key id must be non-empty, distinct from the active `key_id` and
from the other retired ids, and decode to 32 bytes.

### Rotating the session encryption key

`webmail-rotate-key` re-encrypts every session vault row under the active key.
Run it against a **stopped or quiesced server**:

1. Generate the new key: `openssl rand -base64 32`.
2. Stop the webmail server.
3. Set `session.key_id` to a new label and `session.encryption_key` to the new
   key, and move the old key and its label into `[[session.retired_keys]]`.
4. **Dry-run first**: `webmail-rotate-key -dry-run`. It reports how many rows are
   sealed under each key, how many it would rewrite, and how many the keyring
   **cannot open** — and exits non-zero if any row is unreadable. It writes
   nothing.
5. Run `webmail-rotate-key` (it reads the same `WEBMAIL_CONFIG` as the server).
   It logs the number of rows re-encrypted and exits non-zero on any failure.
6. Start the server. It opens rows under the active key and any retired key.
7. Once rotation has succeeded, remove the retired entry and restart.

The dry run is a check rather than a formality: an unreadable row means the
configured keyring is missing a key (a retired entry removed too early, or the
wrong key supplied), and a real rotation would have stopped part-way through.

The vault never seals under a retired key, only opens with it, so a rotation
interrupted partway leaves every row readable. The command skips a version-2
row already under the active key and re-seals a version-1 row as version 2 (so
it gains the binding-authenticated envelope), so a failed or interrupted run
can simply be repeated.

## `[limits]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `max_message_size` | `WEBMAIL_LIMITS_MAX_MESSAGE_SIZE` | `26214400` (25 MiB) | Largest message fetched or sent, in bytes. |
| `max_attachments` | `WEBMAIL_LIMITS_MAX_ATTACHMENTS` | `50` | Maximum attachments per message. |
| `max_recipients` | `WEBMAIL_LIMITS_MAX_RECIPIENTS` | `100` | Maximum envelope recipients per send; ≥ 1. |
| `page_size` | `WEBMAIL_LIMITS_PAGE_SIZE` | `50` | Messages per list page (fetched as `page_size + 1` to detect more pages). |

## `[carddav]`

The address book endpoint. Contacts live on the CardDAV server (Radicale);
the webmail is a client, keeps no local contacts table, and authenticates each
request with the signed-in user's mail username/password from the session
password vault — there is no second credential.

The webmail discovers the user's address book per RFC 6764: it probes
`/.well-known/carddav`, resolves `current-user-principal` and
`addressbook-home-set`, and falls back to enumerating the principal's children
when the home set is absent (Radicale). If the user has no address book, it
creates one with an Extended MKCOL (RFC 5689). Only when discovery cannot run
at all is the configured `url` path used directly, and that fallback is logged.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `WEBMAIL_CARDDAV_URL` | `https://dav.assilvestrar.club/radicale/` | Absolute URL of the CardDAV endpoint, either a host/base URL or a collection URL. The user's address book is discovered from it via `/.well-known/carddav` and the DAV principal; if discovery is unsupported, the path is treated as the collection directly. |
| `address_book_name` | `WEBMAIL_CARDDAV_ADDRESS_BOOK_NAME` | `contacts` | Name of the address book collection created (Extended MKCOL) when the user has none. It has no effect once a collection is discovered, and must be a single path segment. |

## `[caldav]`

The calendar endpoint. Calendars and events live on the CalDAV server
(Radicale); the webmail is a client, keeps no local event table, and
authenticates each request with the signed-in user's mail username/password
from the session password vault — there is no second credential.

The webmail discovers the user's calendar per RFC 6764: it probes
`/.well-known/caldav`, resolves `current-user-principal` and
`calendar-home-set`, and enumerates the calendars under the home set. If the
user has no calendar, it creates one with an Extended MKCOL (RFC 5689). Only
when discovery cannot run at all is the configured `url` path used directly,
and that fallback is logged. The agenda reads with a live `calendar-query`
time-range REPORT per render: there is no local mirror and no reconciliation.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `url` | `WEBMAIL_CALDAV_URL` | `https://dav.assilvestrar.club/radicale/` | Absolute URL of the CalDAV endpoint, either a host/base URL or a collection URL. The user's calendar is discovered from it via `/.well-known/caldav` and the DAV principal; if discovery is unsupported, the path is treated as the collection directly. |
| `calendar_name` | `WEBMAIL_CALDAV_CALENDAR_NAME` | `calendar` | Name of the calendar collection created (Extended MKCOL) when the user has none. It has no effect once a collection is discovered, and must be a single path segment without slashes or dot segments. |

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
| `level` | `WEBMAIL_LOG_LEVEL` | `info` | One of `debug`, `info`, `warn`, `error` (case- and whitespace-insensitive). Anything else fails startup, so a typo cannot silently leave the logger at the default. |
