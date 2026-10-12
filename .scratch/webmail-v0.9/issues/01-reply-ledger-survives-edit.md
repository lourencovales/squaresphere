# 01: Reply ledger survives a whole-event edit

**Type:** task
**Blocked by:** —
**Status:** resolved

## Context

v0.5 ticket 09 added a **per-attendee reply ledger** so that a late,
out-of-order `REPLY` is detected and rejected instead of overwriting a newer
decision. The ledger is stored on the resource as two `ATTENDEE` parameters,
`X-WEBMAIL-RESP-SEQ` and `X-WEBMAIL-RESP-DTSTAMP`, written by
`storeAttendeeResponse` (`internal/server/invitation.go`) through
`calendar.SetAttendeeResponseRevision`, and read back by
`AttendeeResponseRevision` / `ReplySuperseded`
(`internal/calendar/reply.go`).

`Event.component()` rebuilds every `ATTENDEE` property from the model's
`Attendee` fields, and the model does not carry those parameters — the drop is
documented in a comment near `internal/calendar/event.go:589`. So **any write
that rebuilds the resource — an ordinary event edit — destroys the ledger.** A
late `REPLY` arriving after such an edit has nothing to compare against and is
applied instead of rejected, which is exactly the failure ticket 09 existed to
prevent. The v0.8 CANCEL ticket found and fixed this same class of loss for its
own ledger; this is the remaining instance.

## Work

- Make the ledger **survive every write path that rebuilds the resource**, using
  the precedent set by `X-WEBMAIL-CANCEL-PENDING` in v0.8 ticket 04: read the
  stored body's ledger before the write and re-apply it onto the rebuilt
  component, per attendee.
- Cover **all** rebuild paths, not just the whole-event edit — the v0.8 review
  found occurrence writes (`saveOccurrence` / `cancelOccurrence`) and the
  whole-series delete each destroyed the analogous cancel ledger. Check the
  entry points in `internal/calendar/event.go` and the merge helpers in
  `internal/calendar/reply.go` and state in the resolution which paths you
  verified.
- Keep the property **off the wire**: `Event.component()` must strip it on every
  rebuild, pinned for `REQUEST`, `CANCEL` and `REPLY`. A ledger address that is
  no longer an attendee must not resurrect a stale entry.
- Do not change the `SEQUENCE`/`DTSTAMP` newer-wins rules, and do not alter the
  wire format of `REPLY`.

## Acceptance criteria

- The reply ledger survives a whole-event edit, an occurrence write, and a
  series delete.
- After an edit, a `REPLY` for a superseded revision is still rejected, and a
  newer one is still applied.
- Neither ledger property ever appears in an outgoing `REQUEST`, `CANCEL` or
  `REPLY` body.

## Verification

- Red-green tests: write a ledger → edit the event → assert the ledger is
  present and a superseded `REPLY` is rejected. Include a test that drives the
  path from the stored body rather than hand-building the component, so it
  cannot pass by construction.
- Independent `reviewer` pass.

## Resolution

Commits `ade99c1` (the fix) and `a68fb70` (the second write path) on `v0.9`.

`calendar.ReapplyAttendeeResponseRevisions(prior, cal, uid)` copies the stored
`X-WEBMAIL-RESP-SEQ` / `-DTSTAMP` ledger from the prior body's master onto the
matching rebuilt `ATTENDEE` lines, per cal-address, and is applied on every
model-rebuilding write: the whole-event edit and the occurrence save/cancel
(through `putEventsPendingCancels`, the seam those paths share) and the
stored-copy rebuild in `storeAttendeeResponse`, which bypasses that seam.
`createEvent` writes a brand-new resource, so there is no prior ledger to keep;
the series-delete path performs no rebuild write and so preserves the ledger by
construction. `Event.component()` still strips both properties on every rebuild,
so they never reach the wire — pinned for `REQUEST`, `CANCEL` and `REPLY`.

The review earned its keep: it rejected the first commit's claim that the seam
was the *only* model-rebuilding write, and found `storeAttendeeResponse`'s
stored-copy branch dropping the ledger — reachable when one address is both
organizer and attendee on the same UID. A second pass fixed that branch, added
`TestStoreAttendeeResponseKeepsReplyLedger` (confirmed red before the fix), and
corrected the helper's contract comment.

Independently reviewed twice (findings fixed and re-verified); final verdict
**OK**.
