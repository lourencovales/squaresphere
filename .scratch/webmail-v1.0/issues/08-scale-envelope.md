# 08: Define and validate the supported scale envelope

**Type:** task
**Blocked by:** —
**Status:** open

## Context

Horizontal scale-out and multi-writer are recorded **inherent** limitations
(`v0.7-2.3`, ADR-0015): the app is single-process by design — in-process realtime
bus, per-process IDLE watchers, a bounded per-user connection pool
(`internal/imap/pool.go`, `internal/imap/registry.go`), SQLite one writer per file.
That is a legitimate architecture. What is missing is a **stated envelope**: how
many users, mailboxes, watchers, concurrent requests and cached messages a single
process is expected to carry, and evidence that it does.

There are benchmarks (`internal/cache/bench_test.go`,
`internal/sanitize/bench_test.go`, `docs/benchmarks.md` with ns/op tables,
including the v0.8 search numbers) but no load or soak test. So "it scales to a
small team" is currently an intuition.

## Work

- Define the envelope in `docs/compatibility.md` (ticket `01`) as numbers with
  units and an assumed host: users, watched mailboxes per user, mailbox size,
  cached envelopes, concurrent HTTP requests, and the connection budget against
  dovecot.
- **Validate** the parts that can be validated here. The real constraints are
  knowable without a production load test:
  - the **connection pool budget** — `docs/deployment.md` §5 states the Dovecot
    limit; prove the app cannot exceed it under N concurrent users;
  - the **IDLE watcher cap** — two per user by design; show what happens at the
    cap and at the configured maximum;
  - **cache growth** — the envelope cache and render cache are bounded how? Name
    the bound and test it, since unbounded cache growth is the classic way a
    small deployment falls over;
  - the **realtime bus** under many subscribers.
- Where a load test genuinely needs hardware or many accounts, say so and define
  the test rather than inventing numbers. A documented, executable load harness in
  the nested `tools/` style is acceptable; a made-up "supports 500 users" line is
  not.
- Add the envelope to the deployment guide so an operator can check their intended
  deployment against it before they are surprised.

## Acceptance criteria

- The envelope is stated as numbers with an assumed host, in the compatibility
  policy and the deployment guide.
- Each bound named (pool, watcher cap, cache growth, bus) points at code that
  enforces it, or a test that measures it.
- Anything that cannot be validated in this environment is written as a defined
  test with its prerequisites, not as an unverified claim.

## Verification

- The pool and watcher-cap limits are demonstrated by tests, not asserted.
- Cache bounds are shown to hold under sustained insert.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
