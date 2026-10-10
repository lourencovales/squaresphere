# 12: Implement session key rotation

**Type:** task
**Blocked by:** 11
**Status:** resolved

**What to build:** the rotation model from ticket 11. Drive with the `tdd` skill.

- [x] rotation entry point (CLI or online path per ticket 11) rotates keys without plaintext leaving the vault
- [x] `key_id` bookkeeping is correct across rotation and restart
- [x] failure/rollback path leaves the vault readable
- [x] operational procedure documented in `docs/configuration.md` / deployment docs

## Resolution (2026-10-10)

Implemented on branch `pi-subagents/t12-d9f8900-82a8-s0-t0` (`d01bbea4`), merged to `v0.2` (`b10feab`). Read-side keyring (active seals, retired decrypt-only), an offline `webmail-rotate-key` CLI with idempotent resume and per-row rewrites, `[[session.retired_keys]]` config + env form with validation, docs and example. Independent review: **OK** (two non-blocking docs notes; the comma-in-key-id limitation is now documented). Postgres-backed rotation tests pass serially.
