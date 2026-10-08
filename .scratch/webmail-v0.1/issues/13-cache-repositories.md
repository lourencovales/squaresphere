# 13: Mailbox index and envelope cache repositories

**What to build:** The Postgres cache layer stores per-mailbox sync state and per-message list metadata under the composite key, so lists can be served without IMAP.

**Blocked by:** 06 Store scaffolding and user/session repositories, 11 Folder model and LIST discovery

**Status:** done

- [x] mailbox index repo: get/update UIDVALIDITY, UIDNEXT, HIGHESTMODSEQ, EXISTS per (user, mailbox)
- [x] envelope cache repo: upsert/list/delete rows keyed (user_id, mailbox, uidvalidity, uid); never keyed on sequence numbers
- [x] repo tests pass against dev Postgres
