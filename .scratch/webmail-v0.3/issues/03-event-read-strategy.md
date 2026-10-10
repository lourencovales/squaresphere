# 03: Event read strategy and agenda window (design)

**Type:** grilling
**Blocked by:** none
**Status:** resolved

## Question

How should the app read events for the agenda view?

- **Live CalDAV per request** (a `calendar-query` time-range REPORT each time the agenda renders) vs a **local Postgres mirror** (envelope-cache pattern: sync calendars locally, query fast, reconcile) vs a hybrid (live query + short-lived cache).
- The agenda window: how far ahead (e.g. next 30 days?) and how many rows/pages; whether past events are shown.
- Refresh behaviour: on page load, on the existing realtime long-poll, or manual refresh.

Decide the trade-off and record it. Feeds tickets 07 and 09. Changing the choice later is expensive, so offer an ADR if a mirror is chosen.

## Answer (2026-10-10)

**Live CalDAV `calendar-query` per agenda render.** Radicale honours server-side `time-range` filters (ticket 02), so there is no mirror, no sync engine, and no reconciliation; each render issues a REPORT for the window. No ADR (easily reversed). Window/refresh detail is set in ticket 09.
