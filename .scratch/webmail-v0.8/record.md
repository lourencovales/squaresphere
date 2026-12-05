# webmail-v0.8

Closed 2026-10-12: the feasible deferred items from v0.5–v0.7 were built, and the unbuildable ones were
reclassified as inherent limitations so the deferred lists stop reading as a backlog.
Full ticket bodies are in git history under `.scratch/webmail-v0.8/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-12 — The migration tool runs SQLite → Postgres only: starting embedded and graduating to Postgres is
  the supported direction, and going the other way is not.
- 2026-10-12 — Multi-writer scale-out, calendar sharing/ACLs and S/MIME-signed invitations are reclassified as
  inherent limitations with recorded reasons rather than work that is queued.
- 2026-10-12 — Already-delivered items (the `DTSTAMP` tie-break, background alarms, month/week/day views,
  invitations, series-field preservation) are struck from the stale lists rather than reclassified.
- 2026-10-12 — SQLite OFD locking is enabled in code, and FTS5-backed search replaces the `LIKE` scan with
  benchmarks behind it.

## Superseded

The `deferred` status of the items this phase built, and the reading of everything else on those lists as
scheduled work.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.8/`.

### 01-ofd-locking-in-code

**Status:** resolved · **Type:** task — Enabled SQLite OFD locking in code.

### 02-sqlite-to-postgres-migration

**Status:** resolved · **Type:** task — Shipped: SQLite → Postgres data-migration tool.

### 03-fts5-search

**Status:** resolved · **Type:** task — Shipped: FTS5-backed search and benchmarks.

### 04-cancel-retry

**Status:** resolved · **Type:** task — Shipped: re-derivable removed-attendee CANCEL.

### 05-calendar-hour-grid

**Status:** resolved · **Type:** task — Shipped: calendar hour grid with drag-to-move and drag-to-resize.

### 06-docs-sweep-release

**Status:** resolved · **Type:** task — Shipped: deferred-list reconciliation, docs sweep, and release.
