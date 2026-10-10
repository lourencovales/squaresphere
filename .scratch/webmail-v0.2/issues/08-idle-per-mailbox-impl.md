# 08: Implement per-mailbox IDLE

**Type:** task
**Blocked by:** 07
**Status:** open

**What to build:** the policy from ticket 07 — watchers keyed per user+mailbox within a bounded connection budget, with LRU eviction or polling degradation past the cap. Drive with the `tdd` skill.

- [ ] watcher keyed per user+mailbox; changes in a watched non-selected folder push live
- [ ] connection count stays within the pool/registry budget under many folders
- [ ] eviction/degradation path is tested, not just the happy path
- [ ] integration test receives an event from a second watched mailbox
