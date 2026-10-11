# Invitations are email-based (iMIP), not CalDAV scheduling

Calendar invitations are carried as `text/calendar` MIME parts over the existing
SMTP/IMAP path (iMIP, [RFC 6047]) rather than through CalDAV server-side
scheduling, because the CalDAV server the app targets exposes none. The webmail
acts as a minimal CUA: it sends `REQUEST`/`CANCEL` and processes `REPLY`.

## Context

The reference DAV server (Radicale) advertises `DAV: 1, 2, 3, calendar-access,
addressbook` but **no** `schedule-inbox-URL`/`schedule-outbox-URL`, no
`access-control` (ACL), no calendar-proxy, and no `calendarserver-sharing`
([`docs/research/v0.5/radicale-calendar-capabilities.md`](../research/v0.5/radicale-calendar-capabilities.md)).
So there is no server-side scheduling to drive and no server-side ACL to manage.
The app already has the pieces a client-side implementation needs: a MIME writer
(`internal/compose`), an SMTP sender (`internal/smtp`), send-as identities, and
an incoming MIME parser (`internal/mailparse`).

## Decision

- **Send** `method=REQUEST`/`CANCEL` as an iTIP ([RFC 5546]) message — a
  **disposition-less `text/calendar` part inside `multipart/alternative`**, with a `text/plain` fallback — not an
  attachment, because Outlook treats an attachment-dispositioned `text/calendar`
  part as a plain file rather than an invitation. The full rules (MIME, identity
  mapping, `SEQUENCE` bumps, `DTSTAMP`) are pinned in
  [`docs/research/v0.5/imip-invitations.md`](../research/v0.5/imip-invitations.md).
- **Receive** `REQUEST`/`CANCEL`/`REPLY` from the `text/calendar` part, matched to
  the user's send-as identities by `mailto:` address — never the RFC 5322
  headers.
- **Prompt, don't auto-apply.** An incoming `REQUEST` writes nothing until the
  attendee chooses Accept/Tentative/Decline; an organizer's `REPLY` shows the
  proposed `PARTSTAT` and is applied only on confirmation.
- **No S/MIME.** [RFC 6047] says authentication MUST use S/MIME; we cannot sign
  or verify, so an invitation is only as trustworthy as the mail. This is a
  documented, accepted gap, mitigated by identity correlation and the
  confirmation step.

## Consequences

- Scheduling works against any IMAP/SMTP stack, not just a DAV scheduler.
- Delegation, per-instance (`RECURRENCE-ID`) invitations, iTIP `COUNTER`, and
  S/MIME are out of scope. Unmodelled *properties* survive on the raw component,
  but a parameter on the `ORGANIZER`/`ATTENDEE` lines the model rebuilds
  (`DELEGATED-FROM`/`DELEGATED-TO`/`SENT-BY`/`MEMBER`/`DIR`/`LANGUAGE`) is
  dropped on re-encode; the organizer-side `REPLY` path merges them by
  cal-address but the send/attendee paths do not.
- Sharing/ACLs are not buildable against this server and are dropped from the
  roadmap; they are an operator/config concern, not a client feature.

[RFC 6047]: https://www.rfc-editor.org/rfc/rfc6047.txt
[RFC 5546]: https://www.rfc-editor.org/rfc/rfc5546.txt
