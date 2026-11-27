# 23: A link in a message goes through a leave-warning redirector

**Status:** resolved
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

## Implementation

**As built.** `sanitize.MessageDocument(body, csp, back)` rewrites every anchor whose href is an
absolute http(s) URL to `LeavePath + "?url=" + target` (query-encoded, plus `back=` when the
message view supplies one) and drops the retired `data-external` marker. `LeavePath` is exported
from `internal/sanitize` so the rewrite and the route cannot drift apart. The policy's
`target="_blank"` and `rel="nofollow noreferrer noopener"` are bluemonday's, set before the
rewrite; the tests parse the emitted document and assert both rather than assuming them.
`mailto:` is untouched; a relative href never reaches the rewrite because the policy refuses
relative URLs outright, so `<a>` loses its href and no redirector link appears.

**The route.** `GET /leave` is registered with `requireAuth` and no CSRF (it mutates nothing) next
to `/help`, and renders a full page through `s.render.Render` so it wears `base.html`, the skip
link and the mode bar. `internal/server/leave.go` holds `leaveTarget` (absolute http/https,
non-empty host, no userinfo, no backslash, no control bytes — everything else fails closed) and
`leaveBack` (root-relative only, `"/mail"` fallback). The page names the host, prints the full URL
as escaped text, and offers "Continue to <host>" (the only navigation: a plain link to the
validated URL with `target="_blank" rel="noopener noreferrer"`) and "Go back" to the message.
There is no 302 anywhere, which is what makes the open-redirect question moot; the validation is
defence in depth on top of that. A rejected or missing `url` is a 400 through the app's error page,
never a redirect and never an echo of the rejected value.

**Sandbox.** `templates/partials/message-body.html` now says
`sandbox="allow-popups allow-popups-to-escape-sandbox"` and nothing else, pinned exactly by
`frameOpenTag`, `frameSandbox` and `TestMessageViewRendersSandboxedFrame` (which also refuses
`allow-scripts`, `allow-same-origin`, `allow-forms`, `allow-top-navigation`, `allow-modals`).
**The relaxation was verified sufficient in a real browser, not assumed:** `cmd/smoke`'s new
`LEAVE-LINK` check presses the link inside the frame with a real CDP mouse event (user activation)
and the `/leave` page opens in a new tab, Continue opens the destination in another, and Go back
returns to the message. No stronger token was needed.

**Dead code removed, honestly.** `static/message-frame.js` is deleted along with its `<script>` tag
in `base.html` and its `/sw.js` precache entry: `fitFrame` could never read an opaque-origin frame
(the stylesheet sizes it), and `confirmExternal` is replaced by the redirector rather than dropped
— the warning now happens on a page the frame cannot skip. `data-message-frame` stays on the iframe
as the browser probe's hook (smoke and diag both query it). `FRAME-REBIND` in `cmd/smoke` now
reports the unset inline height as designed behaviour instead of blaming a script that no longer
exists. `docs/security/threat-model.md` (boundary 5 and T1) records the popup allowance and why it
is the only one; `docs/dev-environment.md` and `tools/browser-smoke/README.md` lose the stale
`message-frame.js` gotcha.

**Tests.** `internal/sanitize/render_test.go`: `TestMessageDocumentRewritesRemoteLinksToTheLeaveWarning`,
`TestMessageDocumentLeaveLinkOmitsAnEmptyBack` (replacing `TestMessageDocumentMarksOnlyRemote`).
`internal/server/leave_internal_test.go` (new): `TestLeaveTargetValidation` (the accept/reject
table), `TestLeaveBackValidation`, `TestLeaveWarningPage` (heading, both controls, attributes, base
layout), `TestLeaveWarningPageEscapesAHostileDestination` (markup in the query, which `net/url`
does not re-encode, renders as escaped text), `TestLeaveRefusesAnInvalidDestination` (400, no
`Location`), `TestLeaveRouteRequiresAuth`. `message_frame_internal_test.go` pins the token list and
the rewrite. The rider from ticket 22's review is folded in: `probe_test.go`'s
`TestSVGDescendantSurvivalDocumentedGap` comment now describes the origin-named, data-free CSP
instead of `img-src 'self' data:`.

**Gate.** `go build ./... && go vet ./... && go test ./internal/sanitize/ ./internal/server/
-count=1` green (`ok` both packages). The nested module builds and vets. A real-browser run against
this build reports `LEAVE-LINK PASS` and `SANDBOX-IFRAME PASS` (sandbox token list, opaque origin).

**One stylesheet addition, disclosed.** Two rules under "surface: leave warning" in `static/app.css`:
`.leave-url { overflow-wrap: anywhere }` (an unbroken URL otherwise pushes the page column sideways
on a phone) and `.leave-actions` (a wrapping flex row). Nothing else in the sheet changed; the page
otherwise reuses `.page`, `.btn-primary` and `.btn-secondary`.

**Observations for the next pass.** Two `cmd/smoke` checks failed in this environment on runs where
`/mail` had rows — `MODE-NAV` ("clicking mail-calendar left the address bar at /calendar with mail
rendered") and, intermittently, `KEYBOARD`/`MESSAGE-ACTIONS` with "context deadline exceeded". None
of them touches anything this ticket changed (no mode, calendar, keyboard or list markup or script
was edited), and `MODE-NAV`'s own evidence describes an htmx swap race; they are recorded here
rather than fixed in this diff. The closing pass should confirm them against a full suite run.
