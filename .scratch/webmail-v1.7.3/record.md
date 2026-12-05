# webmail-v1.7.3

Closed 2026-11-04: the server's handler failure branches were covered — DAV and Sieve refusals, a route
without a session, a confirmation that cannot name its object, a malformed occurrence id, a sent copy that
fails to file — with one narrow seam change so the pool adapters' failure path is reachable in-package.
Full ticket body is in git history under `.scratch/webmail-v1.7.3/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-11-04 — Tests plus one seam change in the connection-pool adapters; no route, schema, template, script
  or behaviour change, and the production constructor wraps the same registry.
- 2026-11-04 — What stays uncovered — the bridges' success path, which needs a real pool, and `searchServer`
  past the checkout — is stated rather than contrived.

## Superseded

Nothing — coverage work with one test seam.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.7.3/`.

### 01-server-error-branches

**Status:** resolved · **Type:** task — Covered the server's handler failure branches.
