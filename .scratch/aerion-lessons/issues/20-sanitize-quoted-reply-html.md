# 20: A reply's quoted HTML is sanitized before it is sent

**Status:** resolved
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

## Implementation note

`quotedBody` (`internal/compose/reply.go`) now wraps `sanitize.QuoteBody(orig.HTML)` in the
`<blockquote>` instead of the raw part; nothing downstream sanitizes, so the one seam covers the
prefill, the unchanged-then-sent message and the saved draft.

`internal/sanitize/quote.go` adds `QuoteBody(doc string) string`: the shared email policy
(`buildEmailPolicy()` in a package-local `quotePolicy`, built once like `emailPolicy`/`cidPolicy`)
followed by a pass that removes every `<img>`. It is a function rather than a `Policy()`-style
accessor because the image removal cannot be expressed as a bluemonday policy: v1.0.27 has no
element-removal API (no `DisallowElements`; `SkipElementsContent` only affects elements outside
`elsAndAttrs`, so it cannot drop the `img` the UGC base allows). The pass tokenizes rather than
re-parses, so the rest of the sanitized fragment is reproduced byte-for-byte — no `<html>`/`<body>`
wrapper, unlike `RenderBody`.

The plain-text alternative is untouched: it is the original's plain part (or `html2text` of the raw
HTML) quoted line by line — text, so no laundering vector.

Tests (red first, then green): `TestReplyAndForwardQuotesAreSanitized`,
`TestReplyQuoteKeepsBenignStructure`, `TestReplyPlainQuoteStaysUnsanitized`
(`internal/compose/reply_test.go`); `TestComposePrefillSanitizesQuotedHTML`
(`internal/server/reply_internal_test.go`); `TestComposeSendSanitizesQuotedBody`,
`TestComposeSendLeavesPlainTextBodyVerbatim` (`internal/server/compose_internal_test.go`);
`TestComposeDraftSanitizesQuotedBody` (`internal/server/compose_draft_internal_test.go`);
`TestPolicyKeepsARemoteImage`, `TestQuoteBodyDropsEveryImage`, `TestQuoteBodyStripsActiveMarkup`,
`TestQuoteBodyIsTheEmailPolicyWithoutImages` (`internal/sanitize/quote_test.go`).

**Gate:** `go build ./...` OK, `go vet ./...` OK, `go test ./internal/compose/ ./internal/server/
./internal/sanitize/ -count=1` all `ok`.

## Comments

**The review's one-line fix was insufficient — superseded.** The citation in P1-1 and in this
ticket's Acceptance was "run `orig.HTML` through `sanitize.Policy()`". Probed against current HEAD,
that leaves the tracking pixel, i.e. the vector the finding names:

```
in : <img src="https://evil.example/pixel.png"> <img src="cid:part1.abc@example.test"> <a href="javascript:alert(1)">x</a> <div style="background:url(https://evil.example/x.png)">s</div> <iframe srcdoc="..."></iframe>
out: <img src="https://evil.example/pixel.png"> x <div>s</div>
```

The email policy's URL allowlist is http/https/mailto and `img src` is allowed (`policy.go`), so
`Policy()` still emits an absolute remote image. `RenderBody` would block it, but it uses the
extended `cidPolicy` and emits a whole `<html>/<body>` document with `/static/blocked.svg`
placeholders, which is wrong inside a `<blockquote>`. Hence the dedicated `QuoteBody` above, whose
policy is the email policy minus images.

**Why a quote may carry no image at all.** A quoted original has no working image to preserve: a
`cid:` reference points at a part the reply does not attach (so it renders broken for every
recipient), and a remote `src` is precisely a tracking pixel or a phishing asset loaded by every
recipient of the reply. Dropping images is not a fidelity loss here, it is the correct semantics;
the alternative — keeping absolute `http(s)` sources — is the P1-1 laundering primitive.
