# 05: iMIP design

**Type:** research
**Blocked by:** —
**Status:** resolved

**Deliverable:** [`docs/research/v0.5/imip-invitations.md`](../../../docs/research/v0.5/imip-invitations.md).

**Question:** pin the design for email-based calendar invitations (iMIP, RFC
6047) before implementation: the attendee/organizer model, the MIME structure
to send, and the reply/RSVP rules.

## Why

The reference CalDAV server has no `schedule-outbox`, so invitations must be
email ([`docs/research/v0.5/radicale-calendar-capabilities.md`](../../../docs/research/v0.5/radicale-calendar-capabilities.md)).
The app already has the pieces (a MIME writer in `internal/compose`, an SMTP
sender, send-as identities, and an incoming MIME parser), but the iCalendar
scheduling semantics need to be pinned first so the model, send, and
receive/RSVP tickets implement one coherent design.

## Deliverable

A short design note at `docs/research/v0.5/imip-invitations.md` that fixes:

- **Calendar model:** how `ORGANIZER`, `ATTENDEE` (`PARTSTAT`, `CN`, `ROLE`,
  `RSVP`, `CUTYPE`), and `SEQUENCE` are represented on `calendar.Event`, and how
  they survive the existing merge-on-edit path (ticket 01).
- **MIME structure:** the outgoing message for `method=REQUEST` / `CANCEL` /
  `REPLY` — which parts it carries (a human-readable `text/plain` plus a
  `text/calendar; method=...; component=VEVENT` part), whether it is
  `multipart/alternative` or an attachment, and the filename/subtype.
- **Identity mapping:** which identity supplies the `From` and the `ORGANIZER`
  address, and what happens when they differ.
- **`SEQUENCE`/`DTSTAMP`:** when a save bumps `SEQUENCE` (a change to a sent
  event) versus sends a fresh `REQUEST`.
- **Receive/RSVP rules:** how an incoming `REQUEST`/`REPLY`/`CANCEL` is
  recognised, how an attendee's RSVP maps to `PARTSTAT`, and how the organizer
  matches a `REPLY` to a stored event (UID, `SEQUENCE`).
- **Out of scope / risks:** delegation, recurring-instance invitations, iTIP
  `COUNTER`, and clients that ignore the calendar part.

## Verification

- The note cites the primary sources (RFC 6047, RFC 5546 iTIP, RFC 5545 iCalendar)
  for each rule it fixes.
- The subsequent tickets (`06`–`08`) can be written against it without re-deciding.
