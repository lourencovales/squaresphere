# 01: go-webdav `caldav` + `go-ical` API and recurrence capabilities

**Type:** research
**Blocked by:** none
**Status:** open

## Question

What exactly do the pinned libraries give us for a calendar client?

- `github.com/emersion/go-webdav` v0.7.0 `caldav`: the client methods (`FindCalendarHomeSet`, `FindCalendars`, `QueryCalendar`, `MultiGetCalendar`, `GetCalendarObject`, `PutCalendarObject`) — their exact signatures, what `CalendarQuery`/`CompFilter`/`TextMatch` support, and whether delete/move are handled through the embedded `webdav.Client`.
- `github.com/emersion/go-ical`: does it parse and **expand** `RRULE`/`RDATE`/`EXDATE`, including `COUNT`/`UNTIL`, `RECURRENCE-ID`, and `THISANDFUTURE`? Does it round-trip `VTIMEZONE`/`TZID`, or must we do timezone handling ourselves?
- Whether recurrence expansion for an agenda window is practical with these libraries or needs a third one (name it, with licence/maintenance).

Answer with the concrete API surface we would call, the gaps, and a recommendation. Feeds tickets 04 and 08.
