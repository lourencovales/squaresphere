# webmail v1.0 — the stability, operability and security release

**Status:** open — scoping settled (see *Decisions*); the contract (ticket `01`) is
written, the remaining tickets are not started
**Plan of record:** `docs/blueprint.json` (the `v1.0-1` phase is in place)
**Sequencing:** ticket `01` (the v1.0 definition) has landed; the remaining tickets
write code and tests, run serially and definition-first.

## Why

v0.1–v0.9 built a Roundcube-class feature surface: mail, compose, search, rules,
contacts, calendar with invitations, offline reading, a dual storage backend and a
typed hook bus. What does **not** exist is any statement of what v1.0 *is*.
`docs/blueprint.json`'s `objective` describes the **v0.1 MVP**, and no phase
targets 1.0 — the only uses of "v1" in the repo are deferral boundaries ("no
plugins in v1", "explicit v1 defers: i18n, Prometheus/structured metrics,
session-key rotation").

That gap is the point of this effort. v1.0 is **a stability promise, not a feature
milestone** — a decision taken during the scoping interview below. It promises
three things:

1. **The interfaces are frozen.** Config keys, HTTP routes and the storage schema
   stop moving, and the deprecation policy says how they may change.
2. **An operator can run and upgrade it.** A health/readiness endpoint to probe,
   and a tested upgrade path with a stated downgrade story.
3. **The security properties are known.** A threat model, an adversarial pass
   against the mitigations, and a recorded external review.

## What v1.0 does not do

Recorded decisions, so a reader can tell a decision from an oversight:

| Item | Position |
| --- | --- |
| Offline queued actions / client-side sync (`v0.6-2.1`) | Not in 1.0; needs a **superseding ADR-0014** first |
| S/MIME-signed invitations (`v0.5-3.2`) | Inherent — ADR-0013 |
| Calendar sharing / ACLs (`v0.5-3.4`) | Inherent — the reference DAV server has no `access-control` |
| Horizontal scale-out / multi-writer (`v0.7-2.3`) | Inherent — ADR-0015 |
| Guaranteed background reminders (`v0.6-2.2`) | Inherent — ADR-0014 |
| **Supported scale envelope** | **Deferred to 1.x** — better measured under real users than guessed |
| **Prometheus / structured metrics** | Deferred — `slog` + request-id; health endpoints only |
| **Localization and WCAG conformance** | **Not addressed in 1.0** — stated as such in the compatibility policy |
| **Live `QUOTA` / ManageSieve** | Code stays; the paths are **untested and unsupported**, and the degradation path is tested |

## Decisions

Settled in a scoping interview; each answer is the user's, and the two places the
user overrode a recommendation are marked.

| # | Decision | Outcome |
| --- | --- | --- |
| D1 | Who v1.0 is for | A small circle of self-hosters personally supported by the author |
| D2 | What 1.0 buys | A stability promise; features stay 1.x |
| D3 | The release blocker | Credential or mail-data compromise |
| D4 | Scope | Every ticket below; the scale envelope was dropped |
| D5 | Session-key rotation | **Already shipped** (v0.2, `v0.2-2.2`); 1.0 adds the **`--dry-run`** D5 promised and re-verifies the guarantees |
| D6 | Discharging the security blocker | Threat model (02) + `oracle` consistency pass + a separate adversarial pass; the external human review stays `ready-for-human` |
| D7 | Frozen interfaces | Config keys, HTTP routes, storage schema. The hook API is **excluded** — internal-only |
| D8 | Upgrade risk | Gate only the **tested upgrade path**; no DR system |
| D9 | Unverified server paths | **Keep the code**, mark unsupported, test the degradation. *(User overrode the recommendation to keep-and-document rather than delete; the "delete it" idea from an earlier round was withdrawn.)* |
| D10 | `docs/plugins.md` | Relabelled design-only; the hook bus is an internal seam, not a 1.0 contract |
| D11 | i18n / accessibility | Neither declared as supported; recorded as unaddressed |
| D12 | Observability | Health/readiness endpoints only |
| D13 | Support matrix | Dovecot 2.3/2.4, Postfix 3.x, Postgres 14+, evergreen browsers, bundled SQLite with its single-writer limit stated |
| D14 | Supported upgrade sources | **v0.9 only** |
| D15 | Scale envelope | Dropped to 1.x |
| D16 | Coverage gate | Fail below **80%**, plus a check that a package cannot lose its tests |
| D17 | Sequencing | Definition first, then hardening, **serial** (one writer per worktree; the tickets share documents) |

Two implementation details taken as defaults rather than put to the user: the
rotation command is named `webmail-rotate-key` (it already exists, shaped like
`cmd/webmail-migrate-store`), and its contract lives in **ADR-0010** — the
dedicated keyring ADR — not ADR-0003, which covers the vault itself.

## Tickets

| Ticket | Slice |
| --- | --- |
| `01` | Define v1.0: scope, compatibility policy and support envelope |
| `02` | Threat model for a credential-holding webmail |
| `03` | Independent security review (consistency pass, adversarial pass, human review) |
| `04` | Health/readiness endpoint |
| `05` | Enforce the quality gate in CI |
| `06` | Tested upgrade path and an explicit downgrade story |
| `07` | Resolve the unverified server paths (`v0.2-5`) |
| `08` | Session-encryption key rotation (`webmail-rotate-key`): add the dry-run |
| `09` | Release v1.0: docs sweep, release notes, tag and publish |

Sequenced `01` → `02` → the rest → `09`, run serially.

## Verification

Scoping is complete when `01` has landed a written v1.0 definition naming the
frozen interfaces and the support envelope. Implementation then follows the house
rule: test-first, an independent `reviewer` pass with a **bounded prompt**
(artefact named, files listed, answer-and-stop, partitioned by angle) and the
`oracle` for decision-consistency where drift is the risk — findings fixed and
re-verified — and the full gate (`gofmt`, `CGO_ENABLED=0 go build`, `go vet`,
`go test ./...`, `./scripts/ci.sh`, browser smoke) green before the release.
