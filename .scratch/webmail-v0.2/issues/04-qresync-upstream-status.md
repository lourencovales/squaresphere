# 04: go-imap/v2 QRESYNC upstream status

**Type:** research
**Blocked by:** none
**Status:** resolved

## Question

ADR 0007 deferred full QRESYNC/VANISHED because client support in `go-imap/v2` was unmerged upstream. Does that support exist now? If it does, is replacing the `UID SEARCH 1:last`-and-diff expunge fallback worth folding into the sync rewrite (tickets 05/06), or does it stay deferred?

**Answer records:** yes/no, the exact version/PR, and a one-line recommendation on whether the sync rewrite should consume it. Feeds ticket 05 but does not block it.

## Answer (verified 2026-10-10)

**No — upstream go-imap/v2 still has no client QRESYNC/VANISHED.** The latest published release is still `v2.0.0-beta.8` (releases page); no release note mentions client QRESYNC/VANISHED (`beta.1` only notes that QRESYNC capability implies CONDSTORE). The repo already pins `v2.0.0-beta.8`, i.e. the newest upstream line — there is nothing newer to consume.

A third-party fork, `github.com/mailnite/go-imap/v2`, advertises a `QResyncOptions` type (pkg.go.dev, Aug 2026), confirming QRESYNC was implemented out-of-tree, not upstream.

**Decision:** ADR 0007's deferral stands. Do not consume QRESYNC in the sync rewrite (tickets 05/06); keep the CONDSTORE `CHANGEDSINCE` patch path and the `MailboxConn` seam so a QRESYNC SELECT can slot in later. If it is ever needed before upstream ships: wait for PR #757 to merge, or adopt the fork after a supply-chain review.

Sources: https://github.com/emersion/go-imap/releases ; https://pkg.go.dev/github.com/mailnite/go-imap/v2
