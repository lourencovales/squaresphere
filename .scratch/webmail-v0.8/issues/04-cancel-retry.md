# 04: Re-derivable removed-attendee CANCEL

**Type:** task
**Blocked by:** —
**Status:** open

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
