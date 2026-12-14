# Squaresphere

A self-hosted IMAP/SMTP webmail client in Go + htmx, built to sit on an
existing Postfix + Dovecot + Postgres mail stack: it reads mail over IMAP,
submits over SMTP, and keeps its own sessions, settings and caches in a database
separate from the mail server's.

The project started as a way to replace Roundcube (hence the name!) as the webmail
client for a self-hosted e-mail stack. The objective was to get rid of the
dependency on PHP(-fpm), and replace all the moving parts with a single static
binary written in Go.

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

What you'd expect from a mail client: folders, message lists, reading, compose,
reply, forward, drafts, attachments, search, delete, star, move, keyboard shortcuts,
settings, and light and dark themes. Sessions, settings and caches live in Postgres
by default; an embedded SQLite backend is opt-in for single instance installs.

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

If an error exits at startup, the setting will be named. The two usual causes are
a missing `SQUARESPHERE_SESSION_ENCRYPTION_KEY` or a schema that was never migrated.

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
- **No OpenPGP and no S/MIME** — messages are rendered and sent as they arrive.
- **English only** — the interface is not translated, and there is no spell
  check.

## Docs

| Document | What it answers |
| --- | --- |
| [`docs/deployment.md`](docs/deployment.md) | Deploying it: prerequisites, database, systemd, TLS, Dovecot/Postfix, backup, upgrades. |
| [`docs/configuration.md`](docs/configuration.md) | Every key, its `SQUARESPHERE_*` override, its default. |
| [`docs/compatibility.md`](docs/compatibility.md) | What is frozen, what is deprecated, and the support envelope. |
| [`CHANGELOG.md`](CHANGELOG.md) | The complete release notes. |

## Build and test

```sh
go build ./...
go vet ./...
go test ./...
```

The integration suite runs against a real mail server and Postgres; it skips
cleanly when their credentials are absent. The unit tests need nothing but Go.
