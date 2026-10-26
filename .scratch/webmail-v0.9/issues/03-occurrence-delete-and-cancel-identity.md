# 03: Occurrence-delete retry affordance and clear-all CANCEL identity

**Type:** task
**Blocked by:** —
**Status:** resolved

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

Commits `bd46111` (the code) and `1db493b` (this resolution) on `v0.9`.

**Part A.** Reproduced first: with an owed removal `CANCEL` in the ledger and a
failing sender, an occurrence delete rendered the ordinary agenda ("Event
deleted.") and offered no control that could flush the `CANCEL` — only a later
whole-series delete would. The occurrence path now flushes the ledger after
writing the `STATUS:CANCELLED` override; on failure it re-renders
`calendar-occurrence-retry`, a read-only form whose controls are
(**Retry cancellation**) and a dismiss **Cancel** button; the retry re-runs the
occurrence delete. The form carries only
`csrf_token`, `path`, `uid`, `scope=occurrence` and `recurrence_id` as hidden
fields, so the retry is scoped to the occurrence and can never turn into the
whole-series delete the user did not ask for.

**Part B.** Ledger encoding: still one `X-WEBMAIL-CANCEL-PENDING` property per
removed attendee (value = cal-address), now carrying two X- parameters —
`X-WEBMAIL-CANCEL-ORGANIZER` (the CANCEL's ORGANIZER cal-address) and
`X-WEBMAIL-CANCEL-ORGANIZER-CN` (its display name). The retry resolves the
`From` identity through `organizerIdentity` from that recorded organizer, which
is exactly what the first attempt did, so the retried clear-all `CANCEL` carries
the same `ORGANIZER` (including `CN`) and `From` (address and display name).
The organizer recorded is the stored master's organizer — the one
`sendUpdateInvitations` puts on the first attempt's `CANCEL` and from which it
derives `From`.

**Backward compatibility.** A v0.8 address-only ledger still reads: the missing
parameters decode to an empty `Organizer`, and the retry falls back to the
stored master's organizer (or a synthesized identity) — the old behaviour. So a
ledger written by a v0.8 build is not corrupted, but it cannot recover an
identity the old encoding never recorded.

**Tests.** `TestCalendarOccurrenceDeleteSurfacesCancelRetry` (Part A; drives the
retry from the rendered form's own hidden fields, asserts exactly one `CANCEL`
and that the series resource is untouched).
`TestCalendarClearAllRetryKeepsSendAsIdentity` (Part B; compares the retried
`CANCEL`'s `ORGANIZER`+`CN` and `From` to the first attempt's, using a non-account
send-as identity). `TestPendingCancelsRoundTrip` extended to pin the parameter
round-trip and the v0.8 shape. Existing exactly-once and
never-cancelled-a-non-removed-attendee tests still pass unchanged.

**Recorded, not changed:** an event that carries attendees but no `ORGANIZER`
(invalid per RFC 5545, so only an import) sends its first-attempt `CANCEL` with
the synthesized send-as `ORGANIZER` but derives `From` from the (empty) stored
organizer, i.e. the account — the first attempt is itself inconsistent. The
ledger records the stored organizer, so such a retry keeps the old behaviour
rather than reproducing that inconsistency. Degenerate and out of scope.
