# webmail-v0.3

Closed 2026-10-10: a CalDAV calendar shipped — an agenda view of upcoming events, full create/edit/delete, and
timezone-aware recurrence with single-occurrence versus whole-series edits — against the existing Radicale
server, reusing the address book's discovery and the session credentials.
Full ticket bodies are in git history under `.scratch/webmail-v0.3/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-10 — CalDAV is read live with a `calendar-query` per agenda render; there is no local mirror of events.
- 2026-10-10 — Recurrence keeps `TZID` as authored and converts on display, and a new event defaults to the
  user's timezone.
- 2026-10-10 — An edit is either a single occurrence (`RECURRENCE-ID` override) or the whole series (master
  rewrite); "this and future" is out because Radicale does not support `THISANDFUTURE`.
- 2026-10-10 — Multiple calendars carry names, colours and visibility, discovered through the v0.2 `.well-known`
  wrapper, with a default created by Extended MKCOL when none exist.
- 2026-10-10 — The agenda groups by day with colour dots, a visibility legend and an empty state, and the event
  form asks this-occurrence-or-series before saving.
- 2026-10-10 — Event invitations/RSVP, shared calendars, alarms and offline calendar data stay out of scope for
  this phase.

## Superseded

The address book's private discovery code, which now delegates to a shared `internal/dav` package, and the
v0.2 map's "not started" calendar sketch.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.3/`.

### 01-gowebdav-caldav-ical-research

**Status:** resolved · **Type:** research — Answered: go-webdav `caldav` + `go-ical` API and recurrence capabilities.

### 02-radicale-calendar-semantics

**Status:** resolved · **Type:** research — Answered: radicale calendar semantics.

### 03-event-read-strategy

**Status:** resolved · **Type:** grilling — Decided: event read strategy and agenda window (design).

### 04-recurrence-timezone-model

**Status:** resolved · **Type:** grilling — Decided: recurrence and timezone model (design).

### 05-calendar-discovery-multiplicity

**Status:** resolved · **Type:** grilling — Decided: calendar discovery, creation, and multiplicity (design).

### 06-agenda-prototype

**Status:** resolved · **Type:** prototype — Prototyped: agenda view prototype.

### 07-caldav-client-impl

**Status:** resolved · **Type:** task — Implemented the CalDAV client and `[caldav]` config.

### 08-event-model-recurrence-impl

**Status:** resolved · **Type:** task — Implemented the event model and recurrence expansion.

### 09-agenda-ui-crud-impl

**Status:** resolved · **Type:** task — Implemented the agenda UI and event CRUD.

### 10-recurrence-edits-impl

**Status:** resolved · **Type:** task — Implemented single-occurrence vs series edits.

### 11-verification-docs

**Status:** resolved · **Type:** task — Shipped: verification, docs, and the live Radicale check.

### 12-v0.3-closeout

**Status:** resolved · **Type:** task — Shipped: v0.3 closeout — release notes, blueprint, tag.
