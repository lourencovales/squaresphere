# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an
existing postfix + dovecot + postgres mail stack: it reads mail over IMAP,
submits over SMTP, and keeps its own sessions, settings and caches in a database
separate from the mail server's. It is a protocol client — your mail stays
where it already is.

## Quickstart

Prerequisites: Go 1.27 and a Postgres database. To read and send mail you also
need an IMAP account and an SMTP submission account (usually the same
credential).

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
`config.example.toml` lists every knob; the reference for all of them is
[`docs/configuration.md`](docs/configuration.md).

That is enough to look at the app. For a development checkout against the real
dev mail server and Postgres, with the test accounts, the seed scripts and the
trap register, read [`docs/dev-environment.md`](docs/dev-environment.md). For a
server — systemd, TLS, Dovecot/Postfix notes, backup, upgrades — read
[`docs/deployment.md`](docs/deployment.md).

## Configuration

Configuration is one TOML file (path in `WEBMAIL_CONFIG`) plus `WEBMAIL_*`
environment overrides, which always win. The **only required value** is the
session encryption key, best supplied through the environment:

```sh
export WEBMAIL_SESSION_ENCRYPTION_KEY="$(openssl rand -base64 32)"
```

Every key, its environment override and its default are in
[`docs/configuration.md`](docs/configuration.md); [`config.example.toml`](config.example.toml)
is the same set as a copyable file.

## What it does

How v1.0 compares with a Roundcube-class deployment. "Partial" means the
feature works but with a documented limitation.

v1.0 adds no feature — it is the release where the interfaces freeze. The rows
that changed are the operability ones (health endpoints, the enforced quality
gate, the documented support envelope); everything else is the v0.9 surface, now
promised rather than merely present.

| Capability | Webmail | Roundcube |
| --- | --- | --- |
| IMAP login, server-side sessions, encrypted password vault | Yes | Yes |
| Storage backend | Yes¹ | Yes (Postgres/MySQL/SQLite) |
| SQLite → Postgres store migration | Yes² | n/a |
| Folder tree with special-use mapping and unread/status badges | Yes | Yes |
| Paginated, server-sorted message list with a Postgres envelope cache | Yes³ | Yes |
| On-screen delete (expunge-with-confirm) and star (`\Flagged`) | Yes⁷ | Yes |
| HTML rendering with sanitization, sandboxed iframe, remote-image blocking | Yes | Yes |
| Plain-text fallback and charset decoding | Yes | Yes |
| Attachments (view metadata and download) | Yes | Yes |
| Compose, reply, reply-all, forward, drafts, send (587 STARTTLS), save-to-Sent | Yes | Yes |
| Search over cached envelopes with IMAP fallback | Yes⁴ | Yes |
| Realtime new-mail updates | Yes⁵ | Yes |
| Quota display | Partial⁶ | Yes |
| Keyboard shortcuts | Yes⁷ | Yes |
| Per-user settings, light/dark theme, responsive layout | Yes | Yes |
| Address book / contacts (CardDAV) | Yes | Yes |
| Calendar (CalDAV): day/week/month/agenda views, event CRUD, recurrence | Yes⁸ | Yes |
| Calendar invitations (iMIP: send request/cancel, RSVP, apply replies) | Yes⁹ | Yes |
| Calendar reminders (`VALARM`, notifications) | Yes¹⁰ | Yes |
| Installable PWA (manifest, service worker, home-screen) | Yes | Partial |
| Offline reading | Partial¹¹ | Partial |
| Timezone-aware recurrence, single-occurrence vs series edits | Yes¹² | Yes |
| Send-as identities / aliases | Yes¹³ | Yes |
| Sieve / filter editing (ManageSieve) | Yes¹⁴ | Yes |
| Session encryption key rotation | Yes¹⁵ | Yes |
| Health/readiness endpoints (`/healthz`, `/readyz`) | Yes | No |
| OpenPGP / S/MIME | No | Via plugins |
| Plugin loading | No¹⁶ | Yes |
| Application-UI internationalisation, spell check | No | Yes |

Footnotes for the Webmail column:

1. Postgres by default; an optional embedded SQLite backend with OFD locking suits small single-instance installs — [SQLite deployments](docs/deployment.md#8-sqlite-deployments).
2. `webmail-migrate-store` copies SQLite data into Postgres, one way — [procedure](docs/deployment.md#9-migrating-sqlite-to-postgres).
3. Batched cold sync plus a progressive first paint, so a large folder shows rows before the sync finishes.
4. SQLite uses an FTS5 trigram index for search; Postgres scans the envelope cache.
5. Realtime updates use a per-user, per-mailbox IDLE watcher (cap 2) plus a long poll.
6. Live `QUOTA` was deferred in v0.2 and is **unsupported since v1.0**; the footer degrades to "unavailable" rather than failing the folder load.
7. Shortcuts: `j` `k` `o`/Enter `r` `f` `d` `s` `?`.
8. Calendar is config-gated: day/week hour grid whose events open from the whole box, by pointer or keyboard.
9. Invitations are unsigned (no S/MIME) and sending asks for confirmation.
10. Reminders fire in the background, best-effort, through the service worker.
11. Offline reading is read-only and page-shaped: the pages you have visited.
12. Recurrence is timezone-aware; an edit applies to a single occurrence or the series, never "this and future".
13. Identities carry a display name, a From address and a Reply-To.
14. Sieve editing is config-gated; live verification is **unsupported since v1.0** (the reference server refuses 4190).
15. Key rotation is the offline `webmail-rotate-key` CLI over a read-side keyring ([ADR-0010](docs/adr/0010-session-key-rotation-keyring.md)).
16. v1 ships no plugin loading; the seams and a hook bus are in place ([ADR-0004](docs/adr/0004-plugin-seams-not-plugins.md)).

### Known limitations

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

## How it is built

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

## Library choices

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

## Docs

| Document | What it answers |
| --- | --- |
| [`docs/deployment.md`](docs/deployment.md) | Deploying it: prerequisites, database, systemd, TLS, Dovecot/Postfix, backup, upgrades. |
| [`docs/configuration.md`](docs/configuration.md) | Every key, its `WEBMAIL_*` override, its default. |
| [`docs/dev-environment.md`](docs/dev-environment.md) | Running it locally against the dev mail server, Postgres and the browser smoke tool. |
| [`DESIGN.md`](DESIGN.md) | The committed design rules the UI is held to. |
| [`GLOSSARY.md`](GLOSSARY.md) | The domain vocabulary — one spelling per concept. |
| [`docs/adr/README.md`](docs/adr/README.md) | Architecture decisions, indexed with their status. |
| [`docs/BLUEPRINT.md`](docs/BLUEPRINT.md) | The plan of record, rendered from `docs/blueprint.json` by `scripts/render-blueprint.py`. |
| [`docs/compatibility.md`](docs/compatibility.md) | What is frozen, what is deprecated, and the support envelope. |
| [`CHANGELOG.md`](CHANGELOG.md) | Every release with its notes; the per-release detail behind the feature matrix. |
| [`docs/release-notes-v2.0.md`](docs/release-notes-v2.0.md) | The current release; earlier releases are `docs/release-notes-v*.md` beside it. |
| [`docs/benchmarks.md`](docs/benchmarks.md) | Measured numbers, the method, the hardware caveat. |

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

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

