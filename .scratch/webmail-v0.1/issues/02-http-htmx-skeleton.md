# 02: HTTP server, middleware, and htmx baseline

**What to build:** The server boots, serves a base layout with vendored htmx, and applies the baseline middleware chain, so a browser can hit a page and later handlers have seams to attach.

**Blocked by:** 01 Module, project layout, and config

**Status:** ready-for-agent

- [ ] stdlib mux (Go 1.22 method+path routing) serves a base layout; htmx is vendored (no CDN) and served locally
- [ ] render helper returns a fragment when HX-Request is present and the full layout otherwise
- [ ] middleware present: panic recovery (htmx-aware), slog logging + request id, baseline security headers (CSP, X-Content-Type-Options, Referrer-Policy)
- [ ] `go test ./internal/server/...` passes and go vet is clean
