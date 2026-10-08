# Two distinct CSP scopes: app document and sandboxed message iframe

The outer application document keeps `default-src 'self'` with `script-src 'self'`; untrusted message HTML renders inside a sandboxed iframe whose own policy is `default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'`. The stricter iframe policy is what contains sanitization bypasses, so the parent policy is never weakened to accommodate it — and the iframe's policy is never relaxed to fix an app-page asset problem.

## Consequences

Assets the application itself needs are added to the parent policy. Message HTML is assumed hostile at all times; sanitization (bluemonday + CSS allowlist) and the sandboxed iframe are independent layers, and neither is treated as sufficient alone.
