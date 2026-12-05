# webmail-v1.0

Closed 2026-10-13: v1.0 shipped as a stability promise rather than a feature milestone — frozen interfaces, an
operable and upgradeable deployment, and a stated security posture. The release blocker (credential or
mail-data compromise) held: the adversarial pass found no P0/P1.
Full ticket bodies are in git history under `.scratch/webmail-v1.0/`, including the security-audit evidence bundle
(`security-audit-v2/EVIDENCE.md` and its probes, fix diffs and coverage captures).

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

Settled in a scoping interview (D1–D17); two answers overrode a recommendation and are marked.

- 2026-10-13 — v1.0 is for a small circle of self-hosters personally supported by the author, and it buys a
  stability promise; features stay 1.x.
- 2026-10-13 — The release blocker is credential or mail-data compromise, discharged by a threat model, a
  decision-consistency pass, a separate adversarial pass and a recorded external review.
- 2026-10-13 — Config keys, HTTP routes and the storage schema are frozen with a deprecation policy; the hook
  API is excluded as internal-only.
- 2026-10-13 — Only the tested upgrade path is gated (supported source: v0.9); there is no disaster-recovery
  system.
- 2026-10-13 — Unverified server paths keep their code, are marked unsupported and have their degradation path
  tested — the user overrode the recommendation to delete them.
- 2026-10-13 — Localisation, WCAG conformance and a measured scale envelope are explicitly not addressed in
  v1.0; the scale envelope moves to 1.x.
- 2026-10-13 — The coverage gate fails below 80% and a package may not lose its tests; observability is
  health/readiness endpoints only, with `slog` and request ids.
- 2026-10-13 — The support matrix is Dovecot 2.3/2.4, Postfix 3.x, Postgres 14+, evergreen browsers and the
  bundled SQLite with its single-writer limit stated.
- 2026-10-13 — Session-key rotation had already shipped in v0.2; v1.0 adds the promised `--dry-run` and
  re-verifies the guarantees, with its contract in ADR-0010 rather than ADR-0003.
- 2026-10-13 — `docs/plugins.md` is relabelled design-only: the hook bus is an internal seam, not a 1.0
  contract.

## Superseded

`docs/plugins.md`'s plugin framing, relabelled design-only, and the absence of any compatibility policy that
ADR-0003 alone had implied for the vault.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v1.0/`.

### 01-define-v1

**Status:** resolved · **Type:** task — Defined v1.0 — scope, compatibility policy and support envelope.

### 02-threat-model

**Status:** resolved · **Type:** task — Shipped: threat model for a credential-holding webmail.

### 03-independent-security-review

**Status:** ready-for-human · **Type:** task — The consistency and adversarial passes ran; the external human review stayed `ready-for-human`, because an agent VM cannot perform it and must not claim it.

### 04-health-and-metrics

**Status:** resolved · **Type:** task — Shipped: health/readiness endpoint.

### 05-enforce-the-gate

**Status:** resolved · **Type:** task — Shipped: enforce the quality gate in CI.

### 06-upgrade-and-downgrade

**Status:** resolved · **Type:** task — Shipped: tested upgrade path and an explicit downgrade story.

### 07-unverified-server-paths

**Status:** resolved · **Type:** task — Resolved the unverified server paths (`v0.2-5`).

### 08-key-rotation

**Status:** resolved · **Type:** task — Shipped: session-encryption key rotation — verify it, and add the dry-run.

### 09-release

**Status:** resolved · **Type:** task — Shipped: release v1.0.

### 10-security-followups

**Status:** resolved · **Type:** task — Shipped: security follow-ups from the v1.0 adversarial pass.
