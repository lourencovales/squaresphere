# 09: Invitation edge cases (follow-up)

**Type:** task
**Blocked by:** —
**Status:** open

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
