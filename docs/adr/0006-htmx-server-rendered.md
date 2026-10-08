# Server-rendered Go html/template + htmx; no SPA framework

The UI is server-rendered with Go's `html/template` and htmx, with htmx vendored (no CDN) and fragments detected via the `HX-Request` header. This keeps untrusted message HTML away from a client-side template layer, keeps the whole application in Go, and covers the partial-rendering behaviour a Roundcube-class client needs.

## Considered Options

- **datastar** — viable, but less mature and with a smaller corpus of mail-client-shaped examples; the comparison is recorded in `docs/frontend.md`.
- **A JS SPA framework** — rejected: it contradicts the Go-only requirement and would put message rendering in the least-trusted layer.
