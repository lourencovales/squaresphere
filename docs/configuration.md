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

## `[smtp]`

The submission server used to send mail.

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `host` | `WEBMAIL_SMTP_HOST` | `localhost` | SMTP host. |
| `port` | `WEBMAIL_SMTP_PORT` | `587` | 1–65535. |
| `starttls` | `WEBMAIL_SMTP_STARTTLS` | `true` | Require STARTTLS. |
| `timeout` | `WEBMAIL_SMTP_TIMEOUT` | `30s` | Overall command timeout. |
| `dial_timeout` | `WEBMAIL_SMTP_DIAL_TIMEOUT` | `10s` | Connection timeout. |

## `[postgres]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `dsn` | `WEBMAIL_POSTGRES_DSN` | `postgres://webmail:webmail@localhost:5432/webmail?sslmode=disable` | libpq/pgx connection string. |
| `max_conns` | `WEBMAIL_POSTGRES_MAX_CONNS` | `10` | Pool maximum, ≥ 1. |
| `min_conns` | `WEBMAIL_POSTGRES_MIN_CONNS` | `1` | Pool minimum, ≥ 0 and ≤ `max_conns`. |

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

Generate a key with `openssl rand -base64 32`. Because the value is a secret,
prefer `WEBMAIL_SESSION_ENCRYPTION_KEY` over the file. Validation rejects a
missing key, non-base64 text, or a decoded length other than 32 bytes.

## `[limits]`

| Key | Env | Default | Notes |
| --- | --- | --- | --- |
| `max_message_size` | `WEBMAIL_LIMITS_MAX_MESSAGE_SIZE` | `26214400` (25 MiB) | Largest message fetched or sent, in bytes. |
| `max_attachments` | `WEBMAIL_LIMITS_MAX_ATTACHMENTS` | `50` | Maximum attachments per message. |
| `max_recipients` | `WEBMAIL_LIMITS_MAX_RECIPIENTS` | `100` | Maximum envelope recipients per send; ≥ 1. |
| `page_size` | `WEBMAIL_LIMITS_PAGE_SIZE` | `50` | Messages per list page (fetched as `page_size + 1` to detect more pages). |
