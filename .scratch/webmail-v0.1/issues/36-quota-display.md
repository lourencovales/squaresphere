# 36: Quota display

**What to build:** The user sees their mailbox quota.

**Blocked by:** 12 Folder tree UI

**Status:** in-review

- [x] GETQUOTAROOT parsed and displayed (used/limit) in the folder pane
- [x] graceful 'unavailable' state when the server doesn't advertise QUOTA
- [x] integration test against the provided mail server (QUOTA is absent there, so exercise the graceful-unavailable path)
