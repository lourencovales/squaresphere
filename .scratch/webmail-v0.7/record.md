# webmail-v0.7

Closed 2026-10-12: an embedded SQLite backend was added beside Postgres, behind the existing consumer
interfaces and held to one behaviour contract by a cross-driver conformance suite.
Full ticket bodies are in git history under `.scratch/webmail-v0.7/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-12 — CGO-free is a hard requirement, so the driver is `modernc.org/sqlite`; `mattn/go-sqlite3` is
  excluded and `ncruces/go-sqlite3` rejected on per-connection memory.
- 2026-10-12 — Dual backend, not replacement: Postgres stays the default so existing deployments are
  untouched, and SQLite is opt-in through config.
- 2026-10-12 — Each repository gets a SQLite counterpart behind the existing narrow interfaces rather than one
  dialect-rewriting layer.
- 2026-10-12 — SQLite is documented for small, single-instance, local-disk installs only: one writer at a time,
  never on a network filesystem.
- 2026-10-12 — `CGO_ENABLED=0` is pinned for the build and release steps; the race detector needs cgo, so this
  is a build guarantee rather than a whole-job environment.
- 2026-10-12 — A Postgres→SQLite migration tool, FTS5 search and a tuning pass are not in the phase: parity
  first.

## Superseded

The single-backend assumption ADR-0002 recorded; ADR-0015 replaces it with a dual-backend seam.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.7/`.

### 01-cgo-free-build

**Status:** resolved · **Type:** task — Shipped: enforce the CGO-free build.

### 02-storage-seam-and-config

**Status:** resolved · **Type:** task — Shipped: storage seam, config selection, and ADR-0015.

### 03-sqlite-repositories

**Status:** resolved · **Type:** task — Shipped: SQLite repositories.

### 04-dual-migrations

**Status:** resolved · **Type:** task — Shipped: dual migrations.

### 05-conformance-suite

**Status:** resolved · **Type:** task — Shipped: cross-driver conformance suite.

### 06-ops-docs-release

**Status:** resolved · **Type:** task — Shipped: ops, docs, release.
