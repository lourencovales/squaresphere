# Webmail

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an
existing Postfix + Dovecot + Postgres mail stack: it reads mail over IMAP,
submits over SMTP, and keeps its own sessions, settings and caches in a database
separate from the mail server's. It is a protocol client — your mail stays
where it already is.

One Go binary replaces the nginx + php-fpm + Roundcube tier of that stack;
Dovecot, Postfix and Postgres stay exactly as they are.

## What it does

Both have the everyday surface: folders, message lists, reading,
compose/reply/forward, drafts, attachments, search, delete/star/move, keyboard
shortcuts, settings and light/dark theme. The table below covers only where the
two differ: Roundcube ships calendar, address book, invitations and reminders as
separate plugins.

| Capability | Webmail | Roundcube |
| --- | --- | --- |
| What you deploy | one Go binary, assets and templates embedded, TLS terminated in-process | nginx + php-fpm + a PHP application tree |
| Read a visited page offline, installable as an app | built in (PWA) | — |
| Address book | built in (CardDAV client) | plugin |
| Calendar: day/week/month/agenda views, event CRUD, timezone-aware recurrence | built in (CalDAV client) | plugin |
| Calendar invitations: send request/cancel, RSVP, apply replies | built in (iMIP) | plugin |
| Calendar reminders | built in (`VALARM`) | plugin |

### Known limitations

- **Calendar** — an edit applies to a single occurrence or to the whole series,
  never "this and future". There is no calendar sharing and there are no ACLs.
- **Invitations** — iMIP messages are unsigned: sending one asks for
  confirmation, and a recipient cannot verify it came from you.
- **Reminders** — `VALARM` notifications fire in the background, best-effort,
  through the service worker.
- **Offline** — reading only, and page-shaped: the pages you have already
  visited. There is no client-side sync, so no offline compose and no outgoing
  queue.
- **Contacts and calendar are clients, not stores** — both keep their data on a
  CardDAV/CalDAV server named by `carddav.url` / `caldav.url`; there is no local
  fallback.
- **No plugin loading** — v1 ships the seams and a hook bus, and loads nothing
  ([ADR-0004](docs/adr/0004-plugin-seams-not-plugins.md)).
- **No OpenPGP and no S/MIME** — messages are rendered and sent as they arrive.
- **English only** — the interface is not translated, and there is no spell
  check.

## Quickstart

Prerequisites: Go 1.27.1 or later and a Postgres database. Reading and sending
mail also needs an IMAP account and an SMTP submission account (usually the same
credential).

```sh
go build -o webmail ./cmd/webmail
go build -o webmail-migrate ./cmd/migrate

# Create the schema (the DSN can also come from WEBMAIL_POSTGRES_DSN).
./webmail-migrate -dsn 'postgres://webmail:webmail@127.0.0.1:5432/webmail?sslmode=disable'

# The one required setting: 32 bytes, base64-encoded.
export WEBMAIL_SESSION_ENCRYPTION_KEY="$(openssl rand -base64 32)"

./webmail
```

Check that it is up, then open <http://localhost:8080> and log in with your IMAP
credentials.

```sh
curl -fsS http://localhost:8080/readyz   # prints: ok
```

If it exits at startup, the error names the setting. The two usual causes are a
missing `WEBMAIL_SESSION_ENCRYPTION_KEY` and a schema that was never migrated.

The defaults put Dovecot, submission and Postgres on localhost; `WEBMAIL_IMAP_HOST`,
`WEBMAIL_SMTP_HOST` and `WEBMAIL_POSTGRES_DSN` move them. Every key, its
`WEBMAIL_*` override and its default is in
[`docs/configuration.md`](docs/configuration.md), and
[`config.example.toml`](config.example.toml) is the same set as a copyable file.

For a real deployment — systemd, TLS, Dovecot/Postfix notes, the optional SQLite
backend, backup, upgrades — read [`docs/deployment.md`](docs/deployment.md). The
integration suite runs against a real mail server and Postgres: it reads its
credentials from `$WEBMAIL_DEV_ENV` (a file outside the repo, chmod 600) and
skips cleanly when that is absent, and `scripts/seed-mail.sh` /
`scripts/reset-mail.sh` populate and clear the fixture corpus.

## Docs

Every document, in its tier and with one line each, is listed in
[`docs/README.md`](docs/README.md); these are the ones an operator opens first.
Packages are one per subsystem under `internal/`, with the entrypoints in `cmd/`;
the seams they expose and the reasons behind them are recorded in
[`docs/adr/`](docs/adr/README.md).

| Document | What it answers |
| --- | --- |
| [`docs/deployment.md`](docs/deployment.md) | Deploying it: prerequisites, database, systemd, TLS, Dovecot/Postfix, backup, upgrades. |
| [`docs/configuration.md`](docs/configuration.md) | Every key, its `WEBMAIL_*` override, its default. |
| [`docs/compatibility.md`](docs/compatibility.md) | What is frozen, what is deprecated, and the support envelope. |
| [`docs/adr/0001-mail-library-stack.md`](docs/adr/0001-mail-library-stack.md) | The mail library stack — IMAP, SMTP, MIME, SASL, Postgres — and the fork it rejects. |
| [`CHANGELOG.md`](CHANGELOG.md) | Every release, with the narrative that used to sit in separate release notes. |

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

The numbers that matter, how they were measured and on what hardware are in
[`docs/benchmarks.md`](docs/benchmarks.md); the settings that move them, with
their defaults, are in [`docs/configuration.md`](docs/configuration.md); the
Dovecot-side limits they have to fit inside are in
[`docs/deployment.md`](docs/deployment.md).
