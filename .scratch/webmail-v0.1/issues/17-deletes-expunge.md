# 17: Deletes: UID EXPUNGE

**What to build:** Messages deleted or moved are removed from the cache correctly, so the list never shows ghosts.

**Blocked by:** 16 Incremental sync: CHANGEDSINCE and flags

**Status:** done

- [x] UID EXPUNGE (UIDPLUS) used for deletes; cache rows removed by UID, not sequence position
- [x] fallback path (UID SEARCH 1:last + diff) when UIDPLUS is unavailable
- [x] integration test: an expunged message disappears from list and cache
