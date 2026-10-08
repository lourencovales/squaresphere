# 27: Sanitizer probe suite and render cache

**What to build:** The render path is proven against a hostile probe suite and cached so repeated opens are cheap.

**Blocked by:** 26 Sandboxed render, two-scope CSP, link interception

**Status:** ready-for-agent

- [ ] probe suite (XSS/mXSS/CSS-bypass) passes; no probe survives with executable markup
- [ ] render cache keyed by message + sanitization policy version; invalidation on policy bump
- [ ] manual smoke renders the hostile corpus in-browser with the sandbox confirmed
