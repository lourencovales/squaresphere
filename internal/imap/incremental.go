// This file implements the incremental half of mailbox sync: the validation
// ladder that decides whether the envelope cache is still valid, and the
// CONDSTORE patch that fetches only what changed. It never fetches a message
// body, and it never deletes individual rows — expunge handling is ticket 17.
package imap

import (
	"context"
	"fmt"
	"log/slog"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// chooseBranch applies the sync validation ladder to the mailbox's cached index
// and its fresh SELECT data. It never fetches; it only names the rung the sync
// should take:
//
//   - UIDVALIDITY changed          -> BranchWipe (cache is keyed to the old one)
//   - HIGHESTMODSEQ unchanged      -> BranchValid (nothing can have changed)
//   - no message expunged          -> BranchPatch (fetch the CHANGEDSINCE delta)
//   - anything else                -> BranchRebuild
//
// A cached HIGHESTMODSEQ of zero means the prior sync could not track mod
// sequences (no CONDSTORE), so the ladder cannot patch and rebuilds. A fresh
// HIGHESTMODSEQ of zero likewise means the server cannot track mod sequences
// now, so the patch rung is skipped even when the cached value is non-zero.
func chooseBranch(prev MailboxState, sel *goimap.SelectData) SyncBranch {
	if sel.UIDValidity != prev.UIDValidity {
		return BranchWipe
	}
	if prev.Syncing {
		// A prior progressive cold sync never finished, so the cache is partial;
		// rebuild it rather than trusting a valid/patch rung against half a
		// mailbox.
		return BranchRebuild
	}
	if prev.HighestModSeq != 0 && sel.HighestModSeq == prev.HighestModSeq {
		return BranchValid
	}
	if prev.HighestModSeq != 0 && sel.HighestModSeq != 0 && appendOnly(prev, sel) {
		return BranchPatch
	}
	return BranchRebuild
}

// appendOnly reports whether sel added messages to prev without expunging any:
// UIDNEXT did not go backwards and the message count grew by exactly the number
// of UIDs handed out since the last sync. A flag-only change allocates no UIDs
// and leaves the count unchanged, so it is append-only too and patches through
// CHANGEDSINCE rather than rebuilding.
func appendOnly(prev MailboxState, sel *goimap.SelectData) bool {
	if sel.UIDNext < goimap.UID(prev.UIDNext) {
		return false
	}
	added := uint64(sel.UIDNext) - uint64(prev.UIDNext)
	return uint64(sel.NumMessages) == uint64(prev.Exists)+added
}

// patch fetches every message whose mod-sequence is greater than the cached
// HIGHESTMODSEQ and upserts it, so an appended message and a changed flag both
// land in the cache without re-fetching the mailbox. The caller guarantees
// through the ladder that no message was expunged, so the cache stays complete.
func (s *Syncer) patch(ctx context.Context, conn MailboxConn, userID int64, mailbox string, sel *goimap.SelectData, prev MailboxState) (SyncResult, error) {
	changed, err := conn.FetchChangedListMetadata(prev.HighestModSeq)
	if err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: fetch changed since %d: %w", mailbox, prev.HighestModSeq, err)
	}

	result := SyncResult{UIDValidity: sel.UIDValidity, Exists: sel.NumMessages, Branch: BranchPatch}
	for _, m := range changed {
		if err := ctx.Err(); err != nil {
			return SyncResult{}, err
		}
		record := envelopeRecord(userID, mailbox, sel.UIDValidity, m)
		if err := s.envelopes.Upsert(ctx, record); err != nil {
			return SyncResult{}, fmt.Errorf("imap: sync %q: cache uid %d: %w", mailbox, m.UID, err)
		}
		s.logDegradedDecode(ctx, mailbox, record, slog.LevelDebug)
		result.Cached++
	}

	if err := s.index.Update(ctx, stateFrom(userID, mailbox, sel)); err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: update index: %w", mailbox, err)
	}
	return result, nil
}

// FetchChangedListMetadata fetches list metadata for every message whose
// mod-sequence is greater than since, using CONDSTORE's CHANGEDSINCE modifier.
// The mailbox must have been selected with CONDSTORE (Conn.Select does when the
// server advertises it). Unlike a UID list it is a single bounded fetch, so the
// patch path transfers only the changed messages.
func (c *Conn) FetchChangedListMetadata(since uint64) ([]FetchedMessage, error) {
	opts := listMetadataOptions()
	opts.ModSeq = true        // record the new mod-sequence so the next patch is bounded
	opts.ChangedSince = since // CONDSTORE: only messages changed after the last sync
	var set goimap.UIDSet
	set.AddRange(1, 0) // 1:* — every UID, narrowed by CHANGEDSINCE

	var bufs []*imapclient.FetchMessageBuffer
	err := c.runBounded(func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(set, opts).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: fetch changed since %d: %w", since, err)
	}
	return decodeListMetadata(bufs), nil
}
