# 19: Message view UI (text)

**What to build:** The user reads a message in the browser, as plain text at first.

**Blocked by:** 18 Message open fetch and streaming parse

**Status:** ready-for-agent

- [ ] message view renders decoded headers and the plain body (or plaintext fallback), with prev/next navigation
- [ ] truncation and parse errors surfaced, not swallowed
- [ ] manual smoke against corpus messages passes
