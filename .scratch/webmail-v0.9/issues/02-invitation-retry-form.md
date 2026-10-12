# 02: Invitation retry is an unambiguous, non-editable action

**Type:** task
**Blocked by:** —
**Status:** resolved

## Context

When an event saves but the invitation mail fails, the handler re-renders the
event form with `InviteRetry` set (`internal/server/calendar.go`, the
`errInvitationSend` branch) so the user can try the send again. On the next
submit, `form.InviteRetry` short-circuits into `resendStoredInvitation`
(`internal/server/calendar_invite.go`), which resends the invitation **already
stored** and ignores every submitted field — by design, since a retry must be
idempotent and must not bump the revision.

The problem is the template: `templates/partials/calendar.html` renders the full
editable form (title, calendar, dates, attendees) with a **"Save changes"**
button, and only a hidden `invite_retry` input distinguishes it. A user who
edits the title and presses *Save changes* gets the edits silently discarded
and the invitation resent — a data-loss trap. The v0.8 release notes record this
as a known residual: *"the fix is a template change (a distinct retry control,
or disabled fields)."*

## Work

- Make the retry state **visually and behaviourally distinct from editing**.
  Either render a read-only confirmation panel that explains the invite mail
  could not be sent and offers a single **"Retry sending invitation"** submit
  carrying only `path`, `uid`, `csrf_token` and `invite_retry`; or keep the
  fields but render them disabled with an explicit note that retrying ignores
  them. Prefer the panel: it cannot be mistaken for an editor, and it removes
  the discard path entirely rather than documenting it.
- Preserve the existing **delete-retry** variant (`DeleteRetry`, built by
  `deleteRetryForm`): the delete control must remain reachable on its own
  affordance, and its meaning must not be collapsed into the invite retry.
- Keep the retry idempotent — it must still resend the stored invitation at the
  stored `SEQUENCE` and must not bump the revision.
- Keep the save-error path's ability to retry a save that *did* fail before
  writing (that path re-renders editable fields legitimately and must stay
  editable).

## Acceptance criteria

- A rendered invite-retry page presents no control that accepts edits and then
  discards them.
- Submitting the retry resends the stored invitation with the stored `SEQUENCE`
  and does not create a duplicate event.
- The delete-retry affordance still works and is still distinguishable.
- A save that failed *before* writing still renders an editable form.

## Verification

- Red-green test driven from the **rendered form's own hidden fields** (the v0.8
  review showed hand-built requests hid a regression here), asserting an edit
  cannot be silently dropped.
- Independent `reviewer` pass.

## Resolution

Commits `25ac222` (the panel) and `8ceb84b` (trigger-neutral copy) on `v0.9`; a
follow-up commit in the same effort documents the `InviteRetry` field's two
triggers and resolves this ticket.

When `InviteRetry` is set and `DeleteRetry` is not, `calendar-form` now
delegates to a new `calendar-invite-retry` template: a form carrying only
`csrf_token`, `path`, `uid` and `invite_retry`, one **Retry sending** submit and a
Cancel control. No editable field and no Save button exists in that state, so
there is no edit a submit could discard — a submission goes straight to
`resendStoredInvitation`, which reads only `path`. The
`and .Form.InviteRetry (not .Form.DeleteRetry)` guard keeps the delete-retry
variant on the editable branch (Save hidden, Delete reachable) and leaves a save
that failed *before* the write editable.

The panel copy is deliberately **trigger-neutral** ("Message not sent",
"Retrying sends the message that could not be delivered."): the same flag covers
both a failed invitation send and an owed removal `CANCEL`, and the page's error
line names the specific reason. Review caught the first cut's copy naming an
invitation, which would have been wrong on the cancellation path; the assertions
now pin the neutral copy and the specific reason separately.

**Recorded, not changed:** on a *partial* send failure the retry re-sends to all
stored attendees rather than only those whose delivery failed. That is
pre-existing retry semantics and is out of scope here.

Independently reviewed twice (the P2 fixed and re-verified); final verdict
**OK**.
