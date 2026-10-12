# 01: Define v1.0 — scope, compatibility policy and support envelope

**Type:** task
**Blocked by:** —
**Status:** resolved

## Context

Nothing in the repo defines v1.0. `docs/blueprint.json`'s `objective` describes the
**v0.1 MVP**, and the only uses of "v1" are deferral boundaries. The scoping
interview settled *what* v1.0 is (see the decision log in [`spec.md`](../spec.md));
this ticket is where that becomes a document an operator can read and a promise
the rest of the effort is measured against.

## Work

Write one operator-facing document (suggested: `docs/compatibility.md`) covering:

- **What v1.0 is** — a stability promise, not a feature milestone — and what it
  does not do, linking the table in [`spec.md`](../spec.md) rather than restating
  it.
- **The frozen interfaces**, each checked against the code rather than recalled:
  - the config sections in `config.example.toml` (`[server]`, `[server.tls]`,
    `[imap]`, `[managesieve]`, `[smtp]`, `[storage]`, `[postgres]`, `[sqlite]`,
    `[session]`, `[limits]`, `[carddav]`, `[caldav]`);
  - the HTTP routes in `internal/server/routes.go`;
  - the storage schema under `migrations/postgres` and `migrations/sqlite`.
  - **State explicitly that the plugin hook API is NOT frozen** (D7): it is an
    internal seam, and internal Go packages are not public API. This is the line
    that keeps the hook bus honest — it shipped in Phase 8 and has no plug-in
    contract behind it.
- **A deprecation policy**: how a config key, route or schema column is retired,
  over what period, and how it is announced.
- **The support envelope** (D13, fixed during scoping): Dovecot 2.3 and 2.4,
  Postfix 3.x, Postgres 14+, evergreen browsers (current and previous major), and
  SQLite via the bundled `modernc` driver with its single-writer limit stated.
  Anything outside the list is best-effort and must be labelled as such.
- **Supported upgrade sources** (D14): **v0.9 only**, with a pointer to ticket
  `06` for the tested path.
- **Not addressed in 1.0** (D11), in these words or close to them:
  *"Localization and WCAG conformance are not addressed in 1.0."* This is the whole
  reason the i18n/accessibility ticket was dropped during scoping — a reader must
  be able to tell a decision from an oversight.
- **The deferred scale envelope** (D15): no user/concurrency numbers are promised;
  say so rather than leaving a reader to guess.
- The **unsupported live `QUOTA`/ManageSieve** position from ticket `07`.

Also:

- Relabel **`docs/plugins.md` as design-only** (D10): keep it as the "design doc
  for a Roundcube-like plugin system" the objective asked for, but state that it
  describes an internal seam and is not a 1.0 contract.
- Add the `v1.0-1` phase to `docs/blueprint.json` and regenerate
  `docs/BLUEPRINT.md` with `scripts/render-blueprint.py`.
- Link the new document from `README.md`.

## Acceptance criteria

- One document states the frozen interfaces, the deprecation policy, the support
  envelope and the supported upgrade sources, and is reachable from `README.md`.
- Every config section, route family and migration file named in it exists in the
  tree.
- The hook API appears explicitly as *not* frozen, and `docs/plugins.md` no longer
  reads as a contract.
- The i18n/a11y non-decision and the unsupported server paths are stated, not
  omitted.
- `v1.0-1` exists in the plan of record and `BLUEPRINT.md` is regenerated.

## Verification

- Each cited interface is verified against the tree, with the commands named in
  the resolution; nothing is copied from an earlier release note.
- `oracle` consistency pass — this document is the contract that every other
  ticket is measured against, so drift is the specific risk.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

**Resolved.** `docs/compatibility.md` (216 lines) states the v1.0 contract: the
frozen interfaces, the deprecation policy, the support envelope, v0.9-only
upgrade sources, and the deliberately-unaddressed list. `docs/plugins.md` is
relabelled a design document, the README links the contract, and the `v1.0-1`
phase is in the plan of record with `BLUEPRINT.md` regenerated (idempotent).

Commits: `732a4e8` (the contract), `8ba2aee` (review findings), and the
follow-up P2 notes.

**Verification.** Every cited interface was checked against the tree rather than
recalled, and the checks are scripted: all 12 config sections exist in
`config.example.toml` and in `internal/config/config.go`; all 40 route paths in
the two tables resolve in `internal/server/routes.go` and the
authenticated/unauthenticated split matches `requireAuth` usage; both migration
dialects exist (Postgres 7 files, SQLite 8 — the SQLite-only FTS5 index, as
documented); `render-blueprint.py` is byte-idempotent. `./scripts/ci.sh` prints
`CI OK`.

**Three defects found by the verification itself**, all fixed here:

1. `config.example.toml` omitted `session.idle_ttl`, `session.max_per_user` and
   `server.trusted_proxies`, which exist in `internal/config` and are documented
   in `docs/configuration.md`. The example claimed to be the list of every knob.
   `server.trusted_proxies` is security-relevant: it decides whose
   `X-Forwarded-For` is believed for login rate limiting.
2. Blueprint task 8.5 (`shipped`) claimed session-key rotation was "designed-for
   (vault key id) but not implemented". It shipped in v0.2 as `v0.2-2.2`; the
   claim is withdrawn and ticket `08` re-scoped.
3. The rotation decision record is ADR-0010, not ADR-0003.

**Review.** Independent `reviewer` pass (all five acceptance criteria PASS; one
P2 — the contract described `GET /` as redirecting a signed-in user to the
mailbox, but `handleIndex` redirects unconditionally to `/login`; corrected and
the code re-checked) plus an `oracle` consistency pass (no contradiction with
any ADR or with decisions D1–D17; one P2 — the scale-envelope paragraph
contradicted `docs/benchmarks.md`; reworded — and four P3 wording/drift items).
A bounded re-verification confirmed all six fixes and raised two P2 notes, both
fixed. Findings were addressed in a follow-up pass, then re-verified.
