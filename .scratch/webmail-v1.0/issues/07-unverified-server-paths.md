# 07: Resolve the unverified server paths (`v0.2-5`)

**Type:** task
**Blocked by:** 01
**Status:** open

## Context

Two blueprint tasks have sat `deferred` since v0.2:

- `v0.2-5.1` — live `QUOTA` verification;
- `v0.2-5.2` — live ManageSieve (Pigeonhole 4190) verification.

They are deferred **because of the reference server, not the code**: it exposes no
Dovecot quota plugin and refuses Pigeonhole on `4190`. The integration suite skips
the ManageSieve test for that reason, so quota display
(`internal/server/quota.go`) and the rules builder / raw Sieve editor have **never
run against a real server**.

**Decision (D9, settled during scoping).** The code **stays**. Pigeonhole and the
Dovecot quota plugin are standard on the postfix + dovecot stack v1.0 targets, so
deleting the features would remove working capability from deployments that have
them. Instead the paths are declared **untested and unsupported in 1.0**, and the
degradation path is what gets tested.

## Work

- Declare live `QUOTA` and ManageSieve **unsupported in 1.0** — in
  `docs/compatibility.md` (ticket `01`), in the deployment guide, and in the
  release notes. State plainly that the paths are untested against a real server
  and that a deployment which relies on them is on its own.
- Remove `v0.2-5.1`/`v0.2-5.2` from the `deferred` list in `docs/blueprint.json`
  (mark them unsupported), so "deferred" stops implying delivery.
- **Test the failure modes**, because that is what a real user hits:
  - a server without the quota plugin must produce a visible "unavailable"
    rather than an empty panel, a hang, or a request that blocks page load;
  - a server refusing `4190` must report the rules page as unavailable rather
    than appearing to have no scripts;
  - both must be bounded by a timeout.
- Make the skip **legible**: a reader of a CI run must be able to tell "skipped
  because the reference server lacks it" from "skipped because something broke".

## Acceptance criteria

- `v0.2-5.1`/`v0.2-5.2` no longer read as deferred; the docs and the plan of
  record both say *unsupported in 1.0*, with the reason.
- Degradation is tested for both features: no silent failure, no hang, bounded by
  a timeout.
- No `SKIP` remains that a reader could mistake for a broken test.

## Verification

- Red-green tests for the degradation paths, driven against a server that lacks
  the capability.
- Independent `reviewer` pass with a bounded prompt; `oracle` if the wording of
  the "unsupported" claim drifts from what the tests actually prove.

## Resolution

_(pending)_
