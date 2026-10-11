# Webmail v0.5 release notes

Fifth tagged release: **calendar depth, calendar alarms, and email-based
invitations (iMIP)** — plus the two v0.4.1 bug fixes (first released here) and a
versioned browser smoke harness. No schema change and no new configuration key.

Deployment is documented in [`docs/deployment.md`](deployment.md); the plan of
record is [`docs/BLUEPRINT.md`](BLUEPRINT.md). The v0.4 baseline is
[`docs/release-notes-v0.4.md`](release-notes-v0.4.md). The invitation design is
[`docs/research/v0.5/imip-invitations.md`](research/v0.5/imip-invitations.md)
and the server-capability check is
[`docs/research/v0.5/radicale-calendar-capabilities.md`](research/v0.5/radicale-calendar-capabilities.md);
the decision is [ADR-0013](adr/0013-imip-invitations.md).

## What shipped

### v0.4.1 bug fixes (first released here)

- **Stale mailbox after a restart.** The realtime long poll now reconciles the
  watched folder once when its IDLE watcher **starts**, then answers immediately
  with out-of-band swaps if the cache changed. Mail delivered while no watcher
  was live — during a restart or an external expunge — appears without waiting
  for the next new message. The reconcile is skipped while a compose form is
  open, and it runs once per watcher start (not per arm) so it cannot hot-loop.
- **Sandboxed HTML message height.** A `sandbox=""` iframe has an opaque origin,
  so `message-frame.js` cannot read it to auto-fit. The body is now sized by CSS
  (`.message-body.message-html`, a viewport-relative height the frame scrolls
  within) instead of falling back to the browser-default ~150px box.

### Calendar views

- Day, week, and month views alongside the existing agenda, sharing one
  window → expand → place pipeline. The month view is a fixed 6×7 grid with
  Monday-first weeks and local-midnight boundaries, so a DST-transition day is
  its true 23h/25h. Navigation (Prev / Today / Next and a view selector) carries
  `view` and `date` in the URL (bookmarkable), and clicking a day cell opens the
  create form prefilled with that date.

### Calendar alarms

- `VALARM` (`ACTION:DISPLAY`) is parsed — relative triggers (including
  `RELATED=END`), absolute triggers, and a description fallback — and the alarms
  due in the next 24 hours are shown as **open-tab browser notifications** behind
  a consent control. A `RECURRENCE-ID` override's own alarms replace the
  master's.

### Invitations (iMIP, email-based)

- The reference CalDAV server has no `schedule-outbox`, so invitations are
  email. Scheduling an event with attendees sends a `text/calendar;
  method=REQUEST` part — a **disposition-less** part inside
  `multipart/alternative` with a `text/plain` fallback, the form Outlook accepts
  as iMIP (not an attachment) — through the existing SMTP path. The organizer is
  the chosen send-as identity; a significant change (time, recurrence, location,
  attendee list) bumps `SEQUENCE` and resends, removing an attendee sends that
  attendee a `CANCEL`, and deleting the series sends `CANCEL`
  (`STATUS:CANCELLED`).
- **Receiving:** an incoming `text/calendar` part is recognised in the message
  view. An attendee sees an Accept / Tentative / Decline prompt and **nothing is
  written until they choose**; the choice sends `method=REPLY` and stores the
  event with the chosen `PARTSTAT`. An organizer sees an attendee's reply as a
  **confirmation** and applies the status only on confirm.
- Addresses are correlated against send-as identities, never the RFC 5322
  headers.
- **Series-edit fix:** a whole-series edit now merges the form's changes onto the
  parsed master instead of rebuilding it, so authored `EXDATE`/`RDATE`/`STATUS`
  and unmodelled properties such as `ORGANIZER` survive.

### Browser smoke harness (repo tooling)

- The out-of-repo probe is now the **nested Go module** `tools/browser-smoke/`
  (`cmd/smoke` is the pass/fail gate, `cmd/diag` the diagnostic one). A nested
  module is excluded from the parent build, so the main module still has **no**
  browser dependency, `go test ./...` stays hermetic, and CI is unchanged. Run
  on demand with a dev app; see
  [`tools/browser-smoke/README.md`](../tools/browser-smoke/README.md).

## Health and verification

- `gofmt -l .` clean; `go build ./...`, `go vet ./...`, `go test ./...` (unit +
  `tests/integration`) green.
- Browser harness: `cmd/smoke` 16 PASS / 1 SKIP (`FRAME-REBIND` is the expected
  opaque-origin skip); `cmd/diag` all PASS.
- Every ticket was independently reviewed by a different model; the two blocking
  findings raised (a realtime-poll hot loop; an attendee's stored copy not
  refreshing on a reschedule) were fixed and re-verified.

## Known limitations

Recorded in the documents that own them; none is a silent omission.

- **Invitations are unsigned.** [RFC 6047] requires S/MIME authentication, which
  this app cannot do, so an invitation is only as trustworthy as the mail. An
  organizer's reply requires confirmation, and only identity-matched addresses
  are honoured ([ADR-0013](adr/0013-imip-invitations.md), design §6).
- **Delegation, per-instance (`RECURRENCE-ID`) invitations, iTIP `COUNTER`, and
  S/MIME** are out of scope for this release.
- **Removed-attendee `CANCEL` retry.** Because the resource is written before the
  mail is sent, an update whose per-removed-attendee `CANCEL` fails cannot
  re-derive those `CANCEL`s from a retry (the removed attendees are already gone
  from the stored event). The remaining attendees' state stays correct.
- **Calendar `CANCEL` removes the stored event** on the attendee side (there is
  no "mark `STATUS:CANCELLED`" option).
- **Alarms need an open tab.** Background delivery needs a service worker
  (offline/PWA), which is not in this release.
- **No hour grid, drag/resize, or sharing/ACLs.** Month/week are list-in-cell
  grids. Sharing and per-calendar ACLs are **not buildable against the reference
  server** (no DAV `access-control`); they are an operator/config concern, not a
  client feature.
- **Deferred to a follow-up (ticket 09):** the `DTSTAMP` tie-break for
  equal-`SEQUENCE` replies, and a stale-`REQUEST` gate on the attendee side.

## Upgrade notes

### Migrations

None. v0.5 has no schema change.

### Configuration

None. v0.5 adds no configuration key; invitations use the existing send-as
identities and SMTP settings.

### Rollback

The changes are confined to the calendar model/handlers, the MIME writer, the
incoming parser, templates and static JS. Reverting the release commits restores
v0.4 behaviour; there is no data migration to reverse. Calendar data lives on
the CalDAV server, so events created under v0.5 remain readable.
