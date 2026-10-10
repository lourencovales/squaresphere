# 10: Live QUOTA verification test

**Type:** task
**Blocked by:** 09
**Status:** open

**What to build:** an integration test that asserts the quota path against the live QUOTA-capable server from ticket 09 — root/quota parse and rendered numbers — while keeping the graceful-unavailable path unit-tested.

- [ ] integration test asserts usage/limit parse and render against the live server
- [ ] the `QUOTA`-absent path still has a unit test
- [ ] the debt line is closed in `docs/release-notes-v0.1.md` / v0.2 notes
