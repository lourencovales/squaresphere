# 04: Health/readiness endpoint and minimal metrics

**Type:** task
**Blocked by:** —
**Status:** open

## Context

The deployment guide (`docs/deployment.md`) runs the app under systemd behind TLS
termination, optionally with Docker-style orchestration ("### TLS termination").
There is **no health or readiness endpoint**: a `grep` for `healthz`, `/health`,
`readiness` or `liveness` under `internal/` and `cmd/` finds nothing. So nothing —
systemd, a load balancer, an orchestrator, an uptime check — can tell a healthy
process from a wedged one. The app keeps an in-process realtime bus, per-process
IDLE watchers and a per-user connection pool, which are exactly the things that
wedge without the process dying.

## Work

- Add a **liveness** endpoint (is the process serving?) and a **readiness**
  endpoint (can it serve *usefully*? — storage reachable, configuration sane) as
  routes on the existing mux in `internal/server/routes.go`. Decide and state
  whether readiness checks the database, and whether it is unauthenticated
  (it must be, for probes) and therefore must leak nothing: no version strings,
  no DSNs, no user counts.
- Keep it cheap and bounded — a readiness check that itself hangs is worse than
  none. Give it a timeout.
- **Minimal metrics.** The app already logs with `slog`. Decide the smallest
  useful observable surface (e.g. pool saturation, IDLE watcher health, request
  latency/error counts, storage errors) and expose it in a way an operator can
  scrape without adding a heavyweight dependency. If you conclude that "structured
  logs plus the health endpoints are enough for 1.0", **say so and justify it** —
  that is a legitimate outcome, but it must be a decision, not an omission.
- Document both in `docs/deployment.md` (what to probe, what "ready" means, and
  what the operator should alert on).

## Acceptance criteria

- Liveness and readiness routes exist, are documented, and leak no sensitive
  information; readiness has a bounded timeout and its semantics are stated
  (what makes it report not-ready).
- Metrics: either a documented minimal surface, or a recorded decision that logs
  plus health endpoints suffice for 1.0, with the reasoning.
- `docs/deployment.md` tells an operator exactly what to probe and what to alert
  on.

## Verification

- Red-green tests for both endpoints, including the not-ready case (storage
  unreachable) and the no-leak assertion.
- A manual check that the probe returns promptly when the backing store is down
  rather than hanging.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
