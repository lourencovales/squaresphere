# Independent security review — brief for a human reviewer

This brief exists so a human reviewer can start immediately, without reading the
whole repository first. It is the deliverable of ticket `03`'s third part. The
agent VM prepared it and **cannot perform the review itself**; two agent passes
ran first and their results are summarised here so you are not starting from a
blank page — or from a claim that the system is clean.

## Why you, and why now

v1.0 is the release whose blocker was settled as **credential or mail-data
compromise**. Two agent passes ran against it:

- a **decision-consistency pass** (threat model vs ADRs vs code), and
- an **adversarial pass**, briefed to attack every mitigation.

Both were **read-only and could not execute anything** — they have no shell in
that environment. Every verdict they reached is reasoned from source. That is the
main reason this brief exists: the agent work is a first pass, not a substitute.

**An agent cannot discharge this. A finding is closed only by a human.**

## Scope

**In scope:** the code and configuration as shipped at the `v1.0` tag — the HTTP
surface, the sanitizer and render boundary, the session/vault path, the mail
clients (IMAP, SMTP, ManageSieve), the DAV clients, the iMIP path, and both
storage backends.

**Out of scope** (the operator's responsibility, not the webmail's):

- TLS termination, certificate management, and the reverse proxy itself.
- Dovecot/Postfix configuration, including authentication backend choice and
  `server.trusted_proxies`.
- The DAV server's own authentication and authorization.
- The browser and the user's device.
- Denial of service by network/disk resource exhaustion.

## Read these first, in this order

| # | Artefact | Why |
| --- | --- | --- |
| 1 | the threat model (git history, `docs/security/threat-model.md` at v1.0) | The claims that were tested. Fourteen threats, each naming where it is implemented and which test covered it, plus the accepted risks and the known gaps. Retired from the tree once the review closed. |
| 2 | `docs/compatibility.md` | The frozen interfaces — so you can tell a design decision from an oversight. |
| 3 | `internal/sanitize/policy.go`, `css.go`, `remote.go` | The first XSS layer: the bluemonday policy, the inline-style allowlist, and the remote-image rewrite. |
| 4 | `internal/server/message.go`, `internal/sanitize/render.go` | The second, authoritative layer: the `sandbox=""` srcdoc frame and its CSP. Per ADR-0005/0009 this is the boundary, not the sanitizer. |
| 5 | `internal/server/login.go` | Session minting, `rotateSession`, `validCSRF`, the rate-limit key and the trusted-proxy check. |
| 6 | `internal/session/vault.go`, `rotate.go`, ADR-0003, ADR-0010 | The credential vault: envelope layout, AAD, and the keyring/rotation contract. |
| 7 | `internal/server/invitation.go`, ADR-0013 | The iMIP path: unsigned invitations, the confirmation flow, and the revision gate. |
| 8 | `internal/server/health.go`, `internal/storage/storage.go` | The v1.0 additions most likely to be under-examined: unauthenticated endpoints, and the storage seam's `Ping`/`Migrate`/`Maintain`. |

## What the agent passes already did

Use this as a checklist to re-derive or falsify, not as a result to trust.

**No P0/P1.** The release-blocker class held: no script execution in a rendered
message, no reach from the frame to the parent document, no vault tamper or
key-id downgrade path, no invitation applied without a user click, no
unauthenticated mutation route, and no lockout-key bypass for the modelled
attacker.

**Four claims were falsified and fixed in v1.0** — each is a reason to be
suspicious of the remaining prose:

1. The frame CSP ignored the remote-content policy, so click-to-load was a
   **no-op**. Security held (it failed closed); the feature was dead.
2. T13 claimed immunity to `X-Forwarded-For` rotation behind a trusted proxy.
   False — the username folding defends a different property.
3. T8 claimed a replayed REQUEST cannot overwrite newer reply state. False when
   the DTSTAMP is stripped.
4. The inline-style allowlist admitted `image(//host/…)`.

**Open findings** are listed in `.scratch/webmail-v1.0/record.md#10-security-followups`,
including the service-worker page cache, `image/svg+xml` served inline, the
login-lockout race and fixed window, and the vault AAD not binding row identity.
Read that list: those are the places the first pass thought were weakest.

## Known and accepted risks

Stated so you can disagree with the acceptance rather than discover it:

- Invitations are **unsigned** (no S/MIME) and can be forged; the flow confirms
  rather than auto-applies (ADR-0013).
- A stolen session cookie is valid until expiry; no device binding or per-session
  revocation in 1.0.
- Distributed password guessing is not stopped; the limiter is per
  address+username.
- The **SVG descendant-survival gap** is real and pinned by two tests; it is safe
  *only* because the frame CSP is the authoritative boundary. If the frame ever
  gains script or same-origin access, that gap becomes live.
- The scale envelope is unstated, and live `QUOTA`/ManageSieve are declared
  unsupported with only their degradation tested.

## Exit condition

- **A finding** is a concrete input or sequence that breaks a stated property,
  with the evidence to reproduce it — not a suspicion, and not a style opinion.
- **Where it is recorded:** appended to ticket `03` under `## Comments`, with a
  severity and the affected artefact.
- **Who decides:** a finding that compromises credentials or mail data blocks the
  release. Anything else is triaged — fixed, accepted with a reason, or deferred
  to 1.x — by the maintainer. The decision is recorded; nothing is closed by
  silence.
- **What closes this brief:** a human confirming either that they found nothing
  blocking, or that every finding is triaged. Until then, ticket `03` stays open
  and `ready-for-human`.

## Reproduce locally

```sh
./scripts/ci.sh                      # format, build, vet, race+coverage, integration
./scripts/check-gate.sh              # the coverage floor and the test-presence check
go test ./internal/sanitize -run TestHostileProbes -v
cd tools/browser-smoke && go run ./cmd/smoke   # UI smoke, nested module
```

The adversarial pass suggested two things worth trying first, because it could
not run them: a browser smoke of the click-to-load flow (does an allowed remote
image actually load now?), and a direct probe of
`style="background:image(//evil.example/a.png)"` through the sanitizer.
