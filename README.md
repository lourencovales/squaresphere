# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an existing
postfix + dovecot + postgres mail stack. The plan of record is
`docs/BLUEPRINT.md` (rendered from `docs/blueprint.json`); architecture
decisions live in `docs/adr/` and domain vocabulary in `GLOSSARY.md`.
Deployment is documented in [`docs/deployment.md`](docs/deployment.md); the
**v1.0 compatibility and support policy** — the frozen config, routes and
schema, the deprecation policy and the support envelope — is
[`docs/compatibility.md`](docs/compatibility.md); what
shipped in this release and its known limitations are in
[`docs/release-notes-v1.0.md`](docs/release-notes-v1.0.md) (the v0.9 baseline is
[`docs/release-notes-v0.9.md`](docs/release-notes-v0.9.md), the v0.8 baseline is
[`docs/release-notes-v0.8.md`](docs/release-notes-v0.8.md), the v0.7 baseline is
[`docs/release-notes-v0.7.md`](docs/release-notes-v0.7.md), the v0.6 baseline is
[`docs/release-notes-v0.6.md`](docs/release-notes-v0.6.md), and the v0.5, v0.4,
v0.3, v0.2 and v0.1 baselines are
[`docs/release-notes-v0.5.md`](docs/release-notes-v0.5.md),
[`docs/release-notes-v0.4.md`](docs/release-notes-v0.4.md),
[`docs/release-notes-v0.3.md`](docs/release-notes-v0.3.md),
[`docs/release-notes-v0.2.md`](docs/release-notes-v0.2.md) and
[`docs/release-notes-v0.1.md`](docs/release-notes-v0.1.md)).

## Quickstart

Prerequisites: Go 1.27 and a Postgres database. To read and send mail you also
need an IMAP account and an SMTP submission account (usually the same
credential).

```sh
go build -o webmail ./cmd/webmail
go build -o webmail-migrate ./cmd/migrate

# Create the schema (the DSN can also come from WEBMAIL_POSTGRES_DSN).
./webmail-migrate -dsn 'postgres://webmail:webmail@127.0.0.1:5432/webmail?sslmode=disable'

# Point the process at your mail server and a fresh vault key.
export WEBMAIL_SESSION_ENCRYPTION_KEY="$(openssl rand -base64 32)"
export WEBMAIL_IMAP_HOST=mail.example.com
export WEBMAIL_SMTP_HOST=mail.example.com
export WEBMAIL_POSTGRES_DSN='postgres://webmail:webmail@127.0.0.1:5432/webmail?sslmode=disable'

./webmail
```

Open <http://localhost:8080> and log in with your IMAP credentials.
`config.example.toml` lists every knob and `docs/configuration.md` documents
them all; the production runbook (systemd, TLS, Dovecot/Postfix notes, backup,
upgrades) is `docs/deployment.md`.

## Feature matrix

How v1.0 compares with a Roundcube-class deployment. "Partial" means the
feature works but with a documented limitation.

v1.0 adds no feature — it is the release where the interfaces freeze. The rows
that changed are the operability ones (health endpoints, the enforced quality
gate, the documented support envelope); everything else is the v0.9 surface, now
promised rather than merely present.

