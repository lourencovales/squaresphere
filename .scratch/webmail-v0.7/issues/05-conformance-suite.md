# 05: Cross-driver conformance suite

**Type:** task
**Blocked by:** 03, 04
**Status:** open

One behaviour contract, two drivers. This is what keeps the backends from
drifting, so it is the centrepiece of the dual-backend decision.

## Work

- A table-driven suite of cross-cutting behaviours, run against a Postgres store
  and a SQLite store: user upsert, session create/touch/expire/delete, the sync
  validation ladder (mailbox index + envelope upsert idempotence and ordering),
  rate-limit windows, settings/identity round-trips, render-cache reads, search.
- **Schema drift beyond tables and primary keys:** ticket 04's migration-level
  equality test compares tables, primary keys, and indexes (defaults differ by
  design, so they are excluded). Cover the rest here — **nullability** and every
  `ON DELETE CASCADE` — so a missing cascade on any table but `sessions` cannot
  pass unnoticed.
- Per-dialect test hooks: Postgres keeps `CREATE SCHEMA` + `search_path
  isolation`; SQLite uses a **temp file per test** (or `:memory:` where file
  semantics are not under test).
- Explicitly skip or emulate Postgres-only behaviour rather than silently
  omitting it, and say which in the test name or a comment.
- Wire the suite so CI runs it for both drivers (CI cannot reach a Postgres
  server today — the SQLite half must run hermetically; the Postgres half stays
  the pre-release gate, as `tests/integration` already is).

## Acceptance criteria

- The suite runs green for both drivers on the dev stack.
- A deliberate divergence in either implementation fails the suite.
- The SQLite half needs no external service, so CI can run it.

## Verification

- The suite itself is the evidence; an independent `reviewer` pass.
