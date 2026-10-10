# Dev environment

How the webmail is exercised against real services during development: the
provided IMAP/SMTP server and a local Postgres cluster. No Docker is involved
anywhere in the build or the tests.

## Shared credentials file

Secrets live **outside the repository** in `/home/claude/webmail-dev/dev.env`
(`chmod 600`). It is referenced by path only — its values are never copied into
a committed file, printed, or logged. The integration probe reads it directly
and only reports non-secret connection coordinates.

Source it in a shell with:

```sh
set -a; . /home/claude/webmail-dev/dev.env; set +a
```

The file exports `WEBMAIL_IMAP_*`, `WEBMAIL_SMTP_*`, `WEBMAIL_TEST1_*`,
`WEBMAIL_TEST2_*`, `WEBMAIL_TEST3_*`, and `WEBMAIL_POSTGRES_DSN`. These names
match the `WEBMAIL_*` overrides understood by `internal/config` (see
`docs/configuration.md`).

## Mail server

The user provides a live postfix + dovecot server; it replaces the earlier
docker-compose dev stack.

| Service | Endpoint | Notes |
| --- | --- | --- |
| IMAP | `mail.assilvestrar.club:993` | Implicit TLS. Port 143 is closed. |
| SMTP submission | `mail.assilvestrar.club:587` | STARTTLS. Ports 465/25 are also open. |

SMTP authentication uses the same credentials as IMAP.

### Test accounts

Three accounts are provisioned: `test1@assilvestrar.club`,
`test2@assilvestrar.club`, and `test3@assilvestrar.club`. The passwords are in
`/home/claude/webmail-dev/dev.env`.

Use **one account per parallel test lane** so IDLE/EXPUNGE traffic in one lane
does not disturb another. `INBOX` is empty on all three: tests must `APPEND`
their own corpus. The special-use mailboxes `\Sent`, `\Drafts`, `\Trash`, and
`\Junk` already exist.

### Recorded capabilities

Post-login `CAPABILITY` for the account (captured by the probe below):

```text
IMAP4rev1 SASL-IR LOGIN-REFERRALS ID ENABLE IDLE SORT SORT=DISPLAY
THREAD=REFERENCES THREAD=REFS THREAD=ORDEREDSUBJECT MULTIAPPEND URL-PARTIAL
CATENATE UNSELECT CHILDREN NAMESPACE UIDPLUS LIST-EXTENDED I18NLEVEL=1
CONDSTORE QRESYNC ESEARCH ESORT SEARCHRES WITHIN CONTEXT=SEARCH LIST-STATUS
BINARY MOVE REPLACE SNIPPET=FUZZY PREVIEW=FUZZY PREVIEW SPECIAL-USE STATUS=SIZE
SAVEDATE COMPRESS=DEFLATE INPROGRESS NOTIFY LITERAL+
```

- **Present** (the extensions the design depends on): IDLE, CONDSTORE, QRESYNC,
  SORT, ESEARCH, UIDPLUS, MOVE, SPECIAL-USE, NAMESPACE, NOTIFY.
- **Absent: `QUOTA`.** The server does not offer quota. Ticket 36 must exercise
  the graceful-unavailable path, not a live quota.

### ManageSieve (unverified)

The reference server's ManageSieve listener (4190) is **unverified**: the probe
above does not test it, and no Pigeonhole/LMTP delivery is confirmed. The
filter-editor integration test (`tests/integration/managesieve_test.go`) reads
`WEBMAIL_MANAGESIEVE_HOST` / `WEBMAIL_MANAGESIEVE_PORT` (defaulting to
`localhost:4190`) and skips when the port does not answer, so its absence does
not fail the suite. Point those variables at a real ManageSieve endpoint to
exercise it.

Note that pre-login `CAPABILITY` advertises only a small subset
(`IMAP4rev1 LOGIN-REFERRALS ID ENABLE IDLE SASL-IR LITERAL+ AUTH=PLAIN
AUTH=LOGIN`); the full set appears only after authentication, so the probe logs
in first. Likewise, SMTP only advertises `AUTH PLAIN LOGIN` after STARTTLS.

## Postgres

A local cluster (no root) backs the webmail app DB. It is reversible: stop it
when not needed, start it when running integration tests.

| Setting | Value |
| --- | --- |
| Data directory | `/home/claude/webmail-pg/data` |
| Log file | `/home/claude/webmail-pg/postgres.log` |
| Listen | `127.0.0.1:55432` |
| Database | `webmail` |
| DSN | in `/home/claude/webmail-dev/dev.env` as `WEBMAIL_POSTGRES_DSN` |

Control the cluster with `pg_ctl` (the DSN already points at this port; the
socket directory is `/tmp`):

```sh
pg_ctl -D /home/claude/webmail-pg/data -l /home/claude/webmail-pg/postgres.log -o "-p 55432 -k /tmp" start
pg_ctl -D /home/claude/webmail-pg/data -o "-p 55432 -k /tmp" status
pg_ctl -D /home/claude/webmail-pg/data -o "-p 55432 -k /tmp" stop
```

## Running the capability probe

`tests/integration/dev_env_test.go` connects over IMAP 993 and SMTP 587,
authenticates **each of the three test accounts**, prints the IMAP `CAPABILITY`
set and the SMTP ESMTP features, and pings Postgres. It loads
`/home/claude/webmail-dev/dev.env` itself and skips when that file is absent,
so a plain `go test ./...` stays green on a machine without the dev services.

```sh
go test ./tests/integration/ -run TestDevEnvironment -v
```

Expected output includes `IMAP capabilities (post-login): ...`, the `SMTP EHLO
features ...` lines, `SMTP authenticated as test1@assilvestrar.club: 235 ...`,
and `Postgres reachable at 127.0.0.1:55432, database "webmail"`.
