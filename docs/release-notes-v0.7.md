# Webmail v0.7 release notes

Seventh tagged release: an **embedded SQLite storage backend** alongside
Postgres, so a single-user or family install can run one binary and one file
without a database service. Postgres remains the **default** and is unchanged;
SQLite is opt-in through config. The CGO-free build is now an enforced property
rather than an accident. For a Postgres deployment there is **no schema change
and no configuration change**.

Deployment is documented in [`docs/deployment.md`](deployment.md); the plan of
record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.6 baseline is
[`docs/release-notes-v0.6.md`](release-notes-v0.6.md). The dual-backend decision
is [ADR-0015](adr/0015-sqlite-storage-backend.md); the scoping study is
[`docs/research/sqlite-backend-study.md`](research/sqlite-backend-study.md).

## What shipped

### CGO-free is enforced at build time

- The CI `build` steps and the whole release job run with `CGO_ENABLED=0`, and
  `scripts/ci.sh` builds and vets with it. A future cgo dependency now fails the
  **build** on any machine, instead of failing late on a box without a C
  toolchain and silently replacing the self-contained binary.
- This is a **build** guarantee, not a whole-job environment: the race detector
  still needs cgo, so the `-race` test step is unchanged.

### A storage seam

- **`internal/storage`** holds the `Backend` — interface-typed seams (users,
  failures, sessions, settings, calendar prefs, identities, mailbox index,
  envelope cache, render cache) plus `Maintain`/`Migrate`/`Close` — and `Open`,
  which selects the driver at startup. `cmd/webmail` no longer names a Postgres
  type for wiring.
- Postgres remains the **default and only previously-available** driver. The
  config gains a `storage.driver` key (`postgres` | `sqlite`) and a `[sqlite]`
  block (`path`), documented in `config.example.toml` and
  `docs/configuration.md`. Postgres keeps pgx; no query became an interface.

### A SQLite backend

- Repositories for users, sessions (and the vault key rotation), rate limiting,
  settings, calendar prefs, identities, the mailbox index, the envelope cache,
  the render cache, and search, using `database/sql` and the CGO-free
  `modernc.org/sqlite`.
- The driver opens with **WAL**, `busy_timeout(5000)`, `foreign_keys(1)`,
  `_txlock=immediate`, unix-second timestamps, `StrictPragmas(true)`, and a
  bounded pool (8/8); connection-scoped state is set through the DSN, never
  `Exec`.
- `cmd/migrate` and `cmd/webmail-rotate-key` route through the seam, so both
  work against **either** backend (a session sealed under key A is readable
  under key B after a SQLite rotation).

### Dual migrations

- `migrations/postgres/` is byte-identical to before; `migrations/sqlite/`
  mirrors it in lockstep. The runner is dialect-aware (`pg_advisory_xact_lock`
  for Postgres, a no-op for SQLite, which serialises writers) over the shared
  `schema_migrations` table.
- `modernc.org/sqlite v1.60.1` is the first dependency in the repo's cgo-free
  build.

### A cross-driver conformance suite

- One behaviour contract, **20 cases**, run against both drivers, plus
  schema-drift checks that cover nullability and every `ON DELETE` (beyond the
  tables, primary keys, and indexes the migration-level test already compared).
  The SQLite half is hermetic (a temp file), so CI runs it; the Postgres half
  stays the pre-release gate alongside `tests/integration`.

## Health and verification

- `gofmt -l .` clean; `CGO_ENABLED=0 go build ./...` and `go vet ./...` pass;
  `go test ./...` (unit + `tests/integration`) green; `./scripts/ci.sh` prints
  `CI OK`.
- Conformance: **20/20 cases on Postgres and 20/20 on SQLite**.
- End to end: the app ran with `storage.driver = "sqlite"` on a fresh file, and
  the browser smoke harness scored **18 PASS / 1 SKIP** (the skip is the known
  opaque-origin frame case).
- Each ticket was independently reviewed; the blocking findings raised were
  fixed and re-verified.

## Known limitations

- **SQLite allows one writer at a time.** A cold sync's batched write holds the
  write lock and can make a concurrent session `Touch` wait up to the busy
  timeout (5 s). It is non-fatal (the write waits, then proceeds) and the sharp
  edge is a large cold sync; this is the point at which Postgres is the better
  answer.
- **SQLite must live on local disk.** WAL does not work over a network
  filesystem, and SQLite's own checklist warns that network-filesystem locking
  can corrupt a database. It also means **one instance per database file** —
  there is no horizontal scale-out.
- **No migration tool, in either direction.** SQLite is for new, small installs;
  an existing Postgres deployment is not moved to SQLite, and a SQLite install is
  not moved to Postgres.
- **SQLite search folds case ASCII-only** (`lower()`), so a non-ASCII
  case-insensitive subject/from/to match can hit on Postgres but miss on SQLite.
  The conformance suite asserts only ASCII folding for this reason.
- **Unix-second timestamps** can flip an `expires_at` comparison inside the
  final second of a TTL. This is irrelevant at the multi-hour session TTLs, and
  the conformance suite asserts expiry at whole-minute granularity.
- Unchanged from v0.6: offline is read-only and page-shaped; background
  reminders are best-effort; a whole-event calendar edit resets the per-attendee
  reply ledger; invitations are unsigned (no S/MIME); calendar `CANCEL` is
  remove-only; no hour grid/drag-resize; no calendar sharing/ACLs. See
  [`docs/release-notes-v0.6.md`](release-notes-v0.6.md).

## Upgrade notes

### Migrations

None for Postgres. The Postgres migration files moved into `migrations/postgres/`
**without changing a byte**, reach the same schema version, and apply
byte-identically. The new `migrations/sqlite/` set is used only when
`storage.driver = "sqlite"`.

### Configuration

None required for Postgres. An existing `config.toml` with no `[storage]`
section still starts on Postgres, because `storage.driver` defaults to
`postgres`. Adopting SQLite is a **fresh-install** path: set
`storage.driver = "sqlite"` and `sqlite.path`, and the schema is created on
first start. See the runbook in [`docs/deployment.md`](deployment.md).

### Rollback

Reverting the release commits restores v0.6 behaviour. A Postgres deployment
rolls back with no data change, since the schema and config are unchanged. A
**SQLite** deployment that rolls back would need its data moved to Postgres by
hand — there is no migration tool in either direction.
