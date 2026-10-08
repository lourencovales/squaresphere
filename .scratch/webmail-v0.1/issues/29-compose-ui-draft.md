# 29: Compose UI and draft save

**What to build:** The user can compose a message and have it saved to \Drafts.

**Blocked by:** 28 Message writer: MIME construction and injection guards, 12 Folder tree UI

**Status:** ready-for-agent

- [ ] compose UI (htmx) with to/cc/bcc/subject/body, plain or html body, attachments with size caps and progress
- [ ] draft saved via IMAP APPEND to the \Drafts special-use folder, overwriting the previous draft
- [ ] network failure keeps compose content; integration test round-trips a draft
