# webmail-v0.5

Closed 2026-10-11: calendar depth shipped (month/week/day views, alarms, iMIP invitations) and the browser-smoke
harness became a nested module in the repo so UI checks are versioned and reviewable.
Full ticket bodies are in git history under `.scratch/webmail-v0.5/`.

## Decisions

Dates are the phase's recorded dates; where a decision carries none of its own, the date is
the phase close recorded in `CHANGELOG.md`.

- 2026-10-11 — The main module stays free of browser dependencies: the harness lives in the nested module
  `tools/browser-smoke/`, which the parent build walk excludes, so `chromedp` never enters the root `go.mod`.
- 2026-10-11 — A whole-series edit merges the form's changes onto the parsed master, so authored
  `EXDATE`/`RDATE`/`STATUS`/`ORGANIZER` survive it.
- 2026-10-11 — Radicale advertises no `access-control`, no calendar-proxy and no schedule-outbox, so sharing
  and per-calendar ACLs are not buildable over DAV here and invitations must be client-side iMIP over SMTP.
- 2026-10-11 — Invitations are three slices — model (`ORGANIZER`/`ATTENDEE`/`SEQUENCE`), send
  (`method=REQUEST`/`CANCEL`), receive/RSVP (`method=REPLY`) — with the `SEQUENCE`/`DTSTAMP` rules pinned
  before implementation.
- 2026-10-11 — Alarms are open-tab reminders computed by the page, not a server-side push; background reminders
  wait for a service worker.
- 2026-10-11 — The series-merge fix lands independently of the calendar views so it can be released without
  waiting for the larger UI work.

## Superseded

The v0.3 calendar's four accepted limitations — agenda-only, no alarms, no invitations, and series edits that
dropped authored fields.

## Tickets

One line per ticket, taken from its own title, `Status:` and `Type:`. Full ticket bodies, the phase's spec/map/plan and its review notes are in git history under `.scratch/webmail-v0.5/`.

### 01-series-edit-preserves-authored-fields

**Status:** resolved · **Type:** task — A whole-series edit now merges its changes onto the parsed master, so authored `EXDATE`/`RDATE`/`STATUS` and `ORGANIZER` survive.

### 02-productize-browser-harness

**Status:** resolved · **Type:** task — Productized the browser smoke harness as a nested module.

### 03-month-week-day-views

**Status:** resolved · **Type:** task — Shipped: month/week/day calendar views.

### 04-calendar-alarms

**Status:** resolved · **Type:** task — Shipped: calendar alarms (open-tab reminders).

### 05-imip-design

**Status:** resolved · **Type:** research — Answered: iMIP design.

### 06-attendee-organizer-model

**Status:** resolved · **Type:** task — Shipped: calendar attendee and organizer model.

### 07-send-invitations

**Status:** resolved · **Type:** task — Sent invitations (`method=REQUEST` / `CANCEL`).

### 08-receive-rsvp

**Status:** resolved · **Type:** task — Received invitations and RSVP.

### 09-invitation-edge-cases

**Status:** resolved · **Type:** task — Shipped: invitation edge cases (follow-up).
