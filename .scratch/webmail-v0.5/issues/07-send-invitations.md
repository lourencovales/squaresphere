# 07: Send invitations (`method=REQUEST` / `CANCEL`)

**Type:** task
**Blocked by:** 06
**Status:** claimed

**What to build:** let a user schedule an event with attendees and have the
webmail email the invitation through the existing SMTP path.

## Design

Implement design §2 (MIME), §3 (identity), §4 (`SEQUENCE`/`DTSTAMP`) of
[`docs/research/v0.5/imip-invitations.md`](../../../docs/research/v0.5/imip-invitations.md).
Read §0 and §1 too. Key pins:

- **MIME:** a **disposition-less `text/calendar; method=…; component=vevent;
  charset=utf-8`** part as the last part of a `multipart/alternative` with a
  `text/plain` fallback (the form Outlook accepts as iMIP; **not** an
  attachment). When attachments are present, wrap that alternative in
  `multipart/mixed`. Set the top-level `Content-Class:
  urn:content-classes:calendarmessage` hint.
- **iTIP encode:** `calendar.Encode` deliberately drops `METHOD`, so add a
  separate encode path (or an `Encode` option) that sets `CALSCALE`/`METHOD` at
  the VCALENDAR level and stamps a **fresh `DTSTAMP`** per message, keeping
  referenced `VTIMEZONE`s. Assert (unit test) that `go-message`'s inline writer
  emits the `method`/`component` Content-Type parameters — design §2.4 open
  question.
- **Identity:** the chosen send-as identity supplies `From`
  (`DisplayName <Address>`) and `ORGANIZER` (`mailto:` + the same `Address`,
  `CN` = `DisplayName`); `Reply-To` = the identity's `Reply-To` else the
  organizer address. Persist the organizer on the event when it is created.
- **`SEQUENCE`/`DTSTAMP`:** bump `SEQUENCE` per design §4.1 (trigger-property /
  attendee-list / `LOCATION` change, and `CANCEL`); never on a save that sends
  no mail. `DTSTAMP` fresh per outgoing message.
- **Partial sends:** write the DAV resource first, then send; on SMTP failure
  surface the error and allow a retry with the same `SEQUENCE`.

## UI / wiring

- The event form gains an **attendees** input (comma/space-separated email
  addresses) and shows the organizer identity (the user's send-as identity).
  Keep attendees optional: an event with no attendees stays a personal event
  and sends nothing.
- On save of an event with attendees (create or a significant change), send
  `method=REQUEST` to each attendee. On delete/cancel of a scheduled event, send
  `method=CANCEL` to the affected attendees with a bumped `SEQUENCE` and
  `STATUS:CANCELLED`.
- `saveOccurrence` (single-occurrence edit) is out of scope for invitations
  (design §6) — do not send per-instance messages.

## Tests

- `internal/compose`: a message with `CalendarPart` renders the calendar part
  inside `multipart/alternative` with no `Content-Disposition` and the
  `method`/`component` params; with an attachment, the alternative is wrapped in
  `multipart/mixed`; a message without `CalendarPart` is byte-for-byte unchanged.
- `internal/calendar`: the iTIP encode sets `METHOD`/`CALSCALE` and a fresh
  `DTSTAMP`; the `SEQUENCE` bump helper follows §4.1.
- `internal/server`: saving an event with attendees sends one `REQUEST` per
  attendee through the SMTP seam (fake), with the right `ORGANIZER`/`ATTENDEE`
  and a `text/calendar` part; an event with no attendees sends nothing; a
  significant change bumps `SEQUENCE` and resends; a cancel sends `CANCEL`.
- Browser: a check that the event form exposes the attendees field (extend the
  existing calendar check); the actual mail send is Go-tested, not browser-tested.

## Verification

- `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` (incl.
  `tests/integration`), `cd tools/browser-smoke && go run ./cmd/smoke`.
- Independent `reviewer` pass.

## Out of scope

Receive/RSVP (ticket 08); delegation; per-instance invitations; S/MIME.
