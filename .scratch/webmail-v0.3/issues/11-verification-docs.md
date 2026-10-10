# 11: Verification, docs, and the live Radicale check

**Type:** task
**Blocked by:** 07, 08, 09, 10
**Status:** open

**What to do:**

- A guarded integration test against the real Radicale (`dav.assilvestrar.club`) that discovers/creates a calendar, creates an event, reads it back, edits an occurrence, and deletes — skipping cleanly when unavailable.
- Extend the hermetic `tests/faketier` (or add a calendar fake) so CI covers the calendar paths without the dev stack.
- New-domain terminology into `GLOSSARY.md`; `docs/configuration.md` and `docs/deployment.md` for `[caldav]`; an ADR if ticket 03 chose a local mirror.
- `./scripts/ci.sh` prints `CI OK`.

