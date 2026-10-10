# 10: Live QUOTA verification test

**Type:** task
**Blocked by:** 09
**Status:** resolved

**What to build:** an integration test that asserts the quota path against the live QUOTA-capable server from ticket 09 — root/quota parse and rendered numbers — while keeping the graceful-unavailable path unit-tested.

- [ ] integration test asserts usage/limit parse and render against the live server
- [ ] the `QUOTA`-absent path still has a unit test
- [ ] the debt line is closed in `docs/release-notes-v0.1.md` / v0.2 notes

## Re-scoped out of v0.2 (operator, 2026-10-10)

Deferred with ticket 09: the operator does not run QUOTA and defers it. No live verification in v0.2; the graceful-unavailable path (already unit-tested) remains the shipped behavior. v0.2 release notes record this as an accepted limitation.
