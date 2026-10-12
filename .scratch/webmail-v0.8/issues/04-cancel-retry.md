# 04: Re-derivable removed-attendee CANCEL

**Type:** task
**Blocked by:** —
**Status:** resolved

The v0.5 ticket-07 review recorded a gap: when an organizer removes an attendee
and saves, the resource is written **before** the `CANCEL` mails go out. If a
per-removed-attendee `CANCEL` fails to send, a retry cannot re-derive it — the
removed attendees are already gone from the stored event, so there is nothing
left to compare against and those `CANCEL`s are lost. The remaining attendees'
state stays correct.

## Work

- Make the removed-attendee set **re-derivable** so a failed send can be retried.
  Options to weigh: send the `CANCEL`s before writing the resource (fails the
  other way — mail sent for a save that then fails); persist the pending
  `CANCEL`s alongside the event; or record the previous attendee set on the
  stored resource (an `X-` property, in the spirit of the per-attendee reply
  ledger from ticket 09).
- Whichever is chosen, a retry must resend **only** the outstanding `CANCEL`s,
  and a successful send must not be repeated.
- Keep the existing `SEQUENCE`/`DTSTAMP` rules intact (`calendar/newer-wins`;
  ADR-0013 for the invitation model).
- Extend the ticket-07 invite tests: a send failure on one removed attendee,
  then a retry, must deliver the missing `CANCEL` exactly once; a fully
  successful save must not send duplicates.

## Acceptance criteria

- A failed removed-attendee `CANCEL` is re-derivable and retryable.
- Exactly one `CANCEL` per removed attendee across save + retry.
- No `CANCEL` is sent for an attendee who was never removed.

## Verification

- Red-green tests around the failure-then-retry path; independent `reviewer`
  pass.

## Resolution

Commits `51fa354`, `a410f04`, `e415f35` and `9b76d50` on `v0.8-04`, merged into
`v0.8` (`b1c84a7`).

The outstanding set is stored on the resource as `X-WEBMAIL-CANCEL-PENDING`, one
address per property, written in the **same PUT** as the edit (so it is durable
before any mail leaves) and cleared **per attendee** as each `CANCEL` is
delivered. Ordering is send-then-clear, which bounds a crash to a duplicate
`CANCEL` — benign under RFC 5546 newer-wins — never a loss. The retry reads the
ledger from the stored body, and every write re-applies
`mergePendingCancels(priorPending, removed, currentAttendees)`, so an unrelated
edit, a later removal, an occurrence write or a whole-series delete can no longer
destroy it. The property never reaches the wire: `Event.component()` strips it on
every rebuild, pinned for REQUEST, CANCEL and REPLY.

The reviews earned their keep: the first pass found the ledger was destroyed by
the next write (the exact failure class this ticket exists to close), the second
found the delete path discarding it and the retry having no reachable
UI affordance, and the third caught a regression introduced while fixing the
second (a zero `saveResult` on send failure emptied the rendered retry form's
path, so the retry looped). That last one also exposed why the tests had missed
it — they hand-built retry requests — so the retry is now driven from the
rendered form's own hidden fields.

Independently reviewed, each fix re-verified; final verdict **OK**. Remaining
follow-ups (the editable retry form silently discarding edits, the occurrence-
delete affordance, and the retried clear-all `CANCEL` organizer identity) are
recorded in ticket 06.
