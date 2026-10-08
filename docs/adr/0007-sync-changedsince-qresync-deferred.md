# Incremental sync via UID ranges and CHANGEDSINCE; QRESYNC deferred

Baseline sync uses UID ranges plus CONDSTORE `CHANGEDSINCE` with the sync validation ladder (HIGHESTMODSEQ unchanged → valid; UIDNEXT + EXISTS append-only → patch; else rebuild; UIDVALIDITY change → wipe), and deletions use `UID EXPUNGE` (UIDPLUS). Full QRESYNC/VANISHED is not used in v1 because client support in go-imap/v2 is still unmerged upstream; the fallback is `UID SEARCH 1:last` and diff.

## Consequences

Expunged-message detection costs a search-and-diff round trip when CONDSTORE is unavailable, and this code path is expected to be replaced if QRESYNC client support lands. The validation ladder must be unit-tested before it is trusted.
