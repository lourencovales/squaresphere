# 28: Message writer: MIME construction and injection guards

**What to build:** The app can construct correct outgoing MIME messages, safely, independent of any UI.

**Blocked by:** 01 Module, project layout, and config

**Status:** ready-for-agent

- [ ] multipart/alternative text+html construction with go-message writer; RFC 2047 subject encoding; attachment MIME
- [ ] CR/LF stripped or rejected on every header value (CVE-2024-6923 class); unit tests assert injection attempts cannot escape headers
- [ ] writer round-trip test: parsed output equals the intended structure
