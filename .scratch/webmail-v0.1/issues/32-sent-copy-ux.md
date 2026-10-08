# 32: Sent copy and send failure UX

**What to build:** Sent mail is filed in \Sent and send failures are recoverable in the UI.

**Blocked by:** 31 SMTP send path

**Status:** ready-for-agent

- [ ] after 250, APPEND the message to the \Sent special-use folder resolved via folder discovery
- [ ] toast with server message on failure, compose content retained, retry works; size-limit rejection handled
- [ ] integration test asserts the Sent copy exists
