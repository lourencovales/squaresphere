# Two distinct CSP scopes: app document and sandboxed message iframe

**Status:** accepted; the message-iframe `img-src 'self'` token is refined by ADR-0009 (an opaque-origin sandboxed frame cannot match `'self'`, so the concrete origin is used instead), and the `data:` token this ADR named is dropped (the sanitizer policy never emits a `data:` URL, so the frame CSP must not pre-approve one).

The outer application document keeps `default-src 'self'` with `script-src 'self'`; untrusted message HTML renders inside a sandboxed iframe whose own policy is `default-src 'none'; img-src 'self'; style-src 'unsafe-inline'` (refined per ADR-0009). The stricter iframe policy is what contains sanitization bypasses, so the parent policy is never weakened to accommodate it — and the iframe's policy is never relaxed to fix an app-page asset problem.

## Consequences

Assets the application itself needs are added to the parent policy. Message HTML is assumed hostile at all times; sanitization (bluemonday + CSS allowlist) and the sandboxed iframe are independent layers, and neither is treated as sufficient alone.
