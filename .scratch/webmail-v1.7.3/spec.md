# webmail v1.7.3 — server error branches

**Status:** resolved
**Source:** v1.7.2 closed the coverage floor; `internal/server` remained the
largest uncovered bucket (915 statements when this work started), and most of it
was the failure half of handlers.
**Direction:** tests and documentation only. No production code, route, schema,
template or script change; the measurement basis is unchanged.

## What this pass covers

The branches a user meets when something is wrong: a CalDAV, CardDAV or
ManageSieve refusal; a route reached without a session; a confirmation that
cannot name its object; a malformed occurrence id that must not silently widen a
delete to the series; a sent copy that fails to file but must still clear the
draft.

## Result

`internal/server` 80.0% (915 uncovered) → 82.1% (820 uncovered), module total
80.7% → 81.6% (before-figures re-measured on `9ec847f` in a clean worktree);
`./scripts/ci.sh` reports CI OK. The remaining uncovered statements are largely
the connection-pool adapters that take a concrete `*imap.Registry` and cannot be
reached in-package without a live server or a seam change of their own.
