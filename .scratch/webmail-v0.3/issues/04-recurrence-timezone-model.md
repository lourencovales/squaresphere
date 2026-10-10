# 04: Recurrence and timezone model (design)

**Type:** grilling
**Blocked by:** 01
**Status:** open

## Question

Define how recurring, timezone-bearing events are modelled and edited.

- **Timezones:** does the app store and display events as `TZID`+`VTIMEZONE`, convert to UTC, or hold floating local times? How is a new event's timezone chosen (user setting? browser? UTC default?), and how is `VTIMEZONE` generated for a new local-time event?
- **Recurrence edits:** the single-vs-series model — editing one occurrence (write a `RECURRENCE-ID` override) vs the whole series (rewrite the master) vs "this and future" (`THISANDFUTURE`, if Radicale supports it). Which does v0.3 support, and what does the UI expose?
- How occurrence expansion interacts with the agenda window (ticket 03) and DST boundaries.

Decide and record. Feeds tickets 08 and 10.
