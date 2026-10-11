# 08: Receive invitations and RSVP

**Type:** task
**Blocked by:** 07
**Status:** resolved

**What to build:** recognise `text/calendar` parts in incoming mail, let an
attendee RSVP, and let an organizer apply an attendee's reply.

## Design

Implement design §5 of
[`docs/research/v0.5/imip-invitations.md`](../../../docs/research/v0.5/imip-invitations.md)
(and the approved decisions in its "Decisions taken" section). Key pins:

- **Keep calendar parts in the parser.** `internal/mailparse` currently drains
  `text/calendar` parts into `Attachments` without keeping the bytes. Expose
  them instead (e.g. `Message.Calendars []CalendarPart{Method, Component string;
  Data []byte}`), decoded like any text part (transfer-encoding + charset,
  bounded by `MaxPartBytes`). A `text/calendar` part **without** a `method`
  parameter is not iMIP and is ignored.
- **Who the user is:** correlate the `mailto:` `ORGANIZER`/`ATTENDEE` values
  against the user's send-as identities — never the RFC 5322 headers.
- **`REQUEST` (user is an attendee):** **prompt** — do not write anything to the
  calendar on arrival. Render Accept / Tentative / Decline; the choice sends a
  `method=REPLY` (from the attendee identity, to the organizer) and updates the
  user's stored copy (creating it if absent) with that `PARTSTAT`.
- **`REPLY` (user is the organizer):** **require confirmation** — show the
  proposed `PARTSTAT` change and apply only on confirm. Match by `UID`, apply
  newer-wins on `SEQUENCE`/`DTSTAMP` (§5.4), update only the addressed attendee,
  and **merge unmodelled attendee parameters by cal-address** when rewriting the
  attendee (ticket-06 review note: delegation/MEMBER/DIR/LANGUAGE are otherwise
  dropped).
- **`CANCEL` (user is an attendee):** only when the `CANCEL`'s `SEQUENCE` ≥ the
  stored one; prompt to remove/mark cancelled (an unknown `UID` is logged and
  ignored).

## UI / wiring

- In the message view, when a message carries an iMIP part, render a banner: for
  a `REQUEST` the Accept/Tentative/Decline controls; for a `REPLY` (organizer) a
  confirmation showing the attendee and proposed status; for a `CANCEL` the
  remove/cancel action. Keep the plain message body above it unchanged.
- RSVP/confirm posts are CSRF-protected like the other mutations and re-render
  the message pane.

## Tests

- `internal/mailparse`: a `multipart/alternative` message with a
  `text/calendar; method=REQUEST` part exposes it with its bytes, method and
  component; a `text/calendar` part with no `method` is ignored; a
  quoted-printable calendar part is decoded.
- `internal/server`: a `REQUEST` message renders the RSVP prompt and writes
  nothing; Accept sends a `REPLY` with `PARTSTAT=ACCEPTED` and stores the event;
  a `REPLY` renders a confirmation and only mutates on confirm, newer-wins
  (older `SEQUENCE` ignored); a `CANCEL` below the stored `SEQUENCE` is ignored;
  address correlation uses identities, not headers.
- Browser: a check that an invitation message shows the RSVP controls (extend
  the smoke or diag; the Go tests cover the wire format).

## Verification

- `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` (incl.
  `tests/integration`), `cd tools/browser-smoke && go run ./cmd/smoke`.
- Independent `reviewer` pass.

## Review findings (round 1)

**P1 (blocking) — a newer `REQUEST` never refreshes the stored copy.**
`storeAttendeeResponse` only calls `ApplyAttendeePartStat` on the stored raw
event, so on a reschedule (REQUEST `SEQUENCE` 1 with new times) the attendee's
stored copy keeps the old times and only its `PARTSTAT` changes, even though the
banner showed the new time and the user responded to it. Design §5.3 pins
"newer-wins: replace stored ORGANIZER/ATTENDEE/SEQUENCE/times from the message,
but preserve the user's own PARTSTAT". Fix: on the stored branch, rebuild the
master from `inv.master` (the invitation's VEVENT) with the chosen `PARTSTAT`
applied and PUT it to the **stored path**, so times/organizer/attendees/SEQUENCE
update and the user's status is set. Add a pinning test: accept seq-0, then a
reschedule arrives, accept again → the stored copy shows the new time.

P2s:

- **Truncation swallowed:** a cap-truncated calendar part is dropped silently —
  OR the calendar-part truncation into `Message.Truncated`/`Errors` (and/or log
  in `parseInvitation`).
- **Multi-`ATTENDEE` REPLY:** applies only the first; log when a non-conformant
  REPLY carries more than one.
- **`CUTYPE=GROUP`:** `findAttendee` matches a group carrying the user's
  address; skip `CUTYPE:GROUP` (design §5.2 matches individual mailboxes only).
- **Duplicate-UID fallback:** `storeAttendeeResponse`'s create-at-`calendars[0]`
  fallback (when the stored copy exists but the user is not a stored attendee)
  can duplicate the resource; log that branch.

Deferred (follow-up ticket): `DTSTAMP` tie-break for equal-`SEQUENCE` replies.

## Out of scope

Delegation; per-instance (RECURRENCE-ID) invitations; `COUNTER`; S/MIME.
