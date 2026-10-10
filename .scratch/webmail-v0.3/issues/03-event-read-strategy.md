# 03: Event read strategy and agenda window (design)

**Type:** grilling
**Blocked by:** none
**Status:** open

## Question

How should the app read events for the agenda view?

- **Live CalDAV per request** (a `calendar-query` time-range REPORT each time the agenda renders) vs a **local Postgres mirror** (envelope-cache pattern: sync calendars locally, query fast, reconcile) vs a hybrid (live query + short-lived cache).
- The agenda window: how far ahead (e.g. next 30 days?) and how many rows/pages; whether past events are shown.
- Refresh behaviour: on page load, on the existing realtime long-poll, or manual refresh.

Decide the trade-off and record it. Feeds tickets 07 and 09. Changing the choice later is expensive, so offer an ADR if a mirror is chosen.
