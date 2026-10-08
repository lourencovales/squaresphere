# 13: Mailbox index and envelope cache repositories

**What to build:** The Postgres cache layer stores per-mailbox sync state and per-message list metadata under the composite key, so lists can be served without IMAP.

**Blocked by:** 06 Store scaffolding and user/session repositories, 11 Folder model and LIST discovery

**Status:** ready-for-agent

- [ ] mailbox index repo: get/update UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ, EXISTS per (user, mailbox)
- [ ] envelope cache repo: upsert/list/delete rows keyed (user_id, mailbox, uidvalidity, uid); never keyed on sequence numbers
- [ ] repo tests pass against dev Postgres
