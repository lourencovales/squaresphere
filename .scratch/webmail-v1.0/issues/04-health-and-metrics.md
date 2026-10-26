# 04: Health/readiness endpoint

**Type:** task
**Blocked by:** 01
**Status:** resolved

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

**Resolved.** Two unauthenticated endpoints:

| Endpoint | Behaviour |
| --- | --- |
| `GET /healthz` | liveness: `200` whenever the process is serving, consulting **no** dependency |
| `GET /readyz` | readiness: `200` when the storage backend answers within 2s, `503` otherwise |

Both answer a constant body (`ok` / `unavailable`). They are unauthenticated by
necessity, so a driver error — which can carry a DSN, a host or a path — goes to
the log with its request id and never to the response.

The storage seam grew `Backend.Ping`, because nothing existed to ask the database
whether it was reachable. It is wired on **both** backends (`pgxpool.Ping`,
`PingContext`), and it **fails closed**: a backend with no probe returns an error
rather than reporting ready, so readiness cannot claim a state it did not verify.

**Verified live**, against the running app and a real database outage rather than
in unit tests alone:

```text
healthy:               /healthz 200, /readyz 200
Postgres stopped:      /healthz 200 (!),  /readyz 503 in 0.6ms   (no hang)
reason:                logged as readiness probe failed request_id=… error="…"
Postgres restarted:    /readyz recovers to 200
```

The first live attempt returned 404 because the running binary predated the
change; it was rebuilt and re-run.

**Metrics were deliberately not added** (D12): observability stays health plus
`slog`, and the omission is recorded rather than left looking incomplete.

**Review.** A bounded `reviewer` pass confirmed all seven falsification checks
(no leak, readiness bounded, liveness untouched, no session required, `Ping`
wired on both backends, no metrics route, no route regression) with **no
P0/P1/P2**. Its P3 — that `Backend.Ping` failed open on a nil probe — was acted
on rather than noted: it now fails closed, which is the right default for a
readiness check. The second P3 was that this ticket had not been closed.

`docs/compatibility.md` now lists both routes in the **frozen** table rather than
describing them as "expected during 1.x", since they ship in v1.0.
