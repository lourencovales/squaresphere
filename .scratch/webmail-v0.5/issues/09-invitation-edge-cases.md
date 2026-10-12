# 09: Invitation edge cases (follow-up)

**Type:** task
**Blocked by:** —
**Status:** resolved

Deferred out of ticket 08; both are small hardening items the ticket-08 reviews
recorded. Neither blocks v0.5.

## Items

1. **`DTSTAMP` tie-break for equal-`SEQUENCE` replies.** Design §5.4's
   newer-wins rule breaks a tie between two messages with the same
   `UID`/`RECURRENCE-ID`/`SEQUENCE` on `DTSTAMP` (latest wins). v1 compares only
   `SEQUENCE`, so at equal `SEQUENCE` it is last-applied-wins. Add the `DTSTAMP`
   comparison to the organizer-side REPLY path (`internal/server/invitation.go`,
   `applyReply`) and the CANCEL gate.
2. **Stale-`REQUEST` gate on the attendee side.** `storeAttendeeResponse`
   rebuilds the stored copy from the invitation without comparing
   `inv.master.Sequence` against the stored revision (unlike the REPLY path's
   gate). A re-delivered *older* `REQUEST` could roll the stored copy back if
   the user clicks its banner. Compare the sequences and ignore an older
   revision (or warn), matching the REPLY/CANCEL staleness gates.

## Verification

- Unit tests: an equal-`SEQUENCE` REPLY applies only when its `DTSTAMP` is
  newer; an older `SEQUENCE` REQUEST is ignored.
- `gofmt`/`build`/`vet`/`test`; independent `reviewer` pass.

## Resolution

- **`DTSTAMP` tie-break.** Added `Event.DTStamp` (parsed, round-tripped) and
  `Event.Newer` (RFC 5546 §2.1.5: higher `SEQUENCE`, else later `DTSTAMP`). The
  CANCEL and REQUEST gates call `staleRevision`, which uses the tie-break only
  when both sides carry a stamp and otherwise falls back to `SEQUENCE` (a missing
  stamp cannot prove staleness).
- **REPLY revision ledger is per attendee.** An applied REPLY records its
  `SEQUENCE`/`DTSTAMP` on that attendee's `ATTENDEE` line
  (`X-WEBMAIL-RESP-SEQ`/`X-WEBMAIL-RESP-DTSTAMP`) and the REPLY gate uses
  `calendar.ReplySuperseded`, which compares the reply against the attendee's own
  record plus the master `SEQUENCE`. A review found the first version's single
  master stamp could drop a delayed *first* reply from another attendee; the
  per-attendee record closes that.
- **Stale-`REQUEST` gate.** `storeAttendeeResponse` returns `errStaleInvitation`
  (and sends no REPLY) when the stored copy obsoletes the incoming `REQUEST`.
- Tests: `TestEventNewerRevision`, `TestDTStampRoundTrips`,
  `TestAttendeeResponseRevisionRoundTrip`, `TestReplySuperseded`,
  `TestStaleRevision`, `TestInvitationReplyRecordsAppliedRevision`,
  `TestInvitationReplyRecordsRevisionPerAttendee`,
  `TestInvitationCancelEqualSequenceTieBreaksOnDTStamp`,
  `TestInvitationStaleRequestIgnored`.
- Known limitation: a whole-event UI edit rebuilds the `ATTENDEE` lines and so
  resets the reply ledger; a later out-of-order reply is then applied rather than
  rejected (a benign last-applied-wins, never a wrong-direction drop). Noted in
  `internal/calendar/event.go`; tracked with the ADR-0013 parameter-drop.
