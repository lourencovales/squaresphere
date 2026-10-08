# 04: Dev fixtures: seeded users and message corpus

**What to build:** The dev stack seeds exactly two users and a corpus of MIME-shaped messages, so every parsing and list test has stable material.

**Blocked by:** 03 Dev mail stack (compose)

**Status:** ready-for-agent

- [ ] seeds exactly user1@example.test and user2@example.test, password 'secret' (matching the Phase 1 gate)
- [ ] corpus of ~50 messages in INBOX covering multipart/alternative, malformed base64, RFC 2047 subjects, missing charset, message/rfc822 attachment, html-only, empty body
- [ ] idempotent seed/reset scripts (scripts/seed-mail.sh, scripts/import-corpus.sh); corpus visible in the seeded INBOX
