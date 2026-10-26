# webmail v1.0 — map

- [Spec](spec.md)
- [01 Define v1.0: scope, compatibility policy, support envelope](issues/01-define-v1.md)
- [02 Threat model](issues/02-threat-model.md)
- [03 Independent security review](issues/03-independent-security-review.md)
- [04 Health/readiness endpoint](issues/04-health-and-metrics.md)
- [05 Enforce the quality gate in CI](issues/05-enforce-the-gate.md)
- [06 Tested upgrade path and downgrade story](issues/06-upgrade-and-downgrade.md)
- [07 Resolve the unverified server paths](issues/07-unverified-server-paths.md)
- [08 Session-encryption key rotation](issues/08-key-rotation.md)
- [09 Release v1.0](issues/09-release.md)

## Frontier

Serial, per D17:

1. ~~`01` — the v1.0 definition~~ **resolved** — `docs/compatibility.md` is the
   contract; the `v1.0-1` phase is in the plan of record.
2. ~~`02` — the threat model~~ **resolved** — `docs/security/threat-model.md`;
   no mitigation failed falsification.
3. `03` — needs `02` (now unblocked).
4. ~~`05` — enforce the quality gate~~ **resolved** — `scripts/check-gate.sh`
   enforces the 80% floor and the test-presence check; both demonstrated failing.
5. `06`, `07` — independent once `01` has fixed the vocabulary.
6. `09` — needs all of the above.

## Outcome

**Released.** `v1.0` @ `a04a4c6`, published with a verified static asset.

- `01` `02` `04` `05` `06` `07` `08` `09` — resolved and reviewed.
- `03` — **`ready-for-human`**: both agent passes ran (no P0/P1; four claims
  falsified and corrected, one of them a dead feature), and
  [`docs/security/security-review-brief.md`](../../docs/security/security-review-brief.md)
  is ready for a person. An agent VM cannot discharge it.
- `10` — open: the security follow-ups the adversarial pass left behind.

The effort's most reusable lesson is not in the product. **Four times a reviewer
caught a false claim in my own writing, and three of those were real defects**:
rotation's premise, the coverage floor's premise, "the regression test would have
caught it", and "both paths are bounded by a timeout". Every one came from
writing a claim while *reading* code rather than *running* it. Two of them had
been shipping since v0.2.

## Decisions so far

The scoping interview's outcomes are the decision log in [spec.md](spec.md).

- **`01` (resolved).** The v1.0 contract is [`docs/compatibility.md`](../../docs/compatibility.md):
  frozen config sections, HTTP routes and storage schema; the plugin hook API
  explicitly excluded as an internal seam; a deprecation policy; the support
  envelope; v0.9-only upgrade sources; and the deliberately-unaddressed list.
  Finding worth carrying forward: **the plan of record contradicted itself about
  key rotation** — task 8.5 (shipped) claimed it was never implemented while
  `v0.2-2.2` (shipped) says it shipped, and the code agrees with `v0.2-2.2`.
  Ticket `08` was re-scoped accordingly, and the false sentence withdrawn.
- **`02` (resolved).** [`docs/security/threat-model.md`](../../docs/security/threat-model.md):
  assets, six trust boundaries, nine adversaries, fourteen threats with
  implementation + test + residual risk, accepted risks with what recorded each,
  and a follow-ups table. The falsifying review found **no mitigation failed and
  no claim overclaimed**; it did find that the model had omitted the
  **service-worker boundary** (its page cache holds rendered mail) and had cited
  the wrong file for the trusted-proxy decision. Two facts it pinned down:
  session fixation is genuinely mitigated, and the SVG descendant-survival gap is
  safe *only* because the frame CSP is the authoritative boundary.
  **Finding carried forward:** `internal/dav` carries the SSRF boundary (T11) at
  **5.5% coverage** — which is why the user chose to raise coverage to 80% for
  real rather than ratchet the floor down.
- **`08` (resolved).** The rotation **dry run** ships
  (`webmail-rotate-key -dry-run`, `session.PlanRotation`), and the guarantees the
  contract claims are pinned by named tests and recorded in ADR-0010's
  `## Update (v1.0)`. The key finding was in the premise, not the work: rotation
  **already shipped in v0.2** (`v0.2-2.2`) while blueprint task 8.5 claimed it
  never had, so this ticket was re-scoped from "implement it" to "add the dry run
  and verify it". The dry run's real value is that it **exits non-zero when the
  keyring cannot open a row**, which is what a real rotation would stop on.
- **Coverage (ticket `05`, part 1).** The floor D16 chose was based on a figure
  from `docs/coverage.md` that turned out to be **v0.1-era** and omitted five
  packages; the true total was 78.34%, so an 80% gate would have failed on
  arrival. The user chose to raise coverage for real: `internal/dav` went 5.5% →
  95.9% (it carries the T11 SSRF boundary), `internal/storage` 49.1% → 85.5%, and
a **flaky coverage source** was found and fixed — `RenderCache.Put`'s
  replace-existing-entry path was only reached when a concurrency test happened
  to interleave that way, so 5 statements varied between identical runs.
- **`04` (resolved).** `GET /healthz` (liveness, consults no dependency) and
  `GET /readyz` (readiness, bounded to 2s), both unauthenticated and both
  answering a constant body so a driver error cannot leak. The storage seam grew
  `Backend.Ping`, wired on both backends and **failing closed** on a nil probe.
  Verified against a real database outage: `/healthz` stayed 200 while `/readyz`
  returned 503 in 0.6ms and recovered afterwards. Metrics deliberately not added
  (D12). The reviewer's P3 on the fail-open default was acted on, not noted.
