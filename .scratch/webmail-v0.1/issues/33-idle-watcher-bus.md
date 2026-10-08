# 33: IDLE watcher and update bus

**What to build:** A per-user IDLE connection pushes mailbox-change events onto an in-process bus, so the UI can update without polling.

**Blocked by:** 10 Bounded per-user connection pool with reconnect, 16 Incremental sync: CHANGEDSINCE and flags

**Status:** ready-for-agent

- [ ] one IDLE connection per user (within the pool budget), issuing IDLE and re-issuing on NOTIFY/expiry; re-SELECT + UIDVALIDITY recheck on reconnect
- [ ] change events published to the update bus (in-process pub/sub) with mailbox + change kind
- [ ] integration test receives an IDLE event after an external append
