# 18: Implement identities and aliases

**Type:** task
**Blocked by:** 17
**Status:** resolved

**What to build:** the identities/aliases model from ticket 17. Drive with the `tdd` skill.

- [x] identity store + selection in compose/reply
- [x] correct `From` / envelope handling for the chosen identity
- [x] vault interaction per the design; nothing stored in plaintext
- [x] save-to-Sent behaviour consistent across identities
- [x] unit + integration tests

## Resolution (2026-10-10)

Implemented on `pi-subagents/t18-a01cf62a-a830-s0-t0` (`04f7caea`), merged to `v0.2` (`5975366`); review fixes in `d75da1bc` (merged `f22f183`). Migration `0006_identities.sql`; Postgres store; settings UI; an identity drives `From` (with display name) and `Reply-To` on both draft and send; reply/reply-all select the identity matching the address the message was received on. SMTP still authenticates with the session credential; save-to-Sent unchanged; no credential stored. The compose From picker is **accepted** as a consistent extension of the send-as model. Review: **OK with notes**; the P2s are fixed (Delete button `hx-target`, garbled-id no longer reports success, `23505` maps to a friendly duplicate-address error).