| Capability | Webmail | Roundcube |
| --- | --- | --- |
| IMAP login, server-side sessions, encrypted password vault | Yes | Yes |
| Storage backend | Yes (Postgres by default; optional embedded SQLite with OFD locking for small single-instance installs) | Yes (Postgres/MySQL/SQLite) |
| SQLite → Postgres store migration | Yes (`webmail-migrate-store`, one-way) | n/a |
| Folder tree with special-use mapping and unread/status badges | Yes | Yes |
| Paginated, server-sorted message list with a Postgres envelope cache | Yes (batched cold sync + progressive first paint) | Yes |
| On-screen delete (expunge-with-confirm) and star (`\Flagged`) | Yes (`d`/`s` shortcuts) | Yes |
| HTML rendering with sanitization, sandboxed iframe, remote-image blocking | Yes | Yes |
| Plain-text fallback and charset decoding | Yes | Yes |
| Attachments (view metadata and download) | Yes | Yes |
| Compose, reply, reply-all, forward, drafts, send (587 STARTTLS), save-to-Sent | Yes | Yes |
| Search over cached envelopes with IMAP fallback | Yes (SQLite uses an FTS5 trigram index; Postgres scans) | Yes |
| Realtime new-mail updates | Yes (per-user+mailbox IDLE, cap 2, + long poll) | Yes |
| Quota display | Partial (live `QUOTA` deferred in v0.2, **unsupported since v1.0** → graceful unavailable) | Yes |
| Keyboard shortcuts | Yes (`j` `k` `o`/Enter `r` `f` `d` `s` `?`) | Yes |
| Per-user settings, light/dark theme, responsive layout | Yes | Yes |
| Address book / contacts (CardDAV) | Yes | Yes |
| Calendar (CalDAV): day/week/month/agenda views, event CRUD, recurrence | Yes (config-gated; day/week hour grid whose events open from the whole box, by pointer or keyboard) | Yes |
| Calendar invitations (iMIP: send request/cancel, RSVP, apply replies) | Yes (unsigned — no S/MIME; prompt/confirm) | Yes |
| Calendar reminders (`VALARM`, notifications) | Yes (background best-effort via the service worker) | Yes |
| Installable PWA (manifest, service worker, home-screen) | Yes | Partial |
| Offline reading | Partial (read-only: the pages you have visited) | Partial |
| Timezone-aware recurrence, single-occurrence vs series edits | Yes (no "this and future") | Yes |
| Send-as identities / aliases | Yes (display name + From + Reply-To) | Yes |
| Sieve / filter editing (ManageSieve) | Yes (config-gated; live verify **unsupported since v1.0**) | Yes |
| Session encryption key rotation | Yes (`webmail-rotate-key`) | Yes |
| Health/readiness endpoints (`/healthz`, `/readyz`) | Yes | No |
| OpenPGP / S/MIME | No | Via plugins |
| Plugin loading | No (compile-time seams + hook bus only) | Yes |
| Application-UI internationalisation, spell check | No | Yes |

