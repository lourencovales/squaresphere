# 01: Define v1.0 — scope, compatibility policy and support envelope

**Type:** task
**Blocked by:** —
**Status:** open

## Context

Nothing in the repo defines v1.0. `docs/blueprint.json`'s `objective` describes
the **v0.1 MVP**, and no phase targets 1.0. A 1.0 makes a promise about frozen
interfaces and about what is supported; today that promise is unwritten, so it
cannot be kept or checked. This ticket produces the document the rest of the
effort hangs off.

## Work

- Write one operator-facing document (suggested: `docs/compatibility.md`) covering:
  - **What v1.0 is**, and what it deliberately excludes — link the
    deferred/inherent table in [`spec.md`](../spec.md) rather than restating it.
  - **The frozen interfaces**, each checked against the code rather than recalled:
    the config sections in `config.example.toml` (`[server]`, `[server.tls]`,
    `[imap]`, `[managesieve]`, `[smtp]`, `[storage]`, `[postgres]`, `[sqlite]`,
    `[session]`, `[limits]`, `[carddav]`, `[caldav]`); the HTTP routes in
    `internal/server/routes.go`; the storage schema under `migrations/postgres`
    and `migrations/sqlite`; and the plugin hook API in
    `internal/plugins/hookbus.go` — the named hooks and the `Handler[T]` /
    `Outcome` contract.
  - **A deprecation policy**: how a config key, route, schema column or hook is
    retired, over what period, and how it is announced.
  - **The support envelope**: supported server products and versions (dovecot,
    postfix), supported databases (Postgres required; SQLite supported with its
    single-writer limits stated), supported browsers, and the supported scale
    envelope once ticket `08` defines it.
- Settle **D1, D2 and D3** from [`spec.md`](../spec.md) with a recorded rationale.
  D2 and D1 change tickets `07` and `09` respectively.
- Add the `v1.0-1` phase to `docs/blueprint.json` and regenerate
  `docs/BLUEPRINT.md` with `scripts/render-blueprint.py`.
- Link the new document from `README.md`.

## Acceptance criteria

- One document states the frozen interfaces, the deprecation policy and the
  support envelope, and is reachable from `README.md`.
- Every config section, route family and hook name named in it exists in the tree.
- D1, D2 and D3 are answered, with the reasoning recorded.
- `v1.0-1` exists in the plan of record and `BLUEPRINT.md` is regenerated.

## Verification

- Each cited interface is verified against the tree (name the command you used in
  the resolution); nothing is copied from an earlier release note.
- Independent `reviewer` pass with a bounded prompt.

## Resolution

_(pending)_
