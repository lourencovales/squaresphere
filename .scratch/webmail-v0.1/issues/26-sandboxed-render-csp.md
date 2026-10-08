# 26: Sandboxed render, two-scope CSP, link interception

**What to build:** Sanitized HTML renders inside a script-less sandboxed iframe under a strict CSP, and external links warn before leaving.

**Blocked by:** 25 Remote content blocking and cid resolution

**Status:** ready-for-agent

- [ ] iframe srcdoc with sandbox="" (no allow-scripts/allow-same-origin/allow-forms); auto-fit height
- [ ] message iframe CSP default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; parent app CSP from the global policy; the two scopes stay distinct (ADR-0005)
- [ ] external http(s) links wrapped at sanitize time with a data-external marker + parent confirm handler; javascript: never survives
- [ ] html/template autoescaping used throughout
