# 08: Implement the event model and recurrence expansion

**Type:** task
**Blocked by:** 01, 04
**Status:** open

**What to build:** the event model and recurrence/timezone handling per ticket 04.

- Domain type for an event (UID, summary, start/end, all-day, location, notes, calendar, recurrence rule, timezone).
- Parse/serialise iCalendar via `go-ical` (or the chosen library) round-trip safely.
- Expand recurrences over the agenda window: `RRULE` (`COUNT`/`UNTIL`), `RDATE`, `EXDATE`, DST-correct, and `RECURRENCE-ID` overrides.
- Apply the timezone model: `TZID`/`VTIMEZONE` handling and conversion for display.

Drive with the `tdd` skill and cover the tricky cases (DST boundaries, `UNTIL` in local time, all-day events, overrides). `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.
