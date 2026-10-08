# 38: Security hardening pass

**What to build:** The app's security surface is audited and hardened, not rebuilt.

**Blocked by:** 26 Sandboxed render, two-scope CSP, link interception, 29 Compose UI and draft save, 31 SMTP send path, 32 Sent copy and send failure UX, 34 Realtime UI updates

**Status:** ready-for-agent

- [ ] failed-login rate limiting hardened (limits/backoff) building on 2.3; session hygiene (absolute+idle expiry, rotation on privilege change, concurrent-session cap)
- [ ] headers verified strict (two-scope CSP, HSTS, X-Frame-Options, Referrer-Policy, Permissions-Policy); body/size limits everywhere; CSRF double-submit
- [ ] part-number and filename inputs validated against traversal; secrets from env, AES-GCM nonce handling audited, logs redacted (test)
- [ ] attack tests: XSS probes, auth bypass, path traversal, decompression/size bombs

- [ ] **Proxied client IP (from ticket 09 review):** `internal/server/login.go` `clientIP` uses `r.RemoteAddr` only, so behind a reverse proxy every client shares the proxy address and per-IP rate-limit windows accumulate globally. Honor a trusted `X-Forwarded-For` / PROXY-protocol configuration when enforcing login rate limits.
