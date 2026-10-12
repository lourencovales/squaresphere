# webmail v1.0 — the stability, operability and security release

**Status:** open (scoping)
**Plan of record:** `docs/blueprint.json` (a `v1.0-1` phase is added when the work
lands)
**Scoping only:** this effort writes documents and tests no product code until the
decisions in *Decisions to settle* are answered.

## Why

v0.1–v0.9 built a Roundcube-class feature surface: mail, compose, search, rules,
contacts, calendar with invitations, offline reading, a dual storage backend and
a typed plugin hook bus. What does **not** exist is any statement of what v1.0
*is*. `docs/blueprint.json`'s `objective` describes the **v0.1 MVP** ("MVP: login
(IMAP auth) … compose+send via SMTP"), and no phase targets 1.0.

That gap is the whole point of this effort. A 1.0 is not a feature count — it is a
promise, in three parts:

1. **The interfaces are frozen.** Config keys, HTTP routes, the storage schema and
   the plugin hook API stop moving, and what happens when they must change is
   written down. Today no compatibility or deprecation policy exists anywhere in
   the repo.
2. **An operator can run and upgrade it safely.** The deployment guide is strong
   (`docs/deployment.md`: build, Postgres, config, systemd, TLS, Dovecot, Postfix,
   backup §7, upgrade path §8, SQLite §11–12), but there is **no health or
   readiness endpoint** to probe, no metrics, and migrations are forward-only —
   §8 says a downgrade "needs a schema that the older binary can still read".
3. **The security properties are known, not assumed.** This app holds users'
   IMAP/SMTP passwords in an encrypted session vault, renders hostile HTML
   (bluemonday + sandbox + CSP + remote-content blocking), and speaks iMIP
   (ADR-0013). There is **no threat model and no independent review** in the repo.

The evidence for each gap is one `grep` away and is cited in the tickets; this is
not a generic checklist.

## What is deliberately NOT in scope

These are recorded, decision-backed limitations — a 1.0 does not require them, and
reopening them here would repeat the v0.8 mistake of treating a deferred list as a
backlog:

| Item | Status | Where it is recorded |
| --- | --- | --- |
| Offline queued actions / client-side sync (`v0.6-2.1`) | `deferred` — needs a **superseding ADR-0014** before any code | `docs/adr/0014-offline-service-worker.md` §Update (v0.9) |
| S/MIME-signed invitations (`v0.5-3.2`) | `inherent` | ADR-0013 |
| Calendar sharing / per-calendar ACLs (`v0.5-3.4`) | `inherent` — the reference DAV server advertises no `access-control` | `docs/research/v0.5/radicale-calendar-capabilities.md` |
| Horizontal scale-out / multi-writer (`v0.7-2.3`) | `inherent` | ADR-0015 |
| Guaranteed background reminders (`v0.6-2.2`) | `inherent` — browsers do not guarantee the worker | ADR-0014 |

## Decisions to settle

Three of these change the ticket set, so they are **product decisions, not
engineering ones**. Recommendations are given; none is silently assumed.

- **D1 — Localization and accessibility.** The app is English-only with no locale
  layer, and ships an a11y baseline (landmarks, `aria-label`s, focus management,
  keyboard nav) with no WCAG conformance statement. *Recommendation:* **declare**
  both explicitly for 1.0 ("English-only in 1.0"; "keyboard-operable baseline,
  not WCAG-conformant") rather than scaffold i18n, which would touch every
  template and be a 1.x feature. A declared boundary is a promise; an unstated one
  is a surprise.
- **D2 — The unverified server paths (`v0.2-5`).** Live `QUOTA` and ManageSieve
  are `deferred`: the reference server refuses 4190 and has no quota plugin, so
  those code paths have **never run against a real server**. *Recommendation:*
  **verify if a suitable server can be provided, otherwise declare them
  unsupported in 1.0** and remove them from the "deferred" list, so "deferred"
  stops implying "coming".
- **D3 — Independent security review.** An external review cannot be performed
  inside this VM (no outbound access to a reviewer). *Recommendation:* make the
  **threat model** (ticket `02`) a hard 1.0 gate and the external review (ticket
  `03`) a **release condition to be executed by a human**, marked
  `ready-for-human`, so it is neither forgotten nor falsely claimed.

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Define v1.0: scope, compatibility policy and support envelope |
| `02` | Threat model for a credential-holding webmail |
| `03` | Independent security review (human-executed) |
| `04` | Health/readiness endpoint and minimal metrics |
| `05` | Enforce the quality gate in CI (coverage and regression thresholds) |
| `06` | Tested upgrade path and an explicit downgrade story |
| `07` | Resolve the unverified server paths (`v0.2-5`) |
| `08` | Define and validate the supported scale envelope |
| `09` | Decide and declare localization and accessibility scope |
| `10` | Release v1.0: docs sweep, release notes, tag and publish |

## Verification

Scoping is complete when `01` has landed a written v1.0 definition that names the
frozen interfaces and the support envelope, and every other ticket either has an
acceptance criterion tied to it or is explicitly deferred. Implementation tickets
then follow the house rule: test-first, an independent `reviewer` pass with a
**bounded prompt** (artefact named, files listed, answer-and-stop, partitioned by
angle), findings fixed and re-verified, and the full gate
(`gofmt`, `CGO_ENABLED=0 go build`, `go vet`, `go test ./...`, `./scripts/ci.sh`,
browser smoke) green before the release.
