# SQLite is a second storage backend, selected at startup

**Status:** accepted (v0.7)

## Context

The app targets a postfix + dovecot + postgres stack, so every deployment must
run a Postgres service even for a single user. A single-user or family install
would rather have one binary and one file. [`docs/research/sqlite-backend-study.md`](../research/sqlite-backend-study.md)
scoped the change and found the cost is the **storage seam**, not SQLite: the
data layer is small (~40 statements, 11 tables, four packages), the realtime bus
is in-process (no `LISTEN`/`NOTIFY`), and no query uses `CopyFrom`/batch. Before
this ticket `cmd/squaresphere` opened one `*pgxpool.Pool` and threaded it into
`store`, `session`, `cache`, and `imap`, so no second backend could exist.

## Decision

Storage is **one seam with two implementations behind the existing consumer
interfaces**, and Postgres remains the default.

1. **The driver is chosen at startup.** [`internal/storage`](../../internal/storage)
   owns a `Backend` holding interface-typed seams (users, failures, sessions,
   settings, calendar prefs, identities, index, envelopes, render) plus
   `Maintain(ctx)` and `Close()`. `storage.Open(ctx, cfg)` selects the driver;
   `cmd/squaresphere` is the only place that names it. Consumers keep their narrow
   interfaces — no query became an interface, and Postgres keeps pgx.
2. **Postgres is the default.** The config's `storage.driver` defaults to
   `postgres`, so an existing deployment is untouched. `sqlite` is a recognised
   value selecting the embedded backend (implemented in v0.7 ticket 03); the
   config is validated so the shape is fixed.
3. **The driver is CGO-free: `modernc.org/sqlite`.** The release workflow
   cross-compiles with no C toolchain and nothing in the repo imports `"C"`, so
   `mattn/go-sqlite3` is excluded and the build pins `CGO_ENABLED=0`. The
   transpiled core is 1.3×–2.0× slower than C SQLite on CPU-bound work; this
   workload is indexed lookups and small result sets, at the low end of that
   ratio. (`ncruces/go-sqlite3` is the other CGO-free option; it was rejected on
   per-connection Wasm memory.)
4. **SQLite is for small, single-instance, local-disk installs.** SQLite allows
   one writer at a time and its WAL mode must not sit on a network filesystem.
   The app is already single-process (in-process realtime bus, per-process IDLE
   watchers), so this removes no capability the architecture used — but it does
   formalise "do not run two instances against one file". A cold sync holding
   the write lock is the known sharp edge, and the point at which Postgres is
   the better answer.
5. **Cache repository interfaces are declared at the consumer.** The two
   cached stores took the concrete `*cache.IndexRepository`/`*cache.EnvelopeRepository`;
   `internal/cache` now declares `IndexStore` and `EnvelopeStore` — the methods
   the server actually calls — and the constructors accept them, so a second
   backend can satisfy them without the server naming a dialect.

## Consequences

- Config gains `[storage]` (`driver`) and `[sqlite]` (`path`), with
  `WEBMAIL_STORAGE_DRIVER` and `WEBMAIL_SQLITE_PATH`, documented in
  `config.example.toml` and `docs/configuration.md`. Choosing `sqlite` without a
  `path`, or `postgres` without a DSN, fails validation with a message naming
  the setting.
- A Postgres deployment's behaviour is unchanged: same pool, same repositories,
  same maintenance sweep (now `Backend.Maintain`), same SQL and schema.
- The seam is deliberately thin. It does not homogenise the SQL into one
  dialect, convert Postgres to `database/sql`, or abstract individual queries;
  each backend's repositories stay idiomatic, and a shared conformance suite
  (ticket 05) is the guard against drift.
- SQLite's data lives in one file per instance; sharding per user and migration
  **into** SQLite are out of scope — the supported direction is SQLite →
  Postgres, and the honest default is "SQLite is for new, small installs".
- **Two parity differences are documented, not fixed.** SQLite search (v0.8)
  is backed by an FTS5 **trigram** index, which folds case across Unicode for
  terms of three or more runes, so a non-ASCII case-insensitive subject/from/to
  match at that length now hits on SQLite too; only the **sub-three-rune** `LIKE`
  fallback uses `lower()`, which folds **ASCII only**, so a shorter non-ASCII
  case-insensitive match can still hit on Postgres but miss on SQLite. And
  SQLite stores timestamps as unix **seconds**, so its truncation can flip an
  `expires_at` comparison inside the final second of a TTL (irrelevant at
  multi-hour TTLs). Both are outside the shared contract: the conformance suite
  asserts only ASCII case folding and checks expiry at whole-minute granularity,
  so neither is a silent divergence.
