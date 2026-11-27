# 04: Typed user-facing error taxonomy

**Status:** resolved
**Type:** task
**Blocked by:** (none)

We have no error taxonomy. Handlers do both things at once: some write a constant
sentence into the page, others write `err.Error()` — raw, whatever the lower layer
said — straight into rendered HTML.

The evidence is in one file. `internal/server/compose.go`:

- `:242` `page.Error, page.ErrorField = err.Error(), "compose-to"`
- `:251` and `:256` the same for `cc` and `bcc`
- `:261` `page.Error = err.Error()` for attachment reading
- (`:271` is the same pattern on the send path)

against the constant-text neighbours at `:203` (`"Could not prepare the message."`),
`:213` and `:266`. Because `parseRecipients` returns text aimed at a developer, whatever
it wraps — a MIME parser message, a header-parsing error — lands in the user's form.
The verification pass narrowed this claim: the leak is confined to field-validation
paths, not IMAP failures (`../../aerion-go-verification.md` §2, errors row). That makes
it a small, bounded fix, not a refactor of every handler.

Aerion's shape is the model: sentinel errors *and* struct errors carrying a
`Message string // safe to display`, with a documented rule that callers match on
identity (`errors.Is`), never on text (`internal/core/api/v1/errors.go:8-28` sentinels,
`:30-46` `ErrConflict{ContactID, Message}`; `:48-60` `ErrAdditionalConsentRequired`
shows the same shape as a state-machine signal). We only need the first two.

## Acceptance

- New package (suggested `internal/uerr`, name to be settled in the ticket's comments)
  with:
  - a `Message` type or interface whose contract is *"the only text safe to render"*,
    documented on the type;
  - a constructor that wraps a cause — `WithMessage(err, "…")` or similar — so the
    operator detail survives in the wrapped chain for logs and the page shows only the
    safe text;
  - a helper the handlers use, e.g. `uerr.PageMessage(err) string`, which returns the
    safe message or a generic fallback and **never** `err.Error()` for an unwrapped
    error. The fallback is the point: an unwrapped error must be impossible to render.
- `internal/server/compose.go:242,251,256,261,271` no longer assign `err.Error()` to
  `page.Error`. Each either wraps with a safe sentence at the point the cause is known
  (preferred — `parseRecipients` knows which field failed) or falls back to the
  generic message.
- Tests:
  - unit tests for the package: wrapped error renders its message; unwrapped error
    renders the fallback and not its own text; `errors.Is`/`errors.As` still reach the
    cause through the wrapper;
  - a server test that posts an invalid `to`, `cc` and `bcc` (a malformed address the
    parser rejects) and asserts the rendered page contains no substring of the
    underlying parse error — assert on the absence of a distinctive token the parser
    emits, not merely on the presence of the safe sentence.
- A grep gate in the same test file: `internal/server/*.go` contains no
  `page.Error = err.Error()` (a source-level check, in the style the
  `*_css_test.go` files already use for `static/app.css`). If a legitimate exception
  exists it is listed in the test with its reason.
- `go build ./... && go vet ./... && go test ./...` pass.

## Files likely touched

`internal/uerr/` (new package + test), `internal/server/compose.go`,
`internal/server/*_internal_test.go` (new or existing compose test file),
possibly `templates/partials/error.html` if the template needs to distinguish the two
text sources.

## Implementation

Settled the package name as `internal/uerr`. The type is `uerr.Message{Text, Cause}`:
`Text` is the only text safe to render, `Cause` is the operator detail kept in the
chain. `uerr.WithMessage(cause, text)` wraps a lower-layer failure whose own wording
is for operators; `&uerr.Message{Text: "…"}` is the form for a failure that is only a
validation sentence. `uerr.PageMessage(err)` returns the first `Message.Text` in the
chain or `uerr.DefaultMessage` ("Something went wrong. Please try again."), and never
`err.Error()`. `Message.Error()` keeps the cause so a log line still carries it, and
`Unwrap` keeps `errors.Is`/`errors.As` reaching through the wrapper.

Scope note: the acceptance's grep gate covers `internal/server/*.go`, so the
`page.Error = err.Error()` sites outside compose were converted too, at the point each
cause is known — calendar.go (save + delete paths, and the errors those paths build in
calendar.go/calendar_invite.go), contacts.go, settings.go (preferences *and* identity
forms). User-visible text is unchanged where it was already a user sentence; errors
that used to leak developer text (an unclassified save failure, an unparseable
recurrence id) now render the generic fallback.

Files touched:
- `internal/uerr/uerr.go`, `internal/uerr/uerr_test.go` (new package)
- `internal/server/compose.go`, `internal/server/compose_draft.go` — recipient and
  attachment errors wrapped at the cause; the five `page.Error` sites render
  `uerr.PageMessage`
- `internal/server/calendar.go`, `internal/server/calendar_invite.go` — save/delete
  paths and invitation identity lookups wrapped
- `internal/server/contacts.go`, `internal/server/settings.go` — contact form,
  preferences form, identity field messages
- `internal/server/error_text_internal_test.go` (new) — the server tests and the gate

Tests added:
- `internal/uerr`: `TestPageMessageRendersTheWrappedText`,
  `TestPageMessageFallsBackForAnUnwrappedError`, `TestPageMessageFallsBackForNil`,
  `TestWrappedErrorKeepsItsCauseReachable`, `TestMessageErrorKeepsTheCauseForLogs`,
  `TestMessageWithoutACauseRendersItsText`
- `internal/server`: `TestComposeRejectsInvalidRecipientWithoutLeakingTheParseError`
  (to/cc/bcc subtests; asserts the page carries the safe sentence *and* none of the
  parser's own token — the fixture re-derives that token from `net/mail` so a wording
  change fails loudly instead of silently passing), and
  `TestServerSourceNeverRendersRawErrorText` (the source gate, no exceptions, with a
  "scanned too few files" guard so a wrong working directory cannot make it vacuous).

Gate: `go build ./... && go vet ./... && go test ./...` green in the worktree.

Known raw-text sites left outside this ticket (they are not page-error assignments and
were not in the accepted boundary): `internal/server/filters.go:356` concatenates the
Sieve builder's error into the notice, and `internal/server/invitation.go`'s
`invitationFailure` default returns `err.Error()` (which `errStaleInvitation`
deliberately relies on for its verbatim wording). Both would benefit from the same
treatment in a follow-up.
