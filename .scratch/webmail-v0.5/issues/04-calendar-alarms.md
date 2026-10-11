# 04: Calendar alarms (open-tab reminders)

**Type:** task
**Blocked by:** 03
**Status:** resolved

**What to build:** parse `VALARM` from calendar events and fire browser
notifications for upcoming reminders while the app is open.

## Context

`internal/calendar` preserves `VALARM` only implicitly (the whole VEVENT is
retained as `raw` and cloned on encode), so alarms round-trip but are invisible
to the app. There is no notification code. The reference CalDAV server has no
scheduling/push, so reminders are a client-side concern.

## Scope

- **Parse `VALARM`** in `internal/calendar` for each `VEVENT`:
  - `ACTION` — only `DISPLAY` produces a reminder; others are ignored.
  - `TRIGGER` — a relative duration (`-PT15M`), optionally `RELATED=END`
    (relative to `DTEND`/`DURATION`), or an absolute `VALUE=DATE-TIME`. An
    unparseable trigger is skipped, not an error.
  - `DESCRIPTION` — the reminder text; fall back to the event summary.
  - Store as `[]Alarm` on `Event` (offset + absolute + description). Encoding is
    unchanged (alarms still ride on the retained `raw` component); the create/edit
    form does **not** set alarms in this ticket.
- **Attach to occurrences:** an occurrence's alarm fires at
  `occurrence.Start + offset` (or the absolute time, or relative to the end).
  A `RECURRENCE-ID` override carries its own alarms; otherwise it inherits the
  master's. Compute in the viewer's location.
- **Server:** when building the calendar page, collect pending alarms within a
  horizon (the next 24 hours) and expose them CSP-safely — a hidden list of
  elements with `data-at` (RFC3339), `data-title`, `data-description`, not an
  inline `<script>`, and not user HTML (values are auto-escaped text).
- **Client:** a new `static/calendar-alarms.js` (CSP `script-src 'self'`):
  - an "Enable reminders" control that calls `Notification.requestPermission()`;
  - schedules each pending alarm with a timer, fires `new Notification(...)`;
  - re-reads and reschedules after `htmx:after:swap` (the calendar pane swaps),
    cancelling stale timers;
  - degrades silently when `Notification` is unsupported or permission is denied
    (hide the control, schedule nothing).
- **A11y/i18n:** the control is a real button with a clear label; the reminder
  text is the alarm `DESCRIPTION` or the event title.

Out of scope: editing alarms in the form; background delivery without an open tab
(needs a service worker — the separate offline/PWA effort); snooze/dismiss
persistence.

## Tests

- `internal/calendar` unit tests: relative trigger (start and `RELATED=END`),
  absolute trigger, non-`DISPLAY` ignored, unparseable trigger skipped, override
  vs master alarm attachment across a recurrence.
- Server handler test: an event with a `VALARM` inside the horizon renders the
  hidden reminder element with the right `data-at`/`data-title`; one outside the
  horizon does not.
- Browser (`tools/browser-smoke`): a check that the calendar page carries the
  consent control and loads the script, and that with `Browser.grantPermissions`
  for notifications the control reports the granted state. Update the README
  expected counts.

## Verification

- `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` at the root.
- `cd tools/browser-smoke && go run ./cmd/smoke` green.
- Independent `reviewer` pass.
