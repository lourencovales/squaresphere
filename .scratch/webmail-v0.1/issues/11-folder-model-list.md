# 11: Folder model and LIST discovery

**What to build:** The app discovers the user's mailboxes, including special-use folders, as domain folders.

**Blocked by:** 10 Bounded per-user connection pool with reconnect

**Status:** ready-for-agent

- [ ] IMAP LIST parsed into a folder model with name, delimiter, hierarchy, and special-use attributes (\Sent, \Drafts, \Trash, \Junk)
- [ ] tests cover nested mailboxes and a server without special-use support (fallback by name)
