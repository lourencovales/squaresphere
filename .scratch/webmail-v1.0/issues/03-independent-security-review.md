# 03: Independent security review

**Type:** task
**Blocked by:** 02
**Status:** ready-for-human
**Why not resolved:** part 3 requires a human; an agent VM cannot perform it.

## Context

Ticket `02` writes the threat model. This ticket is the check on it, and it has
**three parts** (decision D6, settled during scoping), because the release blocker
was named as credential/mail-data compromise and an external reviewer is not
available inside this environment:

1. an **`oracle` consistency pass** — proving the threat model, the ADRs and the
   code tell one story, and surfacing drift;
2. an **adversarial pass** — a separate agent whose brief is explicitly *break
   these mitigations*;
3. the **external human review**, which cannot happen here and must not be
   silently skipped or falsely claimed.

`oracle` is a **read-only** agent (no write tools; `read`, `bash` for inspection),
described by its own definition as a "high-context decision-consistency oracle"
oriented to drift and contradictions. That is why it is pair *1*, not the whole
review: it will catch a threat model that disagrees with the code far better than
it will find a sanitizer bypass. Part 2 exists to cover that gap, and part 3 is the
only one that truly discharges a security blocker.

## Work

**Part 1 — `oracle` consistency pass.** Give `oracle` the threat model, the ADRs it
cites and the frozen-interface document from ticket `01`, and ask it to find
contradictions, drift and hidden assumptions. Its findings are tickets or explicit
acceptances, not prose.

**Part 2 — adversarial pass.** A separate agent, briefed to attack rather than
audit:
- the **sanitizer** (`internal/sanitize`, bluemonday policy) with hostile HTML;
- the **render boundary** — `sandbox=""` iframe, CSP, remote-content blocking;
- the **session/vault** path (`internal/session/vault.go`) — CSRF, session
  fixation, vault confidentiality;
- the **iMIP path** — a hostile `text/calendar` part;
- the **auth path** — `internal/auth`, rate limiting (`internal/store/ratelimit.go`).
Every claimed mitigation in the threat model should be attacked at least once, and
each result recorded as broken or not-broken with the evidence.

**Part 3 — external human review.** Prepare a self-contained brief so a human can
start immediately: the threat model, the frozen interfaces, the sanitization policy
and CSP, the vault/keyring code (now including rotation, ticket `08`), the iMIP
path, and the known accepted risks — so the reviewer is not told the system is
clean. State the scope and non-goals (code and configuration as shipped, not the
operator's TLS/Dovecot/Postfix deployment). Define the exit condition: what a
finding is, where it is recorded, and who decides whether it blocks the release.
Mark this ticket `ready-for-human` (see `docs/agents/triage-labels.md`) and record
in the resolution that the agent VM **cannot** perform it.

## Acceptance criteria

- `oracle` has run and its findings are ticketed or explicitly accepted.
- The adversarial pass has attacked every mitigation the threat model claims, and
  each result is recorded with evidence; anything broken becomes a ticket.
- The human-review brief exists, is self-contained, and names scope, non-goals and
  the exit condition.
- The ticket carries `ready-for-human` and says plainly that an agent cannot
  execute part 3; the release ticket lists it as a precondition.

## Verification

- Parts 1 and 2 produce verdicts quoted in the resolution; a finding is not
  closed without a test.
- The brief is checked against the threat model for completeness (every asset and
  boundary appears).
- Until a human confirms the brief is actionable, this ticket stays open.

## Resolution

**Parts 1 and 2 are done; part 3 needs a human, so this ticket stays open and is
marked `ready-for-human`.**

### Part 1 — decision-consistency pass (oracle): no contradictions

All 32 test names the threat model cites exist at the cited locations; the cited
symbols (the constant-time CSRF compare, the rate-limit key folding the username,
the app-global CSP string, `MessageScopeCSP`, the vault AAD) match the source; the
ADR chain is consistent; and the v1.0 code changes invalidated **no** claim. It
found one P2 and three P3s:

- **P2:** one forwarded-header policy is documented, two exist —
  `X-Forwarded-For` is gated behind `server.trusted_proxies`, but the frame origin
  honours `X-Forwarded-Proto` ungated. Blast radius is small and commented, but
  the asymmetry was undocumented.
- **P3:** a stalled mail server is neither a named threat nor a claimed
  mitigation, though the bound now exists (drift in the code's favour); the
  follow-ups table's "Ticketed" rows had shipped; and the service-worker purge
  depends on client-side cooperation, unstated.

### Part 2 — adversarial pass: no P0/P1, four claims falsified

A separate agent, briefed to attack rather than audit, attacked all fourteen
mitigations across five areas. **The release-blocker class held:** no script
execution in a rendered message, no reach from the frame to the parent, no vault
tamper or key-id downgrade, no auto-applied invitation, no unauthenticated
mutation route, no lockout-key bypass for the modelled attacker.

It falsified four claims, and one of them was a **dead feature**:

| Claim | Result |
| --- | --- |
| T2: click-to-load loads remote images | **Broken** — the frame CSP ignored the policy, so a remote image was blocked even after the user allowed it. Fails closed, so no security loss; the feature did nothing. |
| T13: an attacker behind a trusted proxy cannot bypass the limiter by rotating the header | **False** — rotation yields a fresh `(ip, username)` counter. The username folding defends lockout-detonation, not this. |
| T8: a replayed REQUEST cannot overwrite newer reply state | **False without a DTSTAMP** — `staleRevision` treats equal SEQUENCE + missing stamp as not-stale, deliberately. |
| Boundary 6: the page cache is purged when the session ends | **True only for SW-visible endings** — a server-side TTL expiry with no navigation leaves the previous user's pages cached. |

Plus four P3s (the `image(` style token, `image/svg+xml` served inline, the
check-then-act lockout, the fixed-window boundary, and the vault AAD not binding
row identity).

### What was fixed in v1.0

- **Click-to-load now works.** `MessageScopeCSP` takes the remote policy and
  widens `img-src` to `http:`/`https:` only when the user has allowed it — never a
  wildcard, so the frame still cannot reach `file:`, `blob:` or a `data:`
  document. Pinned by `TestMessageScopeCSPWidensOnlyWhenRemoteIsAllowed`.
- **`image(` added to the forbidden style tokens.** A scheme-less argument
  (`image(//host/a.png)`) carried no `http:`/`https:` token for the scheme check to
  catch.
- **Three false claims corrected in the threat model** (T2, T8, T13) and the
  service-worker boundary's client-cooperation assumption stated, rather than left
  for a reader to infer.
- The remaining findings are in ticket `10`, with dispositions.

### Part 3 — the human brief

[`docs/security/security-review-brief.md`](../../../docs/security/security-review-brief.md)
is self-contained: scope and non-goals, the eight artefacts to read in order, what
both agent passes did (including the four falsified claims, as reasons to distrust
the remaining prose), the accepted risks stated so they can be disagreed with, the
exit condition (what a finding is, where it is recorded, who decides), and the
commands to reproduce locally.

**An agent VM cannot perform this part.** The environment has no shell for the
review agents, so every verdict above is reasoned from source and nothing was
executed; the brief says so plainly at the top, and names the two probes worth
running first. A finding is closed only by a human, and the ticket stays open
until one confirms the review.
