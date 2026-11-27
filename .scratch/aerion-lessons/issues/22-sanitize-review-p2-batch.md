# 22: Close the three P2 sanitization/security loose ends

**Status:** open
**Type:** task
**Blocked by:** (none)

## Problem

Three report-only findings from `.scratch/aerion-lessons/sanitization-security-review.md`, each
small, each a defense-in-depth inversion or a pre-authorized trust marker:

**P2-1 — the frame CSP allows `data:` images the policy never emits.**
`MessageScopeCSP` (`internal/sanitize/render.go:41-52`) builds
`img-src <origin> data:`, but the policy strips every `data:` URL
(`internal/sanitize/policy_test.go:103-105` pins `data:image/png` removed). Harmless today —
the allowance is unreachable — but the CSP is *looser* than the sanitizer, so a later policy
loosening would be pre-approved by the CSP with no deliberate decision.

**P2-2 — a `template.HTML` of untrusted-derived bytes sits on the view struct.**
`MessageView.HTMLBody template.HTML` (`internal/server/message.go:139`, assigned at `:563`) is
rendered by no template anywhere in `templates/` — `SRCDoc` is the only render path. It exists
because the render-cache tests assert on it (`render_persisted_internal_test.go:62-103`,
`message_remote_internal_test.go:131`). One careless `{{.HTMLBody}}` in a future template puts
mail HTML into the outer document, outside the frame's `default-src 'none'`.

**P2-4 — `requestOrigin` trusts the Host header verbatim.**
`internal/server/message.go:703` returns `scheme + "://" + r.Host`. A client that talks to the
server directly with `Host: evil.example` gets a frame CSP naming that host; the impact is
self-inflicted (the frame's root-relative part URLs resolve against the real page origin, so the
requester's own inline images are blocked, and the render cache key includes the origin —
`message.go:436-439` — so no other user is affected). No Host allowlist exists in config: the
only configured host name is `server.base_url` (`internal/config/config.go:70,536-537`), which is
not a validation list.

## Acceptance

- **P2-1:** drop the `data:` token from `MessageScopeCSP` so the CSP is never looser than the
  policy. Empty-origin fallback must stay CSP-valid and fail closed: `img-src 'none'` rather
  than an empty source list. Update the doc comment at `render.go:26-40` (it currently explains
  the `data:` fallback) and the tests that pin the old strings —
  `TestMessageScopeCSPEmptyIsDataOnly` (`internal/sanitize/render_test.go:46-57`) and the
  origin-naming case above it — to assert the new policy and to assert `data:` appears nowhere.
  Update the two documents that quote the old policy verbatim, in their existing voice:
  `docs/adr/0005-two-csp-scopes.md:5`, `docs/adr/0009-message-frame-csp-origin.md:3-9`, and
  `docs/security/threat-model.md:174,211` (T1), plus the THREAT-MODEL disposition row that
  describes the previous correction.
- **P2-2:** remove `HTMLBody` from `MessageView` and the `template.HTML` conversion at
  `message.go:563`; the render-cache tests move to the private render cache / `SRCDoc`:
  assert the sanitized body through `SRCDoc` (or through the `renders` cache entry), not through
  a field on the view. Tests to move: `render_persisted_internal_test.go:62-103`,
  `message_remote_internal_test.go:131`, and any `HTMLBody` assertion in
  `internal/server/message_internal_test.go`. Update `docs/security/threat-model.md:567` — the
  row currently says "Documented"; it becomes "Fixed — the field is gone", and the claim inside
  the T1 mitigation text that names `HTMLBody` is adjusted. If a test-only accessor is truly
  needed, name it so a template render would fail review (`htmlBodyTestOnly`), but prefer
  deletion.
- **P2-4:** accept the behaviour and say so where the code lives: extend `requestOrigin`'s
  comment (`internal/server/message.go:687-703`) with the Host-trust rationale — why it is safe
  (self-inflicted only, cache-keyed by origin, root-relative part URLs resolve against the real
  page origin), and what would change it (a deployment behind a proxy that fixes `Host`, or a
  future allowlist derived from `server.base_url`). Note the caveat in
  `docs/security/threat-model.md` where the CSP origin is described. Do **not** add a new config
  key in this ticket; if the maintainer wants validation later, `server.base_url` is the
  configured name to validate against and that is its own ticket.
- Tests updated for each change (`internal/sanitize/render_test.go`,
  `internal/server/message_internal_test.go`, `render_persisted_internal_test.go`,
  `message_remote_internal_test.go`), and `go build ./... && go vet ./... && go test ./...` pass.
- No user-visible rendering change: a message with inline `cid:` images still renders them, and a
  remote-allowed message still loads remote images (the origin and `http:`/`https:` sources are
  untouched). No `app.css` edit.

## Files likely touched

`internal/sanitize/render.go`, `internal/sanitize/render_test.go`,
`internal/server/message.go`, `internal/server/message_internal_test.go`,
`internal/server/render_persisted_internal_test.go`,
`internal/server/message_remote_internal_test.go`, `docs/adr/0005-two-csp-scopes.md`,
`docs/adr/0009-message-frame-csp-origin.md`, `docs/security/threat-model.md`.
