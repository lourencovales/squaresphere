# SQLite as a second backend: a scoping study

**Status:** study (no decision recorded yet)
**Question:** should webmail support SQLite as an alternative to Postgres, so a
small deployment can run without a database service?
**Answers assumed (operator):** motivation is *better fit for small
deployments*; Postgres stays supported (dual backend).

Sources are listed at the end; everything about the codebase was read from this
repository, everything about SQLite from sqlite.org and the driver's own docs.

## TL;DR

- The idea is **sound for the stated goal**, and the codebase is a better fit
  than it looks: the realtime bus is in-process (no `LISTEN/NOTIFY`), no query
  uses `CopyFrom`/batch, and the SQL is small (~40 statements) and simple.
- The cost is **not in SQLite; it is in the seam**. Today four packages
  (`internal/store`, `internal/session`, `internal/cache`, `internal/imap`) each
  hold a `*pgxpool.Pool` directly. Consumer-side interfaces already exist
  (`SessionStore`, `RenderStore`, `MessageStore`, `IdentityStore`, …) but the
  concrete pool is threaded through `cmd/squaresphere`, so a SQLite implementation
  needs a small storage layer, not just a driver swap.
- **Recommendation:** add SQLite behind the existing consumer interfaces, keep
  pgx for Postgres, and run one **conformance test suite** against both. Do not
  build a client data layer or a second schema for the domain — the tables map
  almost 1:1.
- **Driver:** `modernc.org/sqlite` — CGO-free, so the cross-compiled static
  release keeps working with no C toolchain and no change to `CGO_ENABLED`.
  The one other CGO-free `database/sql` driver (ncruces/go-sqlite3) is a Wasm
  build with higher per-connection memory; `mattn/go-sqlite3` is out on cgo.
- **The hard limits are honest and documented:** SQLite allows one writer at a
  time per file, and it must not live on a network filesystem. For a
  single-user/family instance that is a non-issue; for a many-user instance
  Postgres remains the right default.
- **Effort:** roughly 5–7 tickets (seam + config, SQLite repos, dual migrations,
  conformance tests, ops/docs/ADR). No change to the domain model.

## What the app actually uses today

| Area | Fact | Consequence for SQLite |
| --- | --- | --- |
| Driver | `github.com/jackc/pgx/v5` + `pgxpool` | SQLite needs `database/sql`; pgx stays for Postgres |
| Tables | 11 (`users`, `sessions`, `mailbox_index`, `envelope_cache`, `rate_limit`, `user_settings`, `message_render`, `identities`, `calendar_prefs`, `schema_migrations`, + prefs) | Direct 1:1 mapping |
| Statements | ~40 across 8 non-test files (~5k LOC incl. tests) | Small enough to port by hand |
| Realtime | In-process update bus; **no `LISTEN`/`NOTIFY`** | Big win: no Postgres coupling to reproduce |
| Bulk writes | Per-row `INSERT … ON CONFLICT` inside a transaction; **no `CopyFrom`/`pgx.Batch`** | Ports cleanly; SQLite supports UPSERT + `RETURNING` |
| Migrations | Raw `.sql` embedded + a runner with `pg_advisory_xact_lock` | Needs a per-dialect lock strategy (SQLite serialises writers anyway) |
| Tests | 26 integration files isolate with `CREATE SCHEMA` + `search_path` | Postgres-only technique; SQLite needs a temp file per test |
| Types | `timestamptz`, `bytea`, `jsonb`, `inet`, `bigint`, identity PK | All have direct or near-direct mappings (below) |

Postgres-specific surface to replace (complete, from grep):

- `$n` placeholders (all queries).
- `ON CONFLICT (…) DO UPDATE SET x = EXCLUDED.x … RETURNING` — `internal/store/users.go`,
  `internal/store/ratelimit.go`, `internal/store/settings.go`, `internal/cache/envelopes.go`.
- `pgx.ErrNoRows` for not-found — `internal/session`, `internal/cache`, `internal/store`.
- `pgconn.PgError` SQLSTATE `23505` for unique violation — `internal/server/settings.go`
  (`isUniqueViolation`).
- `SELECT pg_advisory_xact_lock($1)` — `internal/store/migrate.go`.
- `timestamptz`/`bytea`/`jsonb`/`inet` column types and `now()` defaults.

