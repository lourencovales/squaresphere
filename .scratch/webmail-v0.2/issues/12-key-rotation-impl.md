# 12: Implement session key rotation

**Type:** task
**Blocked by:** 11
**Status:** open

**What to build:** the rotation model from ticket 11. Drive with the `tdd` skill.

- [ ] rotation entry point (CLI or online path per ticket 11) rotates keys without plaintext leaving the vault
- [ ] `key_id` bookkeeping is correct across rotation and restart
- [ ] failure/rollback path leaves the vault readable
- [ ] operational procedure documented in `docs/configuration.md` / deployment docs
