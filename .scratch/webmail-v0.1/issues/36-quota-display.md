# 36: Quota display

**What to build:** The user sees their mailbox quota.

**Blocked by:** 12 Folder tree UI

**Status:** ready-for-agent

- [ ] GETQUOTAROOT parsed and displayed (used/limit) in the folder pane
- [ ] graceful 'unavailable' state when the server doesn't advertise QUOTA
- [ ] integration test against the provided mail server (QUOTA is absent there, so exercise the graceful-unavailable path)