Good news on the SQL itself: SQLite's UPSERT was designed to follow Postgres'
syntax (`ON CONFLICT … DO UPDATE … excluded.`), and `RETURNING` is modelled on
Postgres' too. Of the ~40 statements, the dialect delta is mostly the
placeholder marker and the four type names.

## Type mapping

| Postgres | SQLite | Notes |
| --- | --- | --- |
| `bigint GENERATED ALWAYS AS IDENTITY` | `INTEGER PRIMARY KEY` | rowid alias; use `AUTOINCREMENT` only if id reuse must be prevented |
| `text` | `TEXT` | — |
| `jsonb` (`envelope`, `uid_list`) | `TEXT` (+ JSON1 functions if needed) | the Go code marshals/unmarshals itself; do not rely on querying inside the JSON |
| `bytea` (`encrypted_password`) | `BLOB` | 1:1 |
| `timestamptz` | `INTEGER` (unix seconds) or `TEXT` | see below |
| `inet` | `TEXT` | the model already stores `netip.Addr` and round-trips text |
| `boolean` | `INTEGER` (0/1) | `_pragma=foreign_keys(1)` and scanning into `bool` work |

**Time is the one that bites.** The app compares and orders timestamps
(`sessions.expires_at`, `envelope_cache.internaldate DESC`, `rate_limit.window_start`).
Two workable options:

1. `INTEGER` unix seconds, with the modernc driver's `_time_integer_format=unix`
   + `_inttotime`, so `time.Time` scans/writes work and comparisons are integer
   comparisons. Nullable times (`internaldate`) still need the explicit
   `sql.NullTime`-style handling the code already does for pgx (`nullableTime`).
2. `TEXT` in RFC3339 UTC — sorts correctly, but every comparison is lexical and
   a non-UTC writer would break ordering. Worse for this app.

Recommend option 1 and pin it in the DSN.

## Driver choice: `modernc.org/sqlite` (CGO-free is a hard requirement)

The release workflow sets `GOOS=linux GOARCH=amd64` explicitly and installs no
C toolchain; a cgo dependency would need one and would replace the
self-contained static binary with one linked against the platform libc. Nothing
in the repo imports `"C"`. **CGO stays off**, so a cgo driver is not a candidate
however good it is. Note the constraint is currently only implicit: nothing sets
`CGO_ENABLED`, so a cgo dependency would fail late, on a machine without a
compiler. The Go SQLite options:

| Driver | CGO | `database/sql` | Assessment |
| --- | --- | --- | --- |
| **`modernc.org/sqlite`** | **no** | yes | **Chosen.** C-to-Go transpilation of SQLite (3.53.4); BSD-3-Clause |
| `github.com/ncruces/go-sqlite3` | no | yes | CGO-free alternative: SQLite built to Wasm and translated by `wasm2go`; only `x/sys` beyond the stdlib, a pure-Go VFS, and FTS5/JSON/encryption-at-rest VFS extensions. Rejected: "each database connection executes within a Wasm sandboxed environment, memory usage will be higher than alternatives" |
| `zombiezen.com/go/sqlite` | no | **no** | Wraps `modernc.org/sqlite`, but "deliberately does not provide a `database/sql` driver"; adopting it means a bespoke statement API across the storage layer |
| `mattn/go-sqlite3` | **yes** | yes | Rejected: needs a C toolchain, breaks the cross-compiled static build |

Two properties of `modernc.org/sqlite` decide the rest:

1. **Version.** It ships SQLite 3.53.4, past the `RETURNING` (3.35, 2021) and
   UPSERT (3.24, 2018) milestones, and past the **WAL-reset bug** fix (3.51.3,
   2026-03-13). Pin the driver version deliberately.
2. **Cost, stated plainly by the driver's own docs:** the transpiled core is
   `1.3×–2.0×` slower than C SQLite on CPU-bound work (indexed lookups,
   `GROUP BY`, unindexed `ORDER BY … LIMIT`); I/O-bound work is dominated by the
   OS either way. Throughput across four connections scales "at least as well as
   the C build", so the ratio holds under concurrency. For this workload
   (indexed lookups by key, small result sets) the ratio is at the low end.

Consequences the driver docs call out and we should honour:

- `database/sql` opens connections **without limit** by default; every
  connection carries its own page cache. **Bound the pool** (`SetMaxOpenConns`).
- **Make the constraint enforceable:** add `CGO_ENABLED=0` to the release and CI
  builds, so a future cgo dependency fails at build time and the static-binary
  guarantee is explicit rather than incidental.
