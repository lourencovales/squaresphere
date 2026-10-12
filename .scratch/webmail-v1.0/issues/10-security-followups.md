# 10: Security follow-ups from the v1.0 adversarial pass

**Type:** task
**Blocked by:** —
**Status:** open
**Triage:** ready-for-agent

## Context

The independent security review (ticket `03`) ran two passes against the v1.0
tree: a decision-consistency pass (`oracle`) and a separate adversarial pass. **No
P0/P1 was found — the release-blocker class held** (no script execution, no parent
reach, no vault tamper path, no auto-applied invitation, no unauthenticated
mutation route, no lockout-key bypass for the modelled attacker).

Four claims were falsified and fixed in v1.0; the findings below are the ones left
open, recorded rather than quietly dropped. They are ordered by what they protect,
not by severity label.

## Work

- **The frame origin honours `X-Forwarded-Proto` ungated** (`internal/server/message.go`,
  `requestOrigin`). `X-Forwarded-For` is gated behind `server.trusted_proxies`;
  this header is not, so a reader of T13 concludes forwarded headers are uniformly
  gated when they are not. The blast radius is small and the code comments the
  reason — only `http`/`https` are accepted and the host always comes from the
  request, so a spoof cannot point the policy at another host — but the asymmetry
  is undocumented. Either gate it on the same trusted-proxy check, or state the
  host-only constraint as the reason it is safe ungated.
- **A stalled mail server is neither a named threat nor a claimed mitigation**
  (threat model, boundary 2). The bound now exists on every pooled command
  (`boundedWait`/`boundedValue`, including the v1.0 `ListFolders`/`QuotaRoot`/
  `specialUseFolder` work), so this is drift in the code's favour: name the threat
  and claim the mitigation.
- **A replayed REQUEST without a DTSTAMP can overwrite newer reply state** (T8).
  `staleRevision` treats an equal SEQUENCE as not-stale when either side lacks a
  DTSTAMP, deliberately, since a missing stamp proves nothing. The claim is
  corrected in the threat model; the code change — reject an equal-SEQUENCE
  REQUEST whose incoming DTSTAMP is missing — is not made, because a legitimate
  server that omits DTSTAMP would then be refused. Worth deciding deliberately.
- **The service-worker page cache survives a server-side session expiry**
  (`static/sw.js`) with no SW-visible navigation, so a second user of the same
  browser profile can be served the first user's rendered pages offline. Purge on
  a successful login navigation too, or key the page cache by session.
- **`image/svg+xml` parts are served inline** (`internal/server/part.go`), held
  only by the global CSP `script-src 'self'` plus `nosniff`. Exclude it from the
  inline list and let it take the attachment path.
- **Login lockout is check-then-act** (`internal/server/login.go`): a concurrent
  wave reads the pre-increment count, so N simultaneous attempts all reach the
  mail server before the lock engages.
- **The limiter is fixed-window**, so ~2×(N−1) attempts are possible across a
  window boundary in a short burst. A sliding window would close it.
- **Vault AAD does not bind row identity** (`internal/session/vault.go`): the
  version and key id are authenticated, but not the session or user id, so an
  attacker with database *write* access (not the modelled read-only dump thief)
  could relocate a sealed envelope between two sessions sealed under the same key.
  No claim is falsified; it is a hardening step.

## Acceptance criteria

- Each item is either fixed with a test, or explicitly accepted with the reason
  recorded — none left silently open.
- Whatever is fixed has its claim updated in `docs/security/threat-model.md`, so
  the document and the code cannot drift apart again.

## Verification

- The adversarial pass's method is recorded in ticket `03`: attacks reasoned from
  source, not executed, because the agent VM has no shell. **Anything fixed here
  must be verified by execution**, not by a second reading.
