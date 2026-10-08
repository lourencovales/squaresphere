# 04: Dev fixtures: seed corpus into provided accounts

**What to build:** Each provided account can be seeded with a deterministic message corpus by IMAP APPEND and reset again, so parsing and list tests have stable material.

**Blocked by:** 03 Dev environment: provided mail server and local Postgres

**Status:** ready-for-agent

- [ ] scripts/seed-mail.sh APPENDs a ~50-message corpus into INBOX for a named account, covering multipart/alternative, malformed base64, RFC 2047 subjects, missing charset, message/rfc822 attachment, html-only, and empty body
- [ ] idempotent reset (expunge the seeded messages) so tests re-run cleanly; an already-seeded corpus is not duplicated
- [ ] one account per parallel lane: seeding test1 does not touch test2 or test3
- [ ] verified against the provided server (INBOX count matches the seeded corpus)
