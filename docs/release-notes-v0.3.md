# Webmail v0.3 release notes

Third tagged release: the **CalDAV calendar**. v0.3 adds an **agenda** view of
upcoming events, full event **create/edit/delete**, and **timezone-aware
recurrence** with a single-occurrence vs whole-series edit choice — all through
**CalDAV** against the existing Radicale server, reusing the address book's
discovery and the signed-in user's session credential. There is no local event
table: the agenda reads the CalDAV server live on every render.

Deployment is documented end to end in [`docs/deployment.md`](deployment.md);
the plan of record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.2 baseline is
in [`docs/release-notes-v0.2.md`](release-notes-v0.2.md).

## What shipped

### CalDAV client and shared DAV discovery
- `internal/calendar` wraps `emersion/go-webdav/caldav` as the **source of
  truth** — there is no local events table and no mirror to reconcile.
- RFC 6764 discovery (`/.well-known/caldav` → `current-user-principal` →
  `calendar-home-set`) is factored into a shared **`internal/dav`** package that
  the address book now delegates to as well, so both DAV features use one
  discovery path.
- If the user has no calendar, one is created with an **Extended MKCOL**
  (RFC 5689) using the configurable `[caldav].calendar_name`.
- The agenda reads the window with a live `calendar-query` time-range REPORT per
  render; Radicale honours the time-range server-side (including recurrence), so
  no caching or sync engine is needed.
- New `[caldav]` configuration (`url`, `calendar_name`, env overrides) mirroring
  `[carddav]`; every request authenticates with the signed-in user's mail
  username/password from the session vault — there is no second credential and
  credentials are never logged.

### Event model, recurrence, and timezones
- The event model round-trips iCalendar through `emersion/go-ical`: UID,
  summary, start/end, all-day flag, timezone, location, notes, calendar, and the
  recurrence rule.
- Recurrences expand over the agenda window using `go-ical` + `rrule-go`:
  `RRULE` (`COUNT`/`UNTIL`), `RDATE`, and `EXDATE`, **DST-correct**, plus
  `RECURRENCE-ID` overrides.
- `TZID`/`VTIMEZONE` are kept as authored, resolved via `time/tzdata`, and
  converted to the viewer's timezone for display; a new event defaults to the
  user's settings timezone.
- Parsing is resilient per event: a malformed VEVENT is skipped, the rest of the
  calendar still renders, and the skip is surfaced as a warning rather than
  blanking the view.

### Agenda view and event CRUD
- `/calendar` renders the **agenda**: upcoming events grouped by day over the
  agreed window, with per-calendar colour dots, a visibility legend, and an
  explicit empty state.
- Event **create/edit/delete** routes follow the existing htmx patterns and the
  message actions' shape, behind `requireAuth` + CSRF.
- The event form covers title, when, all-day, recurrence, timezone, notes, and
  calendar, with validation and error surfacing (including rejection of a raw
  `RRULE` injection).
- **Multiple calendars** per user are listed and merged into one agenda;
  per-calendar colour/visibility preferences are stored in Postgres (migration
  `0007_calendar_prefs.sql`).

### Single-occurrence vs series edits
- Editing one occurrence writes a **`RECURRENCE-ID` override** and leaves the
  master and its `RRULE` untouched; editing the whole series **rewrites the
  master** while keeping its overrides.
- Deleting an occurrence cancels just that instance (a `STATUS:CANCELLED`
  override); deleting a series removes it.
- The UI asks which scope a recurring edit applies to (`occurrence` or
  `series`), and the server-side path **honours** it — a missing or unparseable
  scope on a recurring event is an error, never a silent default.
- Authored recurrence rules survive unrelated edits, and all-day events
  round-trip through the form.

## Health and verification

- `gofmt -l .` is empty; `go build ./...`, `go vet ./...`, and
  `go test ./... -race` are green, including the hermetic `tests/faketier`
  suite. `./scripts/ci.sh` prints `CI OK`.
- **Live Radicale round-trip.** `tests/integration` runs
  `TestCalDAVClientRoundTrip` against the real Radicale deployment
  (`dav.assilvestrar.club`): discover → create/edit-occurrence/read/delete. It
  skips cleanly when the endpoint is unavailable, and fails on a protocol or
  credential error (the endpoint is expected to be reachable when the suite
  runs).
- **Hermetic calendar coverage.** `tests/faketier` drives the real
  `internal/calendar` client against an in-process CalDAV server (go-webdav's
  own handler and an in-memory backend), covering discover → create → query →
  get → put → delete with no external service, so hosted CI proves the paths
  without the shared dev stack.
- Every v0.3 implementation ticket received an independent `reviewer` pass (a
  different model, fresh context); findings were fixed by a `worker` pass and
  re-verified.

## Known limitations

Recorded in the documents that own them; none is a silent omission.

- **A series edit rebuilds the master from the form model.** Authored `EXDATE`,
  `RDATE`, and `STATUS` are not carried over onto the rewritten master, and
  `ORGANIZER` (which the form does not model) is dropped. Editing a single
  occurrence is unaffected — it leaves the master untouched. A follow-up could
  merge the form's changes onto the parsed master instead of rebuilding it.
- **"This and future" is out.** Radicale has no `THISANDFUTURE` support, so a
  recurring edit applies to one occurrence or the whole series only.
- **Agenda only.** v0.3 ships the agenda/upcoming list; there is no
  month/week/day grid. Month/week/day views are deferred.
- **No invitations, sharing, alarms, or offline use.** RSVP (iTIP/iMIP), shared
  calendars and per-calendar ACLs, `VALARM` notifications, and calendar
  caching/offline (PWA) are out of scope for v0.3.

## Upgrade notes

### Migrations
Apply the new migration with `webmail-migrate` before starting the new binary
(its `ExecStartPre` does this in the provided systemd unit):

- `0007_calendar_prefs.sql` — per-user calendar colour/visibility preferences.

It is additive and idempotent; the runner records applied versions and skips it
on later runs.

### Configuration
One new, optional section (with a working development default):

- `[caldav]` — `url` (env `WEBMAIL_CALDAV_URL`) is the calendar endpoint;
  `calendar_name` (env `WEBMAIL_CALDAV_CALENDAR_NAME`, default `calendar`) names
  the collection created when the user has none. Calendars and events live on
  the CalDAV server, not in Postgres. See
  [`docs/configuration.md`](configuration.md) for the full reference and per-key
  validation.
