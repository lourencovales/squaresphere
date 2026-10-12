# webmail v0.7 — SQLite backend (dual storage)

**Status:** open
**Plan of record:** `docs/blueprint.json` (a `v0.7-*` phase is added when the
work lands)
**Study:** [`docs/research/sqlite-backend-study.md`](../../docs/research/sqlite-backend-study.md)

## Why

The app targets a postfix + dovecot + postgres stack, so every deployment must
run a Postgres service even when the instance is one person. A single-user or
family install would rather have one binary and one file. This effort adds an
embedded SQLite backend for those installs **without removing Postgres** for
everyone else.

The study's findings drive the shape: the data layer is small (~40 statements,
11 tables, 4 packages), the realtime bus is in-process (no `LISTEN/NOTIFY`), and
there is no `CopyFrom`/batch — so the cost is the **storage seam**, not SQLite.

## Decisions

1. **CGO-free is a hard requirement.** The release binary must stay
   self-contained and buildable without a C toolchain, so the driver is
   [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) (a C-to-Go
   port). `mattn/go-sqlite3` (cgo) is excluded; `ncruces/go-sqlite3` is the only
   other CGO-free option and was rejected on per-connection memory (Wasm).
2. **Dual backend, not replacement.** Postgres stays the default so existing
   deployments are untouched; SQLite is opt-in through config. The two backends
   are held to one behaviour contract by a shared conformance suite.
3. **Two implementations behind the existing consumer interfaces.** The server
   already depends on narrow interfaces (`SessionStore`, `RenderStore`,
   `MessageStore`, `IdentityStore`, `SearchStore`, …); each repository gets a
   SQLite counterpart rather than a single dialect-rewriting layer. Postgres
   keeps pgx.
4. **SQLite is for small, single-instance, local-disk installs.** SQLite allows
   one writer at a time and must not sit on a network filesystem; the app is
   already single-process, so this does not remove a capability the architecture
   used. A cold sync holding the write lock is the known sharp edge.
5. **The constraint is enforced at build time.** `CGO_ENABLED=0` is pinned for
   the build and release steps (`gofmt`/`vet` too). The race detector needs cgo,
   so the constraint is a **build** guarantee, not a whole-job env.

## Non-goals

- Client-side changes: this is server-side storage only (the offline/PWA work is
  separate and already shipped).
- Replacing pgx with `database/sql` for Postgres, or homogenising the SQL into
  one dialect.
- Sharding per user (`<user>.sqlite3`); one database file per instance.
- A Postgres → SQLite data-migration tool. Optional and separately scoped; the
  honest default is "SQLite is for new installs".
- The study's optional extras — FTS5-backed search replacing the `LIKE` scan,
  and a benchmark/tuning pass — are **not** in v0.7. Parity first; the search
  index would be its own effort.

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Enforce the CGO-free build (CI, release, `scripts/ci.sh`) |
| `02` | Storage seam, config selection, and ADR-0015 |
| `03` | SQLite repositories (`store`, `session`, `cache`) |
| `04` | Dual migration sets and the runner lock strategy |
| `05` | Cross-driver conformance suite |
| `06` | Ops (backup/maintenance), docs, and release closeout |
