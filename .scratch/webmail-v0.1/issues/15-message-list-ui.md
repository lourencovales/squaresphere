# 15: Message list UI with pagination

**What to build:** The user sees a paginated message list for a folder, rendered from the cache.

**Blocked by:** 14 Initial sync and paginated envelope fetch

**Status:** ready-for-agent

- [ ] list columns (from/subject/date/size/flags) render from cached envelopes; unread and flagged states visible
- [ ] pagination controls drive htmx requests; empty and loading states handled
- [ ] warm-cache page renders with zero IMAP fetch (assertion in test)
