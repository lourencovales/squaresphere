# 08: Raw internal error text reaches a page, and the gate cannot see this shape

**Status:** resolved
**Type:** task
**Lane:** B — audit lane 2 (server-auth) finding 2.
The whole-repo audit's report is not carried on `main`; the finding is restated
under **Brief**.
**Report finding:** 8 (must fix)
**Blocked by:** (none)

## Brief

`invitationFailure`'s `default` branch returns `err.Error()`
(`internal/server/invitation.go:565-578`) and its only caller puts that string
straight on the page (`internal/server/invitation.go:524`). The guard that
forbids exactly this (`internal/server/error_text_internal_test.go:78`) matches
only `= err.Error()` and `Message: err.Error()` shapes, so a `return err.Error()`
helper passes it. The concrete path: an RSVP on a message whose `ORGANIZER` line
carries an unusable address fails while building the reply
(`internal/server/calendar_invite.go:356-381`, unwrapped at
`internal/server/invitation.go:372-381`) and the banner shows
`mail: invalid address "…"` — developer text plus a string the sender chose —
although `internal/uerr`'s package doc and the gate both claim this cannot
happen. Today the server package has exactly two `err.Error()` sites:
`internal/server/invitation.go:576` and `internal/server/filters.go:356`, the
latter a Sieve compile message that is deliberately shown verbatim.

## Reproduce first

`TestInvitationFailureNeverRendersAnInternalError` in
`internal/server/invitation_internal_test.go`: drive an RSVP accept over a
message whose `ORGANIZER` address cannot be parsed, then assert the rendered
banner contains the generic sentence and not the parser's text. At HEAD the
banner contains the parser's message.

## Acceptance

- `sendReply` wraps the known cause with a user-facing sentence
  (`uerr.WithMessage(err, "The response email could not be prepared.")`), so the
  cause is preserved for the log and only the sentence can reach the template.
- `invitationFailure`'s `default` branch returns a generic sentence instead of
  `err.Error()`. The Sieve compile message at `internal/server/filters.go:356`
  keeps its deliberate verbatim behaviour and is named as the gate's one
  exception — the exception is written as a comment beside the gate in
  `error_text_internal_test.go`, not in `filters.go`, because that file belongs
  to ticket 14 in this phase.
- The gate is widened: `error_text_internal_test.go` forbids `err.Error()`
  anywhere in the `internal/server` package outside `_test.go` files, with that
  one documented exception. The widened gate fails if a new `err.Error()` is
  added anywhere in the package, verified by temporarily adding one and
  watching the test fail (recorded in `## Comments`, not committed).
- The reproduction test fails at HEAD and passes after; the message view's
  error banner still shows *some* sentence for every failure the branch can
  reach — a generic sentence, never an empty banner.
- Log levels follow the written policy: the wrapped cause is logged at `error`
  once, where the failure is decided, not per render.
- `go test ./internal/server/` green.

## Files likely touched

`internal/server/invitation.go`, `internal/server/calendar_invite.go`,
`internal/server/invitation_internal_test.go`,
`internal/server/error_text_internal_test.go`.

## Resolution

**Merged:** `1b96eab` (`merge v1.11-lane-b`); reproduction `d1d24a0`, fix
`76ca78c`, gate widened by `19f39bf`.

**Pinning tests:** `TestInvitationFailureNeverRendersAnInternalError`
(`internal/server/invitation_internal_test.go`) — red at HEAD with the unparsed
address rendered on the banner — and the widened source gate
`TestServerSourceNeverRendersRawErrorText`, which now forbids `Error()` on any
identifier, not the literal receiver `err` (a P2 from the review, fixed before
landing).

**Review:** lane B verdict **OK with P2 notes**; the gate P2 was fixed
(`19f39bf`), the rest are recorded below.

**The ticket's reproduce-first premise was factually wrong at HEAD.** An
unusable `ORGANIZER` address does **not** fail the reply build: the lane drove
five unusable values through an accept and every one succeeded, with the address
written into the reply. The reachable failure on that path is the store's, mapped
to `errCalendarWrite`, so `buildReply`'s cause is unreachable through the handler
today. What landed is therefore **defence-in-depth** (wrap the cause, render only
a vouched-for sentence or the taxonomy's generic fallback) **plus a widened
gate** — not a reproduced page-error fix. `TestInvitationAcceptWithUnusableOrganizerKeepsTheBannerClean`
guards the sender-chosen text on the page regardless.
