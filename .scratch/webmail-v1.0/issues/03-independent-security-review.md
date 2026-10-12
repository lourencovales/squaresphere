# 03: Independent security review

**Type:** task
**Blocked by:** 02
**Status:** open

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

_(pending)_
