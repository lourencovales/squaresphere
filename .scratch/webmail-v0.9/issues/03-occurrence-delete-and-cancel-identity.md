# 03: Occurrence-delete retry affordance and clear-all CANCEL identity

**Type:** task
**Blocked by:** —
**Status:** open

Two recorded v0.8 residuals about deletion and the cancel ledger.

## Part A — occurrence-level delete surfaces no retry affordance

An occurrence-level delete writes a `STATUS:CANCELLED` override and **preserves**
the removal-`CANCEL` ledger, but when the send fails there is no UI path back:
only a later whole-series delete flushes it. A whole-series delete got a retry
affordance (`deleteRetryForm`); the occurrence path did not. Give the occurrence
delete the same reachable retry, without turning it into a silent whole-series
delete.

Reproduce first: cancel one occurrence with SMTP failing, then confirm from the
rendered page whether any control can retry that `CANCEL`.

## Part B — retried clear-all CANCEL can differ from the first attempt

When a clear-all save removes the last attendees, the outstanding `CANCEL`s are
flushed by `resendPendingCancels` (`internal/server/calendar_invite.go`). Because
the ledger stores **only an address**, the retry:

- can carry a different `ORGANIZER` and `From` than the first attempt when a
  non-account send-as identity was used, and
- omits the display name (`CN`).

The first attempt resolves the identity through `organizerIdentity`; the retry
re-derives what it can. Closing this needs a **ledger-encoding change** so the
retry sends what the first attempt would have sent — for example storing the
identity (or enough of it) alongside the pending address, stated explicitly in
the resolution. Keep the encoding backward-compatible with a ledger written by a
v0.8 build if cheap to do; if not, say so and justify it.

## Acceptance criteria

- An occurrence-level delete whose `CANCEL` failed is retryable from the rendered
  page, and retrying does not delete the series.
- A retried clear-all `CANCEL` carries the same `ORGANIZER` and `From` as the
  first attempt, including the `CN`.
- Exactly one `CANCEL` per removed attendee across the failed attempt and the
  retry; no `CANCEL` for an attendee who was never removed.
- The ledger property still never reaches the wire.

## Verification

- Red-green tests around failure → retry for both parts; the occurrence-delete
  test must drive retry from the **rendered** form.
- Independent `reviewer` pass.

## Resolution

_(pending)_
