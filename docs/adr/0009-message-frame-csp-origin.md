# The sandboxed message frame uses its concrete origin, not `'self'`

ADR-0005 gives the message iframe the policy `default-src 'none'; img-src 'self'; style-src 'unsafe-inline'`. In practice the frame is loaded with `srcdoc` and `sandbox=""`, which gives it an **opaque origin**; a CSP `'self'` source in an opaque-origin document matches nothing, so `img-src 'self'` silently blocked the same-origin `/mail/message/part` URLs that `cid:` inline images resolve to.

We therefore build the message-scope `img-src` from the request's own `scheme://host`, so `default-src 'none'; img-src https://<host>; style-src 'unsafe-inline'`. The token is derived per request (honouring `X-Forwarded-Proto`); when no origin is available the frame falls back to the single token `img-src 'none'`, because an empty source list is not valid CSP. It is never widened to `data:`, `https:` or `*`: the policy names only sources the sanitizer can emit, so the CSP is never looser than the sanitizer. The parent/application scope stays `default-src 'self'`, and the two scopes remain distinct as ADR-0005 requires.

## Consequences

The strictness ADR-0005 intends is preserved — only our own origin can load images in the frame, since the policy strips every `data:` URL and remote `http(s)` images are already replaced by the blocked placeholder before render — but the frame's policy is no longer a static string and must be assembled at render time. Because the sandbox has no `allow-same-origin`, the parent cannot read `contentDocument`; auto-fit height and parent-side link confirmation are therefore best-effort (a confirm/height script runs only if the frame is ever same-origin, and the sandbox itself blocks external navigation), and their live behaviour is exercised by manual smoke rather than Go tests.
