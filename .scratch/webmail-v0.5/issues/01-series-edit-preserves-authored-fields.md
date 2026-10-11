# 01: A series edit preserves authored fields

**Type:** task
**Blocked by:** —
**Status:** resolved

**What to build:** stop a whole-series calendar edit from silently dropping
authored fields the create/edit form does not model.

## Problem

`(*Server).updateEvent` (the `scopeSeries` branch) rebuilds the master VEVENT
from the form model:

```go
event := eventFromForm(form, name, uid, start, end, repeat)
events := append(replaceMaster(existing, uid), event)
```

`eventFromForm` sets only `UID/Summary/Description/Location/Start/End/AllDay/
Calendar/TZID/RRule`. The rebuilt event therefore carries no `RDates`, `ExDates`
or `Status`, and — because `eventFromForm` returns an event with no retained
source component — `Event.component()` builds a fresh VEVENT, dropping every
unmodelled property such as `ORGANIZER`. Editing an unrelated field on an
imported series loses its exception dates, tentative status, and organizer.

The v0.3 release notes recorded this: "A follow-up could merge the form's
changes onto the parsed master instead of rebuilding it."

`saveOccurrence` (single-instance override) and `createEvent` are correct as
they are: an override is a new single instance, and a create has no prior state.

## Fix

In `updateEvent`'s series branch, start from the parsed `master` and apply the
form-owned fields onto it instead of constructing a new event:

```go
event := master
event.UID = uid
event.Summary = strings.TrimSpace(form.Title)
event.Description = strings.TrimSpace(form.Notes)
event.Location = strings.TrimSpace(form.Location)
event.Start = start
event.End = end
event.AllDay = form.AllDay
event.Calendar = name
event.TZID = form.Timezone
event.RRule = repeat
```

`master` retains `RDates`/`ExDates`/`Status` and its `raw` source component, so
`Event.component()` clones that source and only overwrites the form-owned
properties — `ORGANIZER` and other unmodelled properties survive. The form owns
`RRULE`, so clearing it still clears the rule; `RDATE`/`EXDATE` are not
form-owned and are preserved.

## Tests

- `TestCalendarSeriesEditPreservesAuthoredFields` — a series edit through
  `handleCalendarSave` rewrites SUMMARY from the form while keeping the authored
  `EXDATE`, `STATUS`, and `ORGANIZER` on the written resource.

## Verification

- `go test ./internal/server/ ./internal/calendar/`.
- `gofmt -l .`, `go build ./...`, `go vet ./...`, full `go test ./...`.
- Independent `reviewer` pass (different model, fresh context).