- Connection-scoped state (PRAGMAs, `ATTACH`, temp tables) is **not reset**
  between borrowers — set PRAGMAs via the DSN, not with `Exec`.
- On Linux, prefer **OFD locks** (`MODERNC_SQLITE_OFD_LOCK=1`) so an unrelated
  `os.File.Close()` anywhere in the process cannot silently strip SQLite's
  transaction locks.
- If the DSN ever comes from config, call `StrictPragmas(true)` so a `_pragma`
  value cannot smuggle a second statement.

## Runtime configuration (proposed defaults)

```text
file:/var/lib/squaresphere/webmail.sqlite3
  ?_pragma=journal_mode(WAL)
  &_pragma=busy_timeout(5000)
  &_pragma=synchronous(NORMAL)
  &_pragma=foreign_keys(1)
  &_pragma=optimize_on_close... (see below)
  &_txlock=immediate
  &_time_integer_format=unix
  &_inttotime=1
```

- **WAL** is the key choice: "readers do not block writers and a writer does not
  block readers". A single writer still applies.
- **`_txlock=immediate`** avoids the deferred-transaction upgrade that surfaces
  as `SQLITE_BUSY` mid-transaction; write transactions lock up front.
- **`busy_timeout`** makes a contended writer wait rather than fail; 5 s is a
  reasonable ceiling for this app's short writes.
- **`synchronous=NORMAL`** is the usual WAL pairing (durable across process
  crash, small window across power loss). Trade-off is a documented choice, not
  a default to copy blindly.
- **`auto_vacuum`** must be set before the first write; `INCREMENTAL` plus a
  maintenance `PRAGMA incremental_vacuum` is friendlier than `FULL`.
- **Pool:** bound it (e.g. `SetMaxOpenConns(8)`, `SetMaxIdleConns(8)`). The
  driver docs warn that an unbounded pool with a slow periodic query "piles up
  without bound". If write contention shows up, consider a **read pool** and a
  **single-writer connection** (`SetMaxOpenConns(1)` on a separate `*sql.DB`).

## Architecture: how to support both without duplicating the app

The repo already has the right *shape* at the consumer end — the server depends
on narrow interfaces, not on `*store.Store` — but the concrete pgx pool is
constructed in `cmd/squaresphere/main.go` and handed to `store`, `session`,
`cache`, and `imap`. Three ways to add SQLite:

**Option A — two implementations behind the existing interfaces.**
Each repository gets a SQLite counterpart (`internal/store/sqlite`,
`internal/cache/sqlite`, …). Postgres keeps pgx; SQLite uses `database/sql`.
*Pros:* no dialect rewriting, each side idiomatic, pgx performance intact.
*Cons:* two copies of ~40 statements, and they can drift.

**Option B — one SQL source on `database/sql`, dialect shim.**
Write SQL once with `?` placeholders and neutral types; a tiny translator turns
`?` into `$n` for Postgres (`pgx/v5/stdlib` provides a `database/sql` driver).
*Pros:* one statement to change; conformance is automatic.
*Cons:* abandons pgx-native behaviour (`pgtype`, `CopyFrom`, error types), adds
a rewriter that must not touch string literals, and both backends become
"lowest common denominator".

**Option C — A, but with a shared conformance suite.**
Same as A, plus one table-driven test suite (migrate, CRUD, the sync ladder, the
rate limiter, session lifecycle) run against both drivers, so drift fails CI.
*Pros:* keeps both sides idiomatic *and* prevents divergence.
*Cons:* the suite is the work, and Postgres-only features must be explicitly
skipped or emulated.

**Recommendation: Option C.** The SQL is small and the domain behaviour — not
the SQL text — is what must not drift. A conformance suite is the cheapest
insurance and is also useful documentation of the storage contract. Reach for
Option B only if the duplicated SQL grows enough to hurt.

Whichever is chosen, the selection belongs in config (`[postgres]` vs a new
`[sqlite]` block, or a single `storage.driver`), with Postgres the default so
existing deployments are untouched.

## Migrations

Two viable shapes:

1. **One dialect-neutral migration set** written to the SQLite/Postgres common
   subset (`CREATE TABLE` with `TEXT`/`INTEGER`/`BLOB`, no `jsonb`, no `inet`,
   no `now()` default) plus a small per-dialect preamble. Cheapest, but choices
   are constrained by both engines forever.
