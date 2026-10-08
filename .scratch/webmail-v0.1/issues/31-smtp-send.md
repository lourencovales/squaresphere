# 31: SMTP send path

**What to build:** The app sends mail through Postfix submission using the session password.

**Blocked by:** 30 Reply/forward: quoting and threading, 09 Login/logout flow, auth guard, CSRF

**Status:** ready-for-agent

- [ ] go-smtp DialStartTLS(host:587), AUTH PLAIN with LOGIN fallback, EHLO, MAIL with SIZE, RCPT, DATA streaming; timeouts respected
- [ ] AUTH failure and relay-denied mapped to actionable per-recipient errors; network failure mid-send doesn't lose compose content
- [ ] end-to-end send round-trip through the provided mail server: message lands in the recipient account's INBOX
