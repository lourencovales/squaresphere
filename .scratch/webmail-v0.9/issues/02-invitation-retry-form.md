# 02: Invitation retry is an unambiguous, non-editable action

**Type:** task
**Blocked by:** —
**Status:** open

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

_(pending)_
