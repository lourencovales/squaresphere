# 44: Per-user IMAP pool registry (connection owner)

**What to build:** A concurrency-safe registry that owns one `imap.Pool` per user, so connections are genuinely reused across requests instead of built per request. It creates a pool lazily on first use, returns the caller's existing pool afterwards, closes and evicts a user's pool on logout, and idle-evicts pools that have gone unused.

**Blocked by:** 10 Bounded per-user connection pool

**Status:** ready-for-agent

- [ ] Registry keyed by user, safe under concurrent access from multiple requests, with no double-create race
- [ ] Pool created lazily on first use and reused thereafter (proven by a dial-count assertion)
- [ ] `CloseUser` closes and removes a user's pool; invoked on logout
- [ ] Idle eviction closes pools unused beyond a configured timeout, without closing one that is checked out
- [ ] Implements the folder-source seam introduced by ticket 12, so production `/mail` renders real folders
- [ ] Unit tests with a fake dialer plus an integration test against the provided server; no credential values committed
- [ ] Usable by ticket 14 (initial sync), which needs the same per-user connection owner

**Note:** discovered while implementing ticket 12. Ticket 10 delivered `imap.Pool`, but nothing owns pool lifetime — ticket 12 cannot supply a production folder source without it. Added to phase 2 of the plan of record as task 2.5.
