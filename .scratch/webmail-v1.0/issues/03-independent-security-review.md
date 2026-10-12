# 03: Independent security review

**Type:** task
**Blocked by:** 02
**Status:** open

## Context

Ticket `02` writes the threat model. This ticket is the **independent review of
the implementation against it** — the check that the mitigations the model claims
actually hold.

**This cannot be performed inside the agent VM.** It has no outbound access to an
external reviewer and no human. Per decision **D3** in [`spec.md`](../spec.md),
the recommended split is that the threat model (`02`) is a hard 1.0 gate and this
external review is a **human-executed release condition**, marked
`ready-for-human` rather than quietly skipped or falsely claimed.

## Work

- Prepare the review **brief** so the human reviewer can start immediately:
  the threat model, the frozen interfaces from ticket `01`, a pointer to the
  sanitization policy and CSP, the vault/keyring code, the iMIP path, and the
  known accepted risks (so the reviewer is not told it is bug-free).
- State the review's **scope and non-goals** explicitly (code and configuration
  as shipped; not the operator's TLS/Dovecot/Postfix deployment, which the
  operator owns).
- Define the **exit condition**: what a finding looks like, where findings are
  recorded, and who decides whether a finding blocks the release. Every blocker
  becomes a ticket here; every accepted finding names its accepter.
- Mark this ticket `ready-for-human` (see `docs/agents/triage-labels.md`) and
  record in the resolution that the agent VM **cannot** perform it — do not
  resolve this ticket as if the review happened.

## Acceptance criteria

- A review brief exists, is self-contained, and names scope, non-goals and the
  exit condition.
- The ticket carries the `ready-for-human` label string and says plainly that an
  agent cannot execute it.
- The release checklist (ticket `10`) lists this review as a precondition.

## Verification

- The brief is checked against the threat model for completeness (every asset and
  boundary in `02` appears).
- A human confirms the brief is actionable. Until then this ticket stays open.

## Resolution

_(pending)_
