# 19: An HTML-only message shows its text, not its markup

**Status:** open
**Type:** task
**Blocked by:** 16

## Problem

The maintainer reports that when a message has no usable plain part, the plain-text view
shows the raw HTML — tags visible. The code path has changed twice and the report needs to be
re-derived against this tree before anything is fixed; line numbers below are as of this tree.

**What the model holds.** `mailparse.Message.Plain` is documented as "the decoded text/plain
body, empty when the message has none" (`internal/mailparse/model.go:21-22`). Both parse
paths keep that contract: `Open` sets `Plain` only for a `text/plain` part
(`internal/mailparse/parse.go:52-61`), and `walkResult.merge` takes the first plain sibling
(`internal/mailparse/walk.go:64-69`). `TestParseHTMLOnly` (`internal/mailparse/parse_test.go:76`)
pins `Plain == ""` for an HTML-only message, so the parser is not where markup could leak
into the plain field.

**What the reader does with it.** `applyBody` (`internal/server/message.go:499-514`) is:

```go
if m.Plain != "" && !(preferHTML && m.HTML != "") {
    view.Body = m.Plain
    return
}
if m.HTML == "" {
    return
}
s.renderHTMLBody(ctx, view, m, folder, uid, policy, origin, cacheKey, persistedKey)
```

and `templates/partials/message-body.html:2-3` renders `iframe.message-html` when `SRCDoc` is
set, else `<pre class="message-body">{{.Body}}</pre>`. So with the user's setting "Plain text
first" (`preferHTML == false`), an HTML-only message still goes down `renderHTMLBody` and
shows the HTML **frame** — not tags, but also not the plain-text view the setting promises.
The handler's own doc comment still claims "or a plaintext fallback when only HTML is present"
(`internal/server/message.go:266`), which is no longer true.

**Where "tags visible" comes from.** The original implementation had that fallback and it
could return raw markup: `messageBody` (`internal/server/message.go` at `b847d9c`) ran
`html2text.FromString(m.HTML)` and, on a parse error, returned `m.HTML` unchanged "rather than
dropping the body". Ticket 25 (`bbf0b8e`) replaced the fallback with
`sanitize.RenderBody`/`SRCDoc`, so the raw-markup branch is gone from the current tree and the
symptom must be re-observed: it is either (i) the *missing* plain-text path above — a plain
reader gets HTML chrome where a text rendering is expected, and any client-side or
copy/paste/source view exposes tags, or (ii) a residual path where `Body` ends up holding
markup (check the render-hook `Abort` branch at `message.go:537-543`, which leaves `Body`
empty, and any view that renders `Body` as `<pre>`). Verify which before choosing the fix;
the acceptance below is written to be true either way.

**The extractor already exists.** `htmlText` (`internal/server/snippet.go:35-64`) parses the
HTML part and returns its visible text, skipping `head`/`style`/`script`/`title`; it is
already used for list snippets of HTML-only messages (`snippet.go:22-32`). `html2text` is
also already a direct dependency (`go.mod:14`, used by `internal/compose/reply.go:249-261`
for quoting). No new dependency is needed, and the choice between the two must follow the
existing pattern: the snippet extractor is the repo's own and test-covered; `html2text`
handles links/lists more richly but pulls a parser (and the ticket-25 history says its error
path is why it left this code path).

## Acceptance

- Tests first, in `internal/server/message_internal_test.go` (the HTML-only fixtures and the
  fallback test live there, `:432-478`; `TestMessageViewPrefersPlainOverHTML` is at `:493`):
  - an HTML-only message opened with the plain preference renders readable text — its text is
    present, and **no tag of the body markup** (`<p`, `<b`, `<html`, `<body`, `style=`)
    appears in the plain rendering;
  - a message carrying both parts with the plain preference renders `m.Plain` unchanged (the
    real plain part still wins, as ADR-0008 requires);
  - the HTML view (both parts, HTML preference) is unchanged: the same `srcdoc` frame, the
    same `HTMLBody` payload, no double-render;
  - an HTML-only message with the **HTML preference** still renders the frame (the fix must
    not take HTML away from a user who asked for it).
- `applyBody`/`renderHTMLBody` implements the fallback the comment promises: when no usable
  plain part exists and plain is the chosen rendering, `view.Body` is the extracted text of
  the HTML part and `SRCDoc` is left empty so the template takes the `<pre>` branch. The
  extraction skips `head`/`style`/`script`, collapses whitespace the way the snippet path
  does, and is bounded by the parser's existing part cap.
- The stale doc comment at `internal/server/message.go:266` and `HTMLBody`'s doc
  (`:134-139`) state what the code now does.
- `go build ./... && go vet ./... && go test ./...` pass. No visual/token change, so no
  geometry or browser-smoke baseline update is expected; if the plain rendering's markup
  changes (e.g. a notice above the text), add a rendered check in
  `message_internal_test.go` rather than a CSS test.

## Files likely touched

`internal/server/message.go`, `internal/server/message_internal_test.go`,
`internal/server/snippet.go` (only if `htmlText` is shared rather than duplicated),
`internal/mailparse/parse.go` or `walk.go` (only if the verification finds the plain field
itself holding markup).
