# 14: Initial sync and paginated envelope fetch

**What to build:** Opening a mailbox for the first time fetches only list metadata and writes it to the cache, page by page.

**Blocked by:** 13 Mailbox index and envelope cache repositories, 44 Per-user IMAP pool registry (connection owner)

**Status:** ready-for-agent

- [ ] uses UID FETCH of BODY.PEEK[HEADER.FIELDS (...)] + BODYSTRUCTURE + FLAGS + INTERNALDATE + RFC822.SIZE; no body fetch for lists
- [ ] page-size + 1 lookahead pagination; cache write on each page
- [ ] cold-sync integration test: a 200-message mailbox pages correctly; the second page is correct
