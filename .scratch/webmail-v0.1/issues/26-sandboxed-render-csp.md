# 26: Sandboxed render, two-scope CSP, link interception

**What to build:** Sanitized HTML renders inside a script-less sandboxed iframe under a strict CSP, and external links warn before leaving.

**Blocked by:** 25 Remote content blocking and cid resolution

**Status:** in-review

- [x] iframe srcdoc with sandbox="" (no allow-scripts/allow-same-origin/allow-forms); auto-fit height
- [x] message iframe CSP default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; parent app CSP from the global policy; the two scopes stay distinct (ADR-0005)
- [x] external http(s) links wrapped at sanitize time with a data-external marker + parent confirm handler; javascript: never survives
- [x] html/template autoescaping used throughout

Notes:
- The message frame's CSP names the request's own `scheme://host` instead of the
  `'self'` token: a frame with `sandbox=""` has an opaque origin, where `'self'`
  matches nothing and would block the app's own `/mail/message/part` inline-image
  URLs. With no usable origin it falls back to `img-src data:` only. The app
  document keeps its global `default-src 'self'` policy; the two scopes stay
  distinct (ADR-0005 refinement recorded by the orchestrator).
- With `sandbox=""` (no allow-same-origin, no allow-scripts) the parent cannot
  read the frame document, so live iframe auto-fit and the in-frame confirm
  dialog cannot run from the parent. `static/message-frame.js` emits a best-effort
  height fit and click confirm for the accessible case, and the external
  navigation is blocked by the sandbox meanwhile; the live behaviour is covered
  by ticket 27's manual smoke check.
