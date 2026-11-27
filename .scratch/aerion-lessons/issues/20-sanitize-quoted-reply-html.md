# 20: A reply's quoted HTML is sanitized before it is sent

**Status:** open
**Type:** task
**Blocked by:** (none)

## Problem

P1-1 of `.scratch/aerion-lessons/sanitization-security-review.md`: the reply/forward quoting
path re-emits the attacker's raw, unsanitized HTML into outgoing mail and saved drafts. Nothing
on the compose → send → draft path re-sanitizes it:

- `quotedBody` (`internal/compose/reply.go:202-219`) builds the HTML alternative as
  `<p>` + escaped attribution + `"<blockquote>\n" + orig.HTML + "\n</blockquote>\n"`
  (`:216-219`). `orig.HTML` is the untouched `text/html` part.
- The raw part arrives through `replyTarget` (`internal/server/reply.go:115-127`), which passes
  `m.Plain`/`m.HTML` straight into `compose.ReplyTarget.Text/HTML`.
- `applyComposePrefill` (`internal/server/reply.go:92-112`) puts that HTML into the form as
  `page.Body` with `page.HTML = true` — the prefill path.
- `buildMessage` (`internal/server/compose.go:227-308`) then writes it out verbatim,
  `msg.HTML = page.Body` (`:304`), which `internal/compose/message.go` serializes as a
  `text/html` part. Both `handleComposeSend` (`compose.go:194`) and `handleComposeDraft`
  (`compose.go:158`) go through `buildMessage` — the send path and the draft path.

The webmail's own reader is not exposed: the compose `<textarea>` is html/template-escaped
(`templates/partials/compose.html:58`) and the user's own Sent/Drafts view re-sanitizes through
`RenderBody`. The exposure is *outbound*: the attacker's tracking pixels and phishing layout ride
under the user's identity to third-party recipients — a laundering primitive that defeats
`RemoteAsk`, which the app deliberately applies to its own reader.

## Acceptance

- `quotedBody` runs the original HTML through `sanitize.Policy()` (the shared read-only policy,
  `internal/sanitize/policy.go:24,32`) **before** the blockquote wrap — e.g.
  `"<blockquote>\n" + sanitize.Policy().Sanitize(orig.HTML) + "\n</blockquote>\n"`. Fixing it at
  this one seam covers prefill, the unchanged-then-sent path and drafts together; do not add a
  second sanitize step downstream. The public policy already strips `cid:` (only the render
  policy's URL scheme list carries it), which is right for a quote — inline images cannot be
  quoted anyway, since the reply does not attach the original's parts.
- Tests first, extending the existing cases (`internal/compose/reply_test.go:135` plain quote,
  `:158` `TestReplyQuotesHTMLSource`) with an adversarial payload:
  - **prefill path** (`applyComposePrefill`, `internal/server/reply_internal_test.go`): an
    original HTML body carrying `<img src="https://evil.example/pixel.png">`, a `javascript:`
    href, an inline `style` with `url(...)` and an `<iframe srcdoc>` yields a `page.Body` in
    which none of those survive, while the attribution and the `<blockquote>` structure remain.
  - **send path** (`buildMessage` via the compose handler tests,
    `internal/server/compose_internal_test.go`): the built `compose.Message.HTML` carries no
    attacker element/attribute; a plain-text compose is byte-identical to today's output.
  - **draft path** (`internal/server/compose_draft_internal_test.go`): the saved draft body is
    sanitized the same way.
  - plain-text quoting is unchanged: `TestReplyQuotesPlainSource` and the `> ` line prefix
    behaviour still hold.
- `go build ./... && go vet ./... && go test ./internal/compose/ ./internal/server/ -count=1`
  pass (plus the full `go test ./...` before the ticket closes).
- No template, CSS or user-visible copy change; a sanitized quote looks like the quote it
  replaces.

## Files likely touched

`internal/compose/reply.go`, `internal/compose/reply_test.go`,
`internal/server/reply_internal_test.go`, `internal/server/compose_internal_test.go`,
`internal/server/compose_draft_internal_test.go`.
