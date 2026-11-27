# 23: A link in a message goes through a leave-warning redirector

**Status:** open
**Type:** task
**Blocked by:** (none)

## Problem

P2-3 of `.scratch/aerion-lessons/sanitization-security-review.md`, turned into a feature. Two
sides of one fact:

- The "warn before the user leaves" feature never runs. `static/message-frame.js:11-40` returns
  early from `bindFrame` because `frameDocument()` is `null` for an opaque-origin frame, so
  `confirmExternal` (`:27-34`) is never bound; `fitFrame` likewise no-ops (app.css sizes the
  frame). The script itself says this (`message-frame.js:1-8`).
- Because the policy adds `target="_blank"`
  (`internal/sanitize/policy.go:89`, with `rel="nofollow noreferrer"`), the sandbox has no
  `allow-popups` and no `allow-top-navigation` (`templates/partials/message-body.html:2`), and
  `MessageDocument` only marks links with `data-external="true"`
  (`internal/sanitize/render.go:79-95`), **clicking an http(s) link in a message does nothing at
  all** — no navigation, no warning. Safe, but the documented warning is a claim the code does
  not keep.

The review's warning stands: whoever makes these links work must bring the warning with them, or
the message pane becomes a one-click phish.

## Acceptance

- `MessageDocument` rewrites every sanitized http(s) anchor to the app's own redirector
  (`GET /leave?url=<QueryEscaped target>`) instead of leaving a bare external href; the
  `data-external` marker becomes unnecessary and goes, together with the dead
  `confirmExternal`/`fitFrame` code in `static/message-frame.js` (keep the file only if it still
  does something; otherwise delete it and its `<script>` tag — `fitFrame` is already dead, the
  stylesheet sizes the frame). `target="_blank"` with `rel="noopener noreferrer"` is preserved on
  the rewritten anchor (the policy's `noopener` comes with `AddTargetBlankToFullyQualifiedLinks`
  + `RequireNoReferrerOnLinks`; assert the emitted attributes rather than assuming).
- Opening the redirector requires the popup to be a real page, so the frame's sandbox gains the
  **minimum** relaxation and nothing more: `allow-popups allow-popups-to-escape-sandbox` (no
  `allow-scripts`, no `allow-same-origin`, no `allow-forms`, no `allow-top-navigation`). Because
  `MessageDocument` confines every rewritten href to the same-origin `/leave` endpoint, an
  escaping popup can only ever open the redirector or the host the redirector validated. Pin the
  exact token list in `internal/server/message_frame_internal_test.go:12-39` (which today pins
  `sandbox=""`), and pin that scripts stay blocked.
- New route in the repo's style (`internal/server/routes.go`, `s.mux.Handle("GET /leave",
  s.requireAuth(http.HandlerFunc(s.handleLeave)))`, alongside the other page routes): GET, no
  CSRF (it mutates nothing), rendered as a full app page through `s.render.Render` so it wears
  base.html, focus ring and the mode bar like `/calendar` and `/settings`.
- **URL validation, fail closed.** Parse with `net/url`; accept only an absolute URL whose scheme
  is `http` or `https` and whose host is non-empty; reject `javascript:`, `data:`, `file:`,
  protocol-relative `//host`, relative paths, control bytes, and embedded credentials. A rejected
  or missing `url` returns 400 with the app's error page — never a redirect and never a page that
  echoes the raw rejected value unescaped. The confirm action is the only place a redirect
  happens: the "continue" control is a POST-free plain link to the validated absolute URL
  (carrying `rel="noopener noreferrer"`), and the URL is only ever emitted through html/template
  escaping, never marked `template.HTML`.
- The warning page names the destination: heading "You are about to leave webmail", the
  destination **host** and the full URL as visible text (escaped), plus "Go back" to the message
  and "Continue to <host>". Keyboard-accessible and consistent with the repo's accessibility
  contract (`DESIGN.md` focus-ring and 48rem sections, `data-focus-after-swap` where the page is
  swapped in, `aria-labelledby` on the section, no focus trap — it is a page, not a dialog).
- Tests, alongside the existing link/frame coverage (`internal/sanitize/render_test.go:104` and
  `internal/server/message_frame_internal_test.go:83-116`):
  - a sanitized message body's http(s) links arrive rewritten to `/leave?url=…` with
    `target="_blank"` and the noopener/noreferrer rel, and no bare external href survives;
    `mailto:` and same-origin part/attachment links are untouched;
  - `MessageDocument`/policy do not gain any other scheme (`javascript:` still gone);
  - the redirector's validation table (the accept/reject cases above) is a table test;
  - the warning page contains the host, escapes a hostile `url` value, and renders no script.
- CSP/link policy tests updated where they pin the previous href/marker shape
  (`render_test.go`, `message_frame_internal_test.go`).
- Browser-smoke verification of the real click path, in the nested module
  (`tools/browser-smoke`, per its README and `docs/dev-environment.md`): open a message with an
  external link, click it, observe the leave-warning page, follow "Continue" and observe the
  destination is requested; also confirm "Go back" returns to the message. Keep the main module
  free of browser tooling.
- `go build ./... && go vet ./... && go test ./...` pass; no `app.css`/`static/app.css` edit
  beyond what a new page's markup strictly needs (the page should reuse existing surface classes;
  a CSS change here collides with the in-flight stylesheet work — coordinate or defer).

## Files likely touched

`internal/sanitize/render.go`, `internal/sanitize/render_test.go`, `internal/server/routes.go`,
`internal/server/leave.go` (new handler) or `internal/server/message.go`,
`internal/server/leave_internal_test.go` (new), `templates/partials/leave.html` (new),
`templates/partials/message-body.html`, `static/message-frame.js` (or its removal),
`internal/server/message_frame_internal_test.go`, `tools/browser-smoke/cmd/smoke/main.go`,
`docs/security/threat-model.md` (the T1-sandbox claim now carries a popup allowance).
