# 04: Typed user-facing error taxonomy

**Status:** open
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
