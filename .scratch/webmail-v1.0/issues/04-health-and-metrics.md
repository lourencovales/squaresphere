# 04: Health/readiness endpoint

**Type:** task
**Blocked by:** 01
**Status:** open

## Context

The deployment guide runs the app under systemd behind TLS termination, optionally
with orchestration. There is **no health or readiness endpoint**: a `grep` for
`healthz`, `/health`, `readiness` or `liveness` under `internal/` and `cmd/` finds
nothing. So nothing — systemd, a load balancer, an uptime check — can tell a
healthy process from a wedged one. The app keeps an in-process realtime bus,
per-process IDLE watchers and a per-user connection pool, which are exactly the
things that wedge without the process dying.

**Scope is settled (D12).** Health and readiness endpoints **only**. There is no
metrics endpoint: `slog` plus request-id remains the observability story, matching
the plan's own existing deferral of "Prometheus/structured metrics beyond slog +
request-id". Do not add a metrics surface in this ticket.

## Work

- Add a **liveness** endpoint (is the process serving?) and a **readiness**
  endpoint (can it serve *usefully*?) as routes on the existing mux in
  `internal/server/routes.go`.
- Readiness must be **unauthenticated** (probes cannot log in) and therefore must
  leak nothing: no version strings, no DSNs, no user counts, no error detail
  beyond a status.
- Give readiness a **bounded timeout**, and decide and state whether it checks the
  database. A readiness check that itself hangs is worse than none.
- Document both in `docs/deployment.md`: what to probe, what "ready" means, what
  makes it report not-ready, and what an operator should alert on.
- Note in the resolution that the metrics decision was taken, so the omission is
  visibly deliberate rather than incomplete.

## Acceptance criteria

- Liveness and readiness routes exist, are documented, leak no sensitive
  information, and readiness has a bounded timeout with its semantics stated.
- No metrics endpoint is added, and the decision is recorded.
- `docs/deployment.md` tells an operator exactly what to probe and what to alert
  on.

## Verification

- Red-green tests for both endpoints, including the not-ready case (storage
  unreachable) and a no-leak assertion on the response body.
- A manual check that the probe returns promptly when the backing store is down
  rather than hanging.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
