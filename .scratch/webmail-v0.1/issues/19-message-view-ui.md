# 19: Message view UI (text)

**What to build:** The user reads a message in the browser, as plain text at first.

**Blocked by:** 18 Message open fetch and streaming parse

**Status:** in-review

- [x] message view renders decoded headers and the plain body (or plaintext fallback), with prev/next navigation
- [x] truncation and parse errors surfaced, not swallowed
- [x] manual smoke against corpus messages passes
