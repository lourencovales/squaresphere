# 19: An HTML-only message shows its text, not its markup

**Status:** resolved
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

## Implementation note

**Re-derivation at `e6c58ba`.** The report is symptom (i) of the two the ticket names: with the
plain preference and no plain part, `applyBody` sent an HTML-only message down
`renderHTMLBody`, so the reader got the sandboxed frame their setting did not ask for. `m.Plain`
itself holds no markup on either parse path, so the parser is not involved.

**The old extractor was not restored.** `git show bbf0b8e^:internal/server/message.go` shows the
removed `messageBody` returned raw `m.HTML` on a `html2text` error — that branch is the literal
"tags visible" symptom, so restoring it would restore the defect. Read against the pinned module
(`github.com/jaytaylor/html2text@v0.0.0-20260303211410`), `FromString` never filters `head`,
`style`, `script` or `title` — `traverse` emits every `TextNode` — so its output carries
`alert(1)` and the stylesheet text; it also word-wraps and rewrites links as `text (url)`. Using
it as-is would put script text in the plain view. The repo's own `htmlText`
(`internal/server/snippet.go`) already skips `head`/`style`/`script`/`title` and is test-covered
by the snippet path, so the fallback reuses it.

**Change.** `internal/server/message.go`:

- `applyBody` gains the plain branch the comment promised: with the plain preference and no
  usable plain part, `view.Body = plainBodyText(m.HTML)` and `SRCDoc` stays empty, so
  `templates/partials/message-body.html` takes its `<pre>` branch. The HTML preference and the
  both-parts case are untouched, and the `message.render` hook still only gates the HTML frame.
- `plainBodyText` = `htmlText` (visible text, `head`/`style`/`script`/`title` skipped) with every
  whitespace run collapsed to one space, the way `snippetText` flattens a preview. It is not a
  snippet: no 200-rune cap and no quoted-reply trim, and the HTML part it reads is already the
  parser's capped text. The output is text, and the template auto-escapes it into the `<pre>`, so
  the extraction cannot reintroduce markup — pinned by the `"<"`-free assertion below.
- A text-free HTML body (`<p><img …></p>`, an image-only newsletter) extracts to `""`; it keeps
  the sanitized frame rather than rendering an empty `<pre>` and dropping the message's only
  content. That guard is what the fourth test pins.
- Doc comments now say what the code does: `handleMailMessage` (`:265`) and `HTMLBody`
  (`:134-140`), which is set whenever the HTML part is the rendered one, not "only when the
  message has no plain part".

No CSS, template or geometry change: the plain body is the existing `<pre class="message-body">`.

**Tests.** `internal/server/message_internal_test.go` (red first — the new test failed on
`plain preference rendered the HTML frame` before the change):

- `TestMessageViewHTMLOnlyPlainPreferenceShowsText` — an HTML-only message with `head`/`title`/
  `style`/`script` renders no frame; the `<pre>` inner text is `Hello bold world` (one collapsed
  space), carries no `<`, and leaks neither `style=`, `alert(1)`, `color: red` nor the page title.
- `TestMessageViewBothPartsPlainPreferenceKeepsPlainPart` — with both parts the plain text is
  rendered verbatim (`<b>not markup</b>` escaped) and the HTML part is not extracted instead.
- `TestMessageViewHTMLOnlyHTMLPreferenceShowsFrame` — the HTML preference still renders the same
  `frameOpenTag` frame with the body as HTML, exactly one `class="message-body` in the render.
- `TestMessageViewHTMLOnlyWithNoTextKeepsFrame` — an image-only body keeps the frame, no empty
  `<pre>`.
- `TestMessageViewMalformedHTMLStaysClean` (kept, doc comment re-scoped) still passes: the
  malformed document now goes down the extraction and the fragment holds no `<script`, no
  `alert(*)`, no `onerror`, no `javascript:` and still carries `Broken bold link`.
- `TestMessageViewHTMLFallbackSanitized` now drives the HTML preference, because it asserts on the
  sanitized frame (`<b>HTML</b>` preserved, script dropped) and plain is no longer the frame path.

Fixtures: `remoteUser` (`message_remote_internal_test.go`) now reads HTML (`BodyPreference:
bodyHTML`) — the frame and the remote-content rules are HTML-path behaviour — and a shared
`htmlReader()` names that account for `plugin_seams_internal_test.go`'s three `message.render`
tests, which also had to ask for HTML now that the default path is text extraction.

**Gate.** `go build ./...` exit 0, `go vet ./...` exit 0, `go test ./internal/server/ -count=1`
→ `ok git.assilvestrar.club/lourenco/webmail/internal/server 5.030s`.

**Not verified / deferred.** No browser check: the smoke harness has no HTML-only-plus-plain-
preference case to re-point (its corpus assumes "only the html-only fixtures get a frame" under
the seeded user's `plain` default, `tools/browser-smoke/cmd/smoke/main.go:427`), so `SANDBOX-IFRAME`
will now report `SKIP` rather than find a frame unless that check's account prefers HTML. Flagged
for the parent rather than changed here. The visual result of the fallback (a single collapsed
line in the `pre-wrap` body) is unmeasured; it is a rendering consequence of the ticket's stated
whitespace rule, not of new markup.
