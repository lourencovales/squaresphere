# 04: Recurrence and timezone model (design)

**Type:** grilling
**Blocked by:** 01
**Status:** resolved

## Question

Define how recurring, timezone-bearing events are modelled and edited.

- **Timezones:** does the app store and display events as `TZID`+`VTIMEZONE`, convert to UTC, or hold floating local times? How is a new event's timezone chosen (user setting? browser? UTC default?), and how is `VTIMEZONE` generated for a new local-time event?
- **Recurrence edits:** the single-vs-series model — editing one occurrence (write a `RECURRENCE-ID` override) vs the whole series (rewrite the master) vs "this and future" (`THISANDFUTURE`, if Radicale supports it). Which does v0.3 support, and what does the UI expose?
- How occurrence expansion interacts with the agenda window (ticket 03) and DST boundaries.

Decide and record. Feeds tickets 08 and 10.

## Answer (2026-10-10)

**Recurrence edits:** single occurrence (write a `RECURRENCE-ID` override) or the whole series (rewrite the master); the UI asks which. **"This and future" is out** — Radicale has no `THISANDFUTURE` (ticket 02).

**Timezones:** keep each event's `TZID`/`VTIMEZONE` as authored; resolve IANA names via `time/tzdata` and convert to the viewer's timezone for display; a new event defaults to the user's settings timezone (browser-detected fallback). Expansion uses `go-ical` + `rrule-go` between the window bounds (ticket 01).
