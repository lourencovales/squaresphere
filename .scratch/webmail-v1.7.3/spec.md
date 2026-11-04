# webmail v1.7.3 — server error branches

**Status:** resolved
**Source:** v1.7.2 closed the coverage floor; `internal/server` remained the
largest uncovered bucket (915 statements when this work started), and most of it
was the failure half of handlers.
**Direction:** tests, plus one narrow seam change in the connection-pool
adapters so their behaviour is reachable from an in-package test. No route,
schema, template or script change, and no behaviour change: the production
constructor still wraps the same registry, matching the `pool_sent` seam the
repo already had. The measurement basis is unchanged.

## What this pass covers

The branches a user meets when something is wrong: a CalDAV, CardDAV or
ManageSieve refusal; a route reached without a session; a confirmation that
cannot name its object; a malformed occurrence id that must not silently widen a
delete to the series; a sent copy that fails to file but must still clear the
draft.

## Result

`internal/server` 80.0% (915 uncovered) → 83.1% (774 uncovered), module total
80.7% → 82.0% (before-figures re-measured on `9ec847f` in a clean worktree);
`./scripts/ci.sh` reports CI OK. What remains in the adapters is the one-line `Borrow` bridge and the
constructors that build it (their failure path is reachable with a closed
registry; the success path needs a real pool), and `cache_search` /
`cache_messages`' own registry bridges remain for a later pass.
