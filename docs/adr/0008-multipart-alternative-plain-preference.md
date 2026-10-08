# Multipart/alternative: prefer text/plain whenever present, else last-renderable

When a `multipart/alternative` part carries both `text/plain` and `text/html`, we select `text/plain` whenever it is present and fall back to the last renderable part per RFC 2046 only when it is not — the reverse of RFC 2046's own "render the last part you can". This deliberately follows enmime's rule and research brief 2: a plain part is the universal fallback, and a client must never assume it is absent or that the parts are ordered. A per-user preference may force HTML rendering instead.

## Considered Options

- **RFC 2046 last-renderable** — rejected: it can select an HTML part when a safer plain sibling exists, and it is not the established mail-client behaviour.
- **Assume the first part is text/plain** — rejected: the parts are not guaranteed to be ordered that way.

## Consequences

A reader who knows RFC 2046 will want to "fix" this toward last-renderable; this ADR is the record that the deviation is intentional.
