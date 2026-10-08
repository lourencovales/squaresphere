# 35: Search over cached envelopes with IMAP fallback

**What to build:** The user can search messages, served from the cache and falling back to the server.

**Blocked by:** 15 Message list UI with pagination

**Status:** ready-for-agent

- [x] server-side SEARCH over cached envelopes (subject/from/to/date/flag) with results paginated
- [x] IMAP SEARCH/ESEARCH fallback when the cache can't answer; client-side sort fallback if SORT is unavailable
- [x] integration test: search finds a known corpus message both warm and cold
