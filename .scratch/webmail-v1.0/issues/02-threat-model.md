# 02: Threat model for a credential-holding webmail

**Type:** task
**Blocked by:** —
**Status:** resolved

## Context

There is no threat model anywhere under `docs/`. This application's blast radius
is unusually large for its size:

- it holds each user's **IMAP/SMTP password** in an AES-GCM session vault
  (ADR-0003, `internal/session/vault.go`), with a keyring that supports rotation;
- it **renders hostile HTML** from arbitrary senders — bluemonday policy, a
  `sandbox=""` iframe, CSP and remote-content blocking (ADR-0005 and the v0.1
  sanitization work);
- it **speaks iMIP** and acts on calendar invitations, with an explicitly accepted
  weakness: no S/MIME, so an invitation is only as trustworthy as the mail
  (ADR-0013);
- it holds a **server-side session** and a CSRF token, and is exposed to the
  internet behind the operator's TLS termination.

Without a written model, "we handled security" is an assertion rather than a
checkable claim — and ticket `03` (independent review) cannot be scoped without
it.

## Work

- Write `docs/security/threat-model.md` in the repo's docs style. It should include:
  - **Assets**: credentials, session/vault keys, message content, the envelope
    cache, calendar/contact data, the operator's database.
  - **Trust boundaries**: browser ↔ app, app ↔ IMAP/SMTP, app ↔ Postgres or
    SQLite, app ↔ CardDAV/CalDAV, the service worker, and the sanitized-HTML
    iframe boundary.
  - **Adversaries**: an unauthenticated internet attacker; a malicious *sender*
    (hostile MIME, hostile HTML, tracking pixels, calendar invitations); a
    malicious *recipient* of a shared event; a local user on the host; a
    compromised dependency.
  - **Per-asset analysis**: the attack, the existing mitigation and where it
    lives in the tree, and the **residual risk**. Name the code.
  - **Explicitly accepted risks** and who accepted them — starting with the ones
    already recorded (no S/MIME per ADR-0013; no sharing/ACLs; single-writer
    SQLite), so the model and the ADRs cannot drift.
  - **Out of scope** with a reason (e.g. a compromised host, a malicious
    operator).
- Produce a **short list of concrete follow-ups** the model identifies, and file
  them — as tickets here if they are 1.0 work, or recorded as accepted if not.
  The model is worth little if it does not change what gets built.

## Acceptance criteria

- `docs/security/threat-model.md` names assets, boundaries, adversaries and per-asset
  residual risk, with each mitigation tied to a file or ADR.
- Every accepted risk names the ADR or decision that accepted it.
- The follow-ups it identifies are either ticketed or explicitly accepted.

## Verification

- Each claimed mitigation is checked against the code (a `grep` proving the CSP
  header, the iframe sandbox, the CSRF check, the vault encryption), not assumed.
- Independent `reviewer` pass — a security-flavoured review angle, with a bounded
  prompt.

## Resolution

**Resolved.** `docs/security/threat-model.md` (372 lines): assets, six trust
boundaries (including the service worker's page cache and the sandboxed frame),
nine named adversaries, fourteen threats each with implementation + covering test
+ residual risk, an accepted-risks table naming what recorded each risk, a known
gaps section, and a follow-ups table.

Commit `1bbb0d3` (the model) plus a review-fix pass.

**Verification.** Every one of the 30 test names cited was verified to exist in
the tree, and every cited file path was verified to exist; three citations were
corrected during that check.

**Review.** An independent, deliberately falsifying `reviewer` pass checked each
claimed mitigation against the code rather than the prose — the iframe sandbox
token list, the app-global and frame CSPs, CSRF on *every* POST route, the
cookie-destroying `rotateSession`, the vault header as GCM additional data, the
generic login error for both failure modes, the global body limit, the
cross-origin DAV redirect refusal, and the trusted-proxy check. **No mitigation
failed falsification and no claim was overstated.**

Its findings were fixed: a missing **service-worker boundary** (the page cache
holds rendered mail and is purged at session end) and the missing **frame
boundary**; **T13 cited the wrong file** (the trusted-proxy decision lives in
`internal/server/login.go`'s `clientIP`, not the config parser); CSP quotes that
had drifted from the constants (the frame CSP names the request origin because an
opaque origin never matches `'self'`); T3 described a double-submit token where
authenticated routes use a server-stored **synchronizer** token (with
`SameSite=Lax` as an extra layer); the accepted-risks table gained what recorded
each risk; and it now claims the controls it had omitted (cookie
`HttpOnly`/`Secure`/`SameSite=Lax`, constant-time CSRF comparison, and a
rate-limit key that folds in the username as well as the address).

**The two facts worth carrying forward:** session fixation is genuinely mitigated
(`rotateSession` destroys the presented cookie before the authenticated session
is minted), and the SVG descendant-survival gap is real but safe *only* because
the frame's CSP is the authoritative boundary — both now pinned by tests.