2. **Two sets** (`migrations/postgres/`, `migrations/sqlite/`), versioned in
   lockstep, sharing a runner. More files, no shared-subset tax; the runner's
   version table already exists.

Recommend **2**, with a test that asserts both sets reach the same schema version
and the same column set. The `pg_advisory_xact_lock` in the runner becomes a
no-op for SQLite (SQLite serialises writers) or an application-level lock file.

Data migration **out of** SQLite — a small install graduating to Postgres when it
outgrows the embedded backend — is a separate deliverable (v0.8). Moving the
tother way, into SQLite, is not supported: Postgres is the scale answer, so an
existing Postgres deployment does not move.

## Tests

- Unit tests already use fakes at the interfaces, so they carry over.
- Integration tests are Postgres-bound in two ways: `CREATE SCHEMA` isolation and
  `pgx`-typed fixtures. SQLite needs **a temp DB file per test** (or `:memory:`
  with `cache=shared`), plus a per-dialect `newTestStore(t)`.
- The **conformance suite** (Option C) is the real deliverable: one corpus of
  behaviour tests, two drivers. Keep dialect-specific tests (e.g. unique-violation
  mapping) beside each implementation.
- Note the file-per-test cost: creating/removing a SQLite file per test is cheap
  but not free; `:memory:` is faster where a test needs no file semantics.

## Performance and scale: where SQLite stops being right

SQLite's own guidance: for "device-local storage with low writer concurrency and
less than a terabyte of content, SQLite is almost always a better solution";
choose a client/server engine when "many threads and/or processes need to write
the database at the same instant", the data is on another machine, or the site
"requires multiple servers". It also states the ceiling plainly: "SQLite
supports an unlimited number of simultaneous readers, but it will only allow one
writer at any instant."

Map that onto this app's write paths:

| Write path | Frequency | Shape | SQLite fit |
| --- | --- | --- | --- |
| `sessions.Touch` | once per authenticated request | one-row UPDATE | fine at small scale; this is the hot one |
| envelope cache upserts | during sync, batched in a txn | hundreds–thousands of rows | fine, but a long txn blocks other writers |
| `rate_limit` counter | per failed login | UPSERT + RETURNING | fine |
| settings/identities/prefs | rare | small writes | fine |
| render cache | on first render | one row | fine |

**Sizing conclusion.** A single-user or family instance spends most of its time
reading; the write rate is dominated by `sessions.Touch`, which is one indexed
UPDATE of a few hundred bytes. SQLite in WAL mode handles that with the write
transaction lasting well under a millisecond, and "writers queue up" is exactly
the behaviour a small deployment wants. The sharp edge is a **cold sync**: a
large batched upsert transaction holds the single write lock and will make a
concurrent `Touch` wait up to `busy_timeout`. Mitigations: cap the batch size,
keep the transaction short, and let the IMAP sync write in chunks. If a deployment
runs into this, it is also the point where Postgres is the better answer — which
is why dual support (not replacement) is the right call.

Two more hard constraints to write into the docs:

- **Local disk only.** WAL "does not work over a network filesystem"; SQLite's
  own checklist warns that network-filesystem locking bugs can corrupt a
  database. Put the file on local storage and say so.
- **One host, one file.** The app is already single-process (in-process realtime
  bus, per-process IDLE watchers), so SQLite does not remove a scaling option
  the architecture was using — but it does formalise "do not run two instances
  against one file".

## Operations

- **Backup:** `VACUUM INTO 'backup.sqlite3'` (online, consistent) or the driver's
  backup API; a plain `cp` is *not* safe while the app runs. `VACUUM INTO` also
  compacts.
- **Files that travel together:** the `-wal` and `-shm` files are part of the
  database state; copying the `.sqlite3` alone can lose committed transactions.
- **Maintenance:** `PRAGMA optimize` on shutdown (and/or periodically),
  `ANALYZE` after big syncs, `PRAGMA integrity_check` in the operator guide.
- **Permissions:** the file holds the AES-GCM-encrypted password vault; `0600`
  and a dedicated directory, like the Postgres credentials today.
- **Upgrades:** pin the driver (and therefore the SQLite version); the WAL-reset
  bug class is a reminder that "recent" matters.

## Upside beyond parity

- **FTS5** ships with the driver (its shadow tables are referenced in the driver
  docs) and could replace the current `LIKE`-over-cached-envelope search with a
  proper index. Nice-to-have; not required for parity.
