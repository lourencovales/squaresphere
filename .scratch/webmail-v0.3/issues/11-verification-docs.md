# 11: Verification, docs, and the live Radicale check

**Type:** task
**Blocked by:** 07, 08, 09, 10
**Status:** resolved

**What to do:**

- A guarded integration test against the real Radicale (`dav.assilvestrar.club`) that discovers/creates a calendar, creates an event, reads it back, edits an occurrence, and deletes — skipping cleanly when unavailable.
- Extend the hermetic `tests/faketier` (or add a calendar fake) so CI covers the calendar paths without the dev stack.
- New-domain terminology into `GLOSSARY.md`; `docs/configuration.md` and `docs/deployment.md` for `[caldav]`; an ADR if ticket 03 chose a local mirror.
- `./scripts/ci.sh` prints `CI OK`.

## Resolution (2026-10-10)

Live CalDAV round-trip passes against real Radicale (`TestCalDAVClientRoundTrip`: discovered `/radicale/test1@assilvestrar.club/calendar/`, then create/edit-occurrence/read/delete); hermetic `tests/faketier` calendar coverage added (in-memory `gocaldav.Backend` driving the real client); folded ticket-10 P2s (empty scope rejected on save/delete, idempotent re-override, scope-option, and all-day `RECURRENCE-ID` tests); GLOSSARY calendar terms + `[caldav]` config + deployment migrations through `0007`. `./scripts/ci.sh` prints `CI OK`. Review: **OK with notes**. Noted: calendar *creation* against the real server is not forced (the dev user has one) and is covered hermetically instead.

