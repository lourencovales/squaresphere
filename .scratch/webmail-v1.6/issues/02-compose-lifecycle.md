# 02: Compose completion and draft recovery

**Type:** task
**Status:** resolved

## Work

After a successful send, replace the editable form with a clear completion view offering appropriate next actions and preventing accidental resubmission. Make the existing saved draft discoverable and resumable, with an explicit discard path. Investigate and test the existing draft representation, including attachments; preserve recipient, subject, body, format, identity, reply headers, and attachments where the current representation supports them. Use HTTP/template route tests; no fake client-side queue.

## Acceptance

- Successful Send leaves a non-editable confirmation with working next actions and cannot be resent by clicking the old form.
- A saved draft can be resumed with user-visible content restored; Discard is explicit and confirmed.
- Starting a new compose when no draft exists is unchanged.
- Draft and discard failures preserve user content and show an actionable error.
- Full-page and htmx flows work; focused tests and full Go gate pass.

## Evidence

Reviewed in two passes against commits `2005845` and `66d6b28`; the independent
reviewer returned PASS after the review fixes (the form is preserved on a failed
or empty resume, and the request budget accounts for base64-encoded resumed
attachments without raising the message cap). Compose now renders a sent
completion view and a discoverable/resumable/discardable saved draft. Focused
tests (`TestComposeOffersSavedDraft`, `TestComposeWithoutDraftIsUnchanged`,
`TestComposeResumeRestoresDraft`, `TestComposeResumeFailureKeepsTheForm`,
`TestComposeDraftDiscardIsConfirmed`, `TestComposeDraftDiscardDeletes`,
`TestComposeDraftRoundTripCarriesAttachments`,
`TestComposeDraftResumedAttachmentNearCapFitsTransport`,
`TestComposeDraftCarriedAttachmentCountsTowardCap`,
`TestComposeSendFilesSentCopy`, `TestComposeSendSentCopyFailureIsRecoverable`)
are green; the full Go gate passed.