- **`RETURNING` and UPSERT** mean the existing query shapes port almost verbatim.
- **Zero-config install:** `webmail` plus a file, alongside the existing
  postfix/dovecot — no role, password, `search_path`, or service lifecycle.

## Effort and a possible ticket shape

| Ticket | Scope |
| --- | --- |
| 1 | Storage seam + config selection; keep pgx for Postgres. ADR. |
| 2 | SQLite `store`/`session`/`cache` repositories (the ~40 statements). |
| 3 | Dual migrations (two sets) + runner lock strategy + schema-equality test. |
| 4 | Conformance suite run against both drivers; per-dialect test hooks. |
| 5 | Ops: backup/restore, `PRAGMA optimize`, integrity check, docs, deploy guide. |
| 6 | (Optional) `sync-collection`-free but FTS5 search, gap analysis, benchmarks. |

No domain-model change; no change to the IMAP/SMTP/CalDAV clients.

## Risks

| Risk | Mitigation |
| --- | --- |
| Two dialects drift | Shared conformance suite (Option C); schema-equality test |
| `SQLITE_BUSY` under write contention | `busy_timeout`, `_txlock=immediate`, short transactions, bounded pool |
| Time/DST bugs from the type change | Pin `_time_integer_format=unix`; conformance tests around `expires_at`/`internaldate` ordering |
| Driver version lag | Pin and track; the WAL-reset bug shows why |
| Network filesystem misuse | Document "local disk only"; refuse obvious cases if detectable |
| A Postgres user accidentally switches backends | Postgres remains the default; the backend is explicit config |
| Effort creep into a client data layer | Out of scope: this study is server-side storage only |

## Decisions to make

1. **Option A vs C** (two implementations with a conformance suite is the
   recommendation). Option B only if SQL duplication becomes painful.
2. **One migration set in the common subset vs two** (recommend two).
3. **Config shape:** a `storage.driver` switch, or sibling `[postgres]`/`[sqlite]`
   blocks with a required choice.
4. **Small-deployment default:** keep Postgres the default (recommended, so
   existing deployments are untouched), or make SQLite the default for new
   installs.
5. **Data migration tool** from SQLite → Postgres (the graduating direction):
   build it (v0.8); migration *into* SQLite is out of scope.

## Sources

- SQLite, *Appropriate Uses For SQLite* — `https://www.sqlite.org/whentouse.html`
  (works-well list; "one writer at any instant"; client/server checklist;
  network-filesystem warning; 100K hits/day rule of thumb).
- SQLite, *Write-Ahead Logging* — `https://www.sqlite.org/wal.html`
  (readers/writers concurrency; WAL does not work over a network filesystem;
  checkpointing; `SQLITE_BUSY` cases; the WAL-reset bug and the 3.51.3 fix).
- SQLite, *UPSERT* — `https://www.sqlite.org/lang_upsert.html` (modelled on
  Postgres; `excluded.`; added 3.24.0, generalised 3.35.0).
- SQLite, *RETURNING* — `https://www.sqlite.org/lang_returning.html` (modelled
  on Postgres; added 3.35.0).
- `modernc.org/sqlite` — `https://pkg.go.dev/modernc.org/sqlite` (CGo-free port;
  SQLite 3.53.4; UPSERT/RETURNING support; `1.3×–2.0×` vs C on CPU-bound work;
  bound the pool; connection-scoped state; OFD locking; `_pragma`/`_txlock`/
  `_time_integer_format`/`_inttime` DSN parameters; `StrictPragmas`/`_defensive`;
  `VACUUM INTO`/backup API; FTS5 shadow tables).
- `github.com/ncruces/go-sqlite3` — `https://pkg.go.dev/github.com/ncruces/go-sqlite3`
  (the other CGO-free driver: Wasm build + `wasm2go`; `database/sql` driver;
  pure-Go VFS; "memory usage will be higher than alternatives").
- `zombiezen.com/go/sqlite` — `https://pkg.go.dev/zombiezen.com/go/sqlite`
  (CGO-free, built on `modernc.org/sqlite`, but no `database/sql` driver).
- In-repo: `docs/adr/0002-envelope-cache-in-postgres.md`,
  `docs/research/05-postfix-dovecot-postgres-integration.md` (Postgres "remains
  as-is" is the current integration contract — this study proposes amending it
  with an optional embedded backend, not removing it).
