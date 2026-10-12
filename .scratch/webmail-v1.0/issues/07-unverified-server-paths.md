# 07: Resolve the unverified server paths (`v0.2-5`)

**Type:** task
**Blocked by:** —
**Status:** open

## Context

Two blueprint tasks have sat `deferred` since v0.2:

- `v0.2-5.1` — live `QUOTA` verification;
- `v0.2-5.2` — live ManageSieve (Pigeonhole 4190) verification.

They are deferred **because of the reference server, not the code**: it exposes no
Dovecot quota plugin and refuses Pigeonhole on `4190`. The integration suite skips
the ManageSieve test for exactly that reason (visible in every v0.x run as the one
`SKIP`). The consequence is that shipped code paths — quota display
(`internal/server/quota.go`), the rules builder and raw Sieve editor
(`internal/managesieve/client.go`) — have **never run against a real server**.

"Deferred" reads as "coming"; for 1.0 that must become a decision.

## Work

- Take decision **D2** from [`spec.md`](../spec.md). Two honest outcomes, and the
  ticket must pick one:
  - **Verify.** If a server with the quota plugin and Pigeonhole can be provided,
    turn the skip into a real test and confirm the graceful-degradation paths and
    the happy paths. State what was verified and against which server version.
  - **Declare unsupported.** Record that live quota and ManageSieve are
    **untested and unsupported in 1.0** — in `docs/compatibility.md` (ticket
    `01`), the deployment guide, and the release notes — and make the UI behave
    predictably when the server does not offer them. Remove the tasks from the
    `deferred` list in `docs/blueprint.json` so the list stops implying delivery.
- Either way, verify the **failure modes** are good, because that is what a 1.0
  user actually hits: the feature must degrade visibly and safely (a clear
  "unavailable" rather than a silent empty panel or a hung request).
- If declared unsupported, make sure the skip is *legible*: a reader of a CI run
  must be able to tell "skipped because the reference server lacks it" from
  "skipped because something is broken".

## Acceptance criteria

- `v0.2-5.1`/`v0.2-5.2` are either verified with the evidence recorded, or
  explicitly marked unsupported with the reason, in the plan of record and the
  operator docs.
- The degradation path is tested in either case: no silent failure, no hang.
- No `SKIP` remains that a reader could mistake for a broken test.

## Verification

- If verified: the test runs and passes against a real server, and the run output
  is quoted in the resolution.
- If declared unsupported: the degradation test is red-green, and the skip message
  names the reason.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
