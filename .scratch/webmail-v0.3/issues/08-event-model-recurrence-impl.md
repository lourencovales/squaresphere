# 08: Implement the event model and recurrence expansion

**Type:** task
**Blocked by:** 01, 04
**Status:** resolved

**What to build:** the event model and recurrence/timezone handling per ticket 04.

- Domain type for an event (UID, summary, start/end, all-day, location, notes, calendar, recurrence rule, timezone).
- Parse/serialise iCalendar via `go-ical` (or the chosen library) round-trip safely.
- Expand recurrences over the agenda window: `RRULE` (`COUNT`/`UNTIL`), `RDATE`, `EXDATE`, DST-correct, and `RECURRENCE-ID` overrides.
- Apply the timezone model: `TZID`/`VTIMEZONE` handling and conversion for display.

Drive with the `tdd` skill and cover the tricky cases (DST boundaries, `UNTIL` in local time, all-day events, overrides). `gofmt -l .` empty, `go build/vet ./...`, `go test -short ./...`.

## Resolution (2026-10-10)

Implemented on `dfe2cce`, merged to `v0.3` (`bd60aad`); review P2s fixed in `4f32b3a8`. Event model + iCalendar round-trip + recurrence expansion (RRULE/RDATE/EXDATE, COUNT/UNTIL, DST via `rrule-go`) + `RECURRENCE-ID` overrides + `TZID` kept as authored. Review: **OK with notes**; P2s fixed (a `Status` model that can clear/un-cancel, resilient per-event parsing via `errors.Join`, documented floating-TZID and fresh-VCALENDAR `Encode`, plus the missing tests).

**Caller contract for ticket 09:** `Parse`/`ParseCalendar` return usable events **together with a non-nil joined error** when some events were skipped — callers must use the events even when `err != nil`, surfacing the error as a warning rather than blanking the view.
