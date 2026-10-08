# 34: Realtime UI updates

**What to build:** New mail and flag changes appear in the UI without a manual refresh.

**Blocked by:** 33 IDLE watcher and update bus, 15 Message list UI with pagination

**Status:** ready-for-agent

- [ ] folder unread badges and the open message list refresh via htmx OOB swaps driven by the update bus
- [ ] no polling fallback needed; updates don't clobber in-progress compose
- [ ] manual smoke: external delivery updates the list within seconds
