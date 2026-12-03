# Design decision 11: the message body frame sizes to its content

**Status:** resolved as a **behaviour**, not as a sizing change
**Lane:** 2.0 design pass
**Ruling:** triage §Decisions 7, recorded there as "ruling 11 is the body-frame
half of this ruling"
**Commit:** `db31475` (and the review that tested the claim, `7aa9b97`)

## The problem

The body frame was a large empty bordered box for an empty message — the frame is
drawn whether or not there is anything to put in it — and, per the triage, it
filled a fixed height.

## The ruling

The body frame sizes to its content up to a maximum instead of filling a fixed
height, so an empty message is not a large empty box.

## What actually shipped

`db31475` (`mail: pin the two body rendering paths`) — **no production code
changed, and no height was altered.** What the commit established is that the
split the decision needs already exists and already lives where the decision
belongs, the server's rendering path rather than the stylesheet:

- `applyBody` leaves `SRCDoc` empty for a plain-text body, and
  `templates/partials/message-body.html` takes its `<pre class="message-body">`
  branch on that, so a text/plain message renders in a block element that sizes to
  its content;
- only an HTML message keeps the sandboxed iframe with its fixed height.

What was missing was a test saying so, and `TestMessageViewBodyPaths` adds it: a
text/plain message renders no iframe and no frame attribute, its block body
carries the escaped text with its line break, a both-parts message keeps ADR-0008's
preference order, and an HTML message still renders the same frame with the same
sandbox token.

## The height claim was tested and did NOT reproduce

The v2.0 UI/UX review measured it at 1440×900 in a real Chrome and reported the
opposite of the finding: the app bar occupies 0-53 and the footer 823-900 on
every route, `main` is the scroll box, and the bar and footer are therefore never
pushed below the fold by a `70vh` frame. `7aa9b97` records the claim as **not
reproducible** and leaves the `70vh` sizing alone. The one real defect under it —
`.message-back-top` was `display: none` above 48rem, so the wide view had no
visible way back above the body — was fixed there instead.

So: the block-vs-frame half of the ruling is real, exists, and is now pinned; the
"sizes to its content up to a maximum" half is **not true of the HTML frame**,
which keeps its fixed height, and was not changed by anything in v2.0. Do not
cite this ruling as a landed sizing change.

## Files touched

`internal/server/message_internal_test.go` (`db31475`);
`static/app.css`, `templates/partials/message.html` (`7aa9b97`).