The v0.9 release closed the v0.8 residuals (the reply ledger, the editable retry
form, the occurrence-delete retry, the retried clear-all `CANCEL` identity, and
the hour-grid cosmetics); the remaining calendar limitations (no "this and
future", sharing/ACLs) and the unsigned-invitation gap are recorded in
[`docs/release-notes-v0.9.md`](docs/release-notes-v0.9.md) and
[`docs/release-notes-v0.6.md`](docs/release-notes-v0.6.md), and the queued-actions
/ client-side-sync item is deferred, blocked on superseding
[ADR-0014](docs/adr/0014-offline-service-worker.md). The v0.6 offline
limitations (read-only, page-shaped offline; best-effort background reminders)
are in the same document; the v0.2 deferrals (live QUOTA and ManageSieve
verification, the CardDAV/nginx edge fix, the multi-tab cap-2 IDLE behaviour)
remain in [`docs/release-notes-v0.2.md`](docs/release-notes-v0.2.md).

## Library stack

| Purpose | Library | Why |
| --- | --- | --- |
| IMAP client | `github.com/emersion/go-imap/v2` | Active line (v2); folded-in IDLE/UIDPLUS/SORT/SPECIAL-USE, streaming APIs, `UnilateralDataHandler`, and CONDSTORE needed by the envelope cache. v1 is frozen and has none of these. |
| SMTP client | `github.com/emersion/go-smtp` | Maintained RFC 5321 client + server; replaces the frozen stdlib `net/smtp`. |
| MIME parsing | `github.com/emersion/go-message` (+ `charset`) | Streaming RFC 5322/2045/2046/2047 parser; the `charset` blank import adds charset decoding for bodies and RFC 2047 words. |
| SASL | `github.com/emersion/go-sasl` | PLAIN/LOGIN/EXTERNAL/OAUTHBEARER mechanisms shared by IMAP and SMTP auth. |
| Postgres | `github.com/jackc/pgx/v5` | First-class Postgres driver and `pgxpool`; the default storage backend (sessions, settings, envelope cache). |
| SQLite (optional) | `modernc.org/sqlite` | CGO-free `database/sql` driver for the optional embedded backend; keeps the release build self-contained, and its FTS5 engine backs SQLite search (trigram tokenizer) with OFD locking enabled in code (see [ADR-0015](docs/adr/0015-sqlite-storage-backend.md)). |
| HTML sanitizing | `github.com/microcosm-cc/bluemonday` | Policy-driven sanitizer for untrusted email HTML. |
| HTML → text | `github.com/jaytaylor/html2text` | Plain-text fallback rendering of HTML-only mail. |
| TOML config | `github.com/pelletier/go-toml/v2` | Strict TOML decoding (`DisallowUnknownFields`) so a typo'd key fails fast at startup. |

Exact versions are pinned in `go.mod`/`go.sum`. `go-imap/v2` is pinned at or
above `v2.0.0-beta.8` per `docs/adr/0001-mail-library-stack.md`.

### Why not `go-mail/mail`

`github.com/go-mail/mail` is **not** a fork of `emersion/go-message`. It is a
fork of **gomail**, a sending-only wrapper with no MIME parsing engine, and its
repository was **archived (read-only) on 2024-11-28**. It is unmaintained and
would not cover parsing, so new work uses `go-smtp` for sending and
`go-message` for parsing. See `docs/research/00-go-mail-libraries.md`.

## Layout

```text
cmd/webmail/          server entrypoint
cmd/migrate/          Postgres migration runner
cmd/webmail-migrate-store/  SQLite → Postgres data-migration CLI
cmd/webmail-rotate-key/  offline session-key rotation CLI
internal/
  addressbook/        CardDAV address book client
  auth/               login verification
  cache/              envelope cache (Postgres + SQLite backends)
  calendar/           CalDAV calendar client and event model
  compose/            message composition
  config/             TOML + env configuration
  dav/                shared DAV discovery (address book + calendar)
  imap/               IMAP client, pool, sync, IDLE
  mailbox/            folder roles, quota and batch-mutation vocabulary
  mailparse/          message model and MIME parsing
  managesieve/        ManageSieve (RFC 5804) client and Sieve builder
  plugins/            v1 plugin seams (no plugins yet)
  sanitize/           HTML/CSS sanitization
  server/             HTTP server, routing, middleware
  session/            server-side sessions, password vault, key rotation
  smtp/               mail sending
  storage/            backend seam; Postgres (pgx) and embedded SQLite
  storage/conformance/  one cross-driver behaviour contract, run on both backends
  storage/migratestore/  SQLite → Postgres table copy behind the seam
  store/              user/settings/identity stores (Postgres + SQLite)
  uerr/               user-safe error text, kept apart from operator detail
  undo/               bounded per-user stacks of reversible commands
  updates/            per-user mailbox-change bus
  web/                render helpers and handlers
migrations/           Postgres and SQLite schema migrations
templates/            html/template layouts (partials/ for fragments)
static/               vendored assets (htmx, css, js)
tests/faketier/       hermetic in-process IMAP/SMTP fake tier
tests/integration/    integration tests against the dev mail stack
docs/                 blueprint, ADRs, research, configuration
```

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

## Configuration

Copy `config.example.toml` and point `WEBMAIL_CONFIG` at it, or rely on the
development defaults plus `WEBMAIL_*` environment overrides. The session
encryption key is required and should be supplied via
`WEBMAIL_SESSION_ENCRYPTION_KEY` (`openssl rand -base64 32`). See
`docs/configuration.md` for every key and its environment override.

## Performance tuning

Measured numbers, the method, and the hardware caveat live in
`docs/benchmarks.md`; deployment-side Dovecot tuning is in
`docs/deployment.md`. The knobs that move those numbers:

| Knob | Default | Effect / measured |
| --- | --- | --- |
| `imap.pool_size` | `3` | IMAP connections per pooled user; keep it ≤ Dovecot's `mail_max_userip_connections` (which must also cover up to two per-user IDLE watchers). |
| `limits.page_size` | `50` | Rows one message-list page and one OOB realtime swap render. A warm 50-row page lists in ~2.1ms (p95 ~2.4ms) over a 10k-message cache. |
| `postgres.max_conns` / `postgres.min_conns` | `10` / `1` | Cache-read concurrency (one index `Get` + one envelope `List` per page). |
| `session.ttl` / `session.idle_ttl` | `24h` / `12h` | Session and password-vault lifetime; unrelated to the envelope cache. |
| Render cache size | `256` entries | Bounds the in-memory sanitized-body LRU (`sanitize.NewRenderCache`); a miss re-sanitizes a marketing email in ~0.19ms. |
| `mail_max_userip_connections` | Dovecot | Cap on concurrent IMAP connections per user/IP; size it to `imap.pool_size` + the IDLE watchers (INBOX plus the viewed folder, cap 2). |
| `imap_idle_notify_interval` | Dovecot | How often IDLE keep-alives/notifications fire; longer means fewer wake-ups and more latency in the realtime path. |
| `mail_always_cache_fields` | Dovecot | Set to `imap.envelope imap.bodystructure` so the batched list/open FETCHes do not re-derive fields. |
| mailbox format | sdbox vs maildir | sdbox batches multi-message FETCHes better than maildir. |

The envelope cache has no TTL — rows are durable per UIDVALIDITY and removed
by wipe/expunge — so there is no cache-expiry knob to tune yet.

