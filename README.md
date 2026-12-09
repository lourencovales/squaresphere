# Squaresphere

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an
existing Postfix + Dovecot + Postgres mail stack: it reads mail over IMAP,
submits over SMTP, and keeps its own sessions, settings and caches in a database
separate from the mail server's. It is a protocol client — your mail stays
where it already is.

One Go binary replaces the nginx + php-fpm + Roundcube tier of that stack;
Dovecot, Postfix and Postgres stay exactly as they are.

| Light | Dark |
| --- | --- |
| ![The mailbox: folder list, message list and the reading pane, light theme](docs/img/mail-light.png) | ![The same mailbox in the dark theme](docs/img/mail-dark.png) |

| Reading a message, light | Reading a message, dark |
| --- | --- |
| ![Reading a message: the action row, quoted text and the keyboard footer](docs/img/message-light.png) | ![The same message in the dark theme](docs/img/message-dark.png) |

| Calendar, light | Calendar, dark |
| --- | --- |
| ![The calendar month view with events from the account's CalDAV collection](docs/img/calendar-light.png) | ![The same calendar in the dark theme](docs/img/calendar-dark.png) |

| Contacts, light | Contacts, dark |
| --- | --- |
| ![The contacts page: the CardDAV address book, its search and the new-contact form](docs/img/contacts-light.png) | ![The same contacts page in the dark theme](docs/img/contacts-dark.png) |

## What it does

The everyday surface: folders, message lists, reading — HTML mail renders in a
sandboxed frame — compose, reply, forward, drafts, attachments, search, delete,
star, move, keyboard shortcuts, settings, and light and dark themes. Sessions,
settings and caches live in Postgres by default; an embedded SQLite backend is
opt-in for single-instance installs.

Where a webmail usually reaches for plugins, these are built in:

- **Calendar** — day, week, month and agenda views, event creation and editing,
  timezone-aware recurrence.
- **Address book** — a CardDAV client against your existing DAV server.
- **Invitations** — iMIP: send a meeting request or cancellation, RSVP to one,
  and have a reply update the event.
- **Reminders** — `VALARM` notifications fire in the background through the
  service worker.
- **Offline reading** — the app installs as a PWA and serves the pages you have
  already visited with no network.

## Quickstart

Prerequisites: Go 1.27.1 or later and a Postgres database. Reading and sending
mail also needs an IMAP account and an SMTP submission account (usually the same
credential).

```sh
go build -o squaresphere ./cmd/squaresphere
go build -o squaresphere-migrate ./cmd/migrate

# Create the schema (the DSN can also come from SQUARESPHERE_POSTGRES_DSN).
./squaresphere-migrate -dsn 'postgres://squaresphere:squaresphere@127.0.0.1:5432/squaresphere?sslmode=disable'

# The one required setting: 32 bytes, base64-encoded.
export SQUARESPHERE_SESSION_ENCRYPTION_KEY="$(openssl rand -base64 32)"

./squaresphere
```

Check that it is up, then open <http://localhost:8080> and log in with your IMAP
credentials.

```sh
curl -fsS http://localhost:8080/readyz   # prints: ok
```

If it exits at startup, the error names the setting. The two usual causes are a
missing `SQUARESPHERE_SESSION_ENCRYPTION_KEY` and a schema that was never migrated.

The defaults put Dovecot, submission and Postgres on localhost; `SQUARESPHERE_IMAP_HOST`,
`SQUARESPHERE_SMTP_HOST` and `SQUARESPHERE_POSTGRES_DSN` move them. Every key, its
`SQUARESPHERE_*` override and its default is in
[`docs/configuration.md`](docs/configuration.md), and
[`config.example.toml`](config.example.toml) is the same set as a copyable file.

For a real deployment — systemd, TLS, Dovecot/Postfix notes, the optional SQLite
backend, backup, upgrades — read [`docs/deployment.md`](docs/deployment.md).

## Known limitations

- **Calendar** — an edit applies to a single occurrence or to the whole series,
  never "this and future". There is no calendar sharing and there are no ACLs.
- **Invitations** — iMIP messages are unsigned: sending one asks for
  confirmation, and a recipient cannot verify it came from you.
- **Reminders** — with the server's VAPID keys configured, due reminders are
  pushed to subscribed devices (desktop browsers deliver push only while the
  browser process runs); unconfigured, they fire through the service worker
  while a Squaresphere tab is open. Either way they are best-effort.
- **Offline** — reading only, and page-shaped: the pages you have already
  visited. There is no client-side sync, so no offline compose and no outgoing
  queue.
- **Contacts and calendar are clients, not stores** — both keep their data on a
  CardDAV/CalDAV server named by `carddav.url` / `caldav.url`; there is no local
  fallback.
- **No plugin loading** — the seams and the hook bus exist, and nothing loads
  through them ([ADR-0004](docs/adr/0004-plugin-seams-not-plugins.md)).
- **No OpenPGP and no S/MIME** — messages are rendered and sent as they arrive.
- **English only** — the interface is not translated, and there is no spell
  check.

## Docs

Every document, in its tier and with one line each, is listed in
[`docs/README.md`](docs/README.md); these are the ones an operator opens first.
Packages are one per subsystem under `internal/`, with the entrypoints in `cmd/`;
the seams they expose and the reasons behind them are recorded in
[`docs/adr/`](docs/adr/README.md).

| Document | What it answers |
| --- | --- |
| [`docs/deployment.md`](docs/deployment.md) | Deploying it: prerequisites, database, systemd, TLS, Dovecot/Postfix, backup, upgrades. |
| [`docs/configuration.md`](docs/configuration.md) | Every key, its `SQUARESPHERE_*` override, its default. |
| [`docs/compatibility.md`](docs/compatibility.md) | What is frozen, what is deprecated, and the support envelope. |
| [`docs/adr/0001-mail-library-stack.md`](docs/adr/0001-mail-library-stack.md) | The mail library stack — IMAP, SMTP, MIME, SASL, Postgres — and the fork it rejects. |
| [`CHANGELOG.md`](CHANGELOG.md) | Every release, with the narrative that used to sit in separate release notes. |

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

The integration suite runs against a real mail server and Postgres; it skips
cleanly when their credentials are absent. The unit tests need nothing but Go.

The numbers that matter, how they were measured and on what hardware are in
[`docs/benchmarks.md`](docs/benchmarks.md); the settings that move them, with
their defaults, are in [`docs/configuration.md`](docs/configuration.md); the
Dovecot-side limits they have to fit inside are in
[`docs/deployment.md`](docs/deployment.md).
