# The server applies its pending database migrations at startup

**Status:** accepted (v2.0).

## Context

Deployment was nominally single-binary but practically not: applying the
database schema was a separate step run by a separate binary (`cmd/migrate`,
`webmail-migrate`), with `squaresphere-migrate-store` and `squaresphere-rotate-key`
beside it. The migration sets are embedded in each binary, so a release meant
moving several files that had to be built together — and a stale
`webmail-migrate` on the host reports "up to date" while the new `webmail`
binary knows a column the database does not have. That exact failure shipped to
production on 2026-12-09: a deploy whose `ExecStartPre` ran an older migrate
binary left the new server answering settings saves with
`column "theme" of relation "user_settings" does not exist`.

`docs/deployment.md`'s stance ("the server does not run migrations itself") is
what created the trap: it forced the schema step onto a second artefact that
must be kept in lockstep by hand. SQLite already applied its schema at startup;
Postgres was the outlier.

## Decision

The server applies its pending Postgres migrations itself at startup, through
the same runner `cmd/migrate` uses (ADR-0033). The runner is idempotent and
takes the `pg_advisory_xact_lock` inside its own migration transaction, so a
starting server and an explicit `webmail-migrate` run serialize rather than
race.

A configuration knob opts out: `storage.auto_migrate` (default `true`, env
`WEBMAIL_AUTO_MIGRATE`), for operators who keep the DDL step an explicit,
journaled `webmail-migrate` run. The knob governs the Postgres auto-apply;
SQLite's schema application stays part of opening the database file, because an
embedded database without its schema is not a database.

## Consequences

- A deployment is one binary again: copy `webmail`, restart. The
  stale-migrate failure mode disappears from the required path — the schema a
  server talks to is migrated by that very server before it answers a request.
- The schema-too-new refusal (an older binary against a newer database) still
  refuses at startup with `ErrSchemaTooNew`, unchanged in substance; now it can
  arrive from Postgres startup as well as SQLite.
- `webmail-migrate` remains, off the required path: the opt-out's manual step,
  an explicit journaled run, and the SQLite→Postgres graduation flow. Its
  staleness relative to the server binary can no longer break a deploy,
  because the server no longer depends on it.
- The server's database user now needs DDL rights on the schema (to `ALTER`
  and `CREATE`), not just DML. Operators who separate those roles use the
  opt-out and keep the explicit run under the privileged account.
- First start against an empty database creates the full schema; the startup
  log is where a failed migration now surfaces, before the listener opens.
