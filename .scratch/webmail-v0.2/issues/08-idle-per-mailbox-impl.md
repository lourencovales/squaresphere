# 08: Implement per-mailbox IDLE

**Type:** task
**Blocked by:** 07
**Status:** resolved

**What to build:** the policy from ticket 07 — watchers keyed per user+mailbox within a bounded connection budget, with LRU eviction or polling degradation past the cap. Drive with the `tdd` skill.

- [x] watcher keyed per user+mailbox; changes in a watched non-selected folder push live
- [x] connection count stays within the pool/registry budget under many folders
- [x] eviction/degradation path is tested, not just the happy path
- [x] integration test receives an event from a second watched mailbox

## Resolution (2026-10-10)

Implemented on branch `pi-subagents/t08-8fe3f36-d266-s0-t0` (`ecdd32a6`), merged to `v0.2` (`65ae180`). Watcher manager keyed per user+mailbox; INBOX plus the viewed folder, cap 2 with LRU eviction that never evicts INBOX; one bus per user (contract unchanged); per-user stop on grace/logout/close. The reviewer's P2 degradation-branch gap is closed by `ce53e99` (`MaxWatchersPerUser: 1` characterization test). Independent review: **OK with notes**; the multi-tab watcher ping-pong is inherent to the chosen cap-2 policy. Unit + integration green serially.
