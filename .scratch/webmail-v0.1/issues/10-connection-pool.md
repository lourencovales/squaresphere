# 10: Bounded per-user connection pool with reconnect

**What to build:** IMAP work reuses a small bounded pool per user and recovers cleanly across dropped connections.

**Blocked by:** 09 Login/logout flow, auth guard, CSRF

**Status:** ready-for-agent

- [ ] pool caps at 2-3 connections per user (well under the server's per-IP connection limit); acquire/release with context timeouts
- [ ] reconnect re-SELECTs the mailbox and re-checks UIDVALIDITY before reuse
- [ ] concurrency test and reconnect test pass against the provided mail server
