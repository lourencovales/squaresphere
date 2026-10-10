# 21: Implement ManageSieve filter editing

**Type:** task
**Blocked by:** 19, 20
**Status:** open

**What to build:** user-facing Sieve filter editing per the client decision (ticket 19) and the UI decision (ticket 20). Drive with the `tdd` skill.

- [ ] ManageSieve connection + auth (reusing the vault credential path) with reconnect handling
- [ ] script list / get / put / activate
- [ ] editor UI per ticket 20; compile errors surfaced, never silently dropped
- [ ] integration test against the dev ManageSieve server; no credential values committed
