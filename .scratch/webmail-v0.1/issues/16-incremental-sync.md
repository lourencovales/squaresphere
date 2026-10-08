# 16: Incremental sync: CHANGEDSINCE and flags

**What to build:** After the first sync, reopening a mailbox patches only what changed, using the Roundcube-style validation ladder.

**Blocked by:** 14 Initial sync and paginated envelope fetch

**Status:** done

- [x] CONDSTORE CHANGEDSINCE fetches changed flags; ladder: HIGHESTMODSEQ unchanged -> valid, UIDNEXT+EXISTS append-only -> patch, else rebuild; UIDVALIDITY change wipes the mailbox cache
- [x] flag changes reflected in cache and list
- [x] unit tests cover every ladder branch; integration test covers an append plus a flag change
