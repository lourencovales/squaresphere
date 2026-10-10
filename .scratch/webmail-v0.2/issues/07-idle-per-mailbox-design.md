# 07: Per-user+mailbox IDLE policy (design)

**Type:** grilling
**Blocked by:** none
**Status:** resolved

## Question

The IDLE watcher is keyed per user and re-pointed at the most recently selected folder, so at most one mailbox is live and other folders' changes are not pushed. Decide the policy that removes the "per user, not per mailbox" limitation without unbounded connections:

- which folders get a live watcher (INBOX + selected? a cap of N per user? every folder?);
- what happens past the cap — least-recently-used eviction, or degrade to polling;
- churn under rapid folder switching, and reconnect/UIDVALIDITY recheck behaviour;
- interaction with the pool registry (v0.1 ticket 44), whose budget bounds the pool.

Feeds ticket 08. Changing the watcher key is a locked-ish decision — offer an ADR if it alters the bus contract.

## Answer (2026-10-10)

A live watcher runs on **INBOX plus the folder the browser currently views** (cap 2 per user). The watcher manager is keyed per user+mailbox (not per user); switching the selected folder establishes/tears down the selected-folder watcher under LRU eviction, and INBOX stays watched. Folders beyond the cap are not live — they update on the next fetch. The connection budget stays inside the pool registry's bound.
