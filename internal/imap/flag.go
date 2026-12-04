// This file implements toggling message flags over IMAP STORE. It is the star
// half of the message actions: a control or shortcut asks for \Flagged to be
// set or cleared, and the same call records the change in the envelope cache so
// the list reflects it without a resync.
//
// Like delete, every command addresses messages by UID and the cached row is
// updated by UID, never by sequence number (ADR-0002). The cache is reached only
// through the narrow EnvelopeFlagger seam, so this package keeps no database
// dependency.
package imap

import (
	"context"
	"fmt"

	goimap "github.com/emersion/go-imap/v2"
)

// EnvelopeFlagger sets or clears one flag bit on a cached envelope row keyed by
// (userID, mailbox, uidValidity, uid). internal/cache's EnvelopeRepository
// satisfies it directly; a caller may also adapt another store to the seam.
type EnvelopeFlagger interface {
	SetFlag(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32, flag int32, on bool) error
	// SetFlags applies the same change to a whole UID set in one write, so a
	// batch star toggle does not cost one cache round trip per message, and
	// reports how many cached rows it matched.
	SetFlags(ctx context.Context, userID int64, mailbox string, uidValidity uint32, uids []uint32, flag int32, on bool) (int64, error)
}

// FlagConn is the connection subset flag toggling needs: select the mailbox (so
// the UIDVALIDITY is known for the cache key), and STORE one flag by UID. It is
// an interface so the flow can be unit-tested, and *Conn implements it.
type FlagConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	UIDValidity() uint32
	StoreFlagged(ctx context.Context, set goimap.UIDSet, flagged bool) error
}

// Flagger toggles message flags through the injected cache seam.
type Flagger struct {
	envelopes EnvelopeFlagger
}

// NewFlagger returns a Flagger that records flag changes through envelopes.
func NewFlagger(envelopes EnvelopeFlagger) *Flagger {
	return &Flagger{envelopes: envelopes}
}

// SetFlagged sets (flagged=true) or clears (flagged=false) \Flagged on uid in
// mailbox via UID STORE, then updates the cached flag bit. The mailbox is
// selected by this call; the UID is written to the cache under the UIDVALIDITY
// the SELECT reported, so a folder recreated with a new UIDVALIDITY is never
// updated under the old one. conn is borrowed and never released.
func (f *Flagger) SetFlagged(ctx context.Context, conn FlagConn, userID int64, mailbox string, uid uint32, flagged bool) error {
	if _, err := conn.Select(ctx, mailbox); err != nil {
		return fmt.Errorf("imap: flag %q: select: %w", mailbox, err)
	}
	set := goimap.UIDSetNum(goimap.UID(uid))
	if err := conn.StoreFlagged(ctx, set, flagged); err != nil {
		return fmt.Errorf("imap: flag %q: store: %w", mailbox, err)
	}
	if err := f.envelopes.SetFlag(ctx, userID, mailbox, conn.UIDValidity(), uid, FlagFlagged, flagged); err != nil {
		return fmt.Errorf("imap: flag %q: update cached uid %d: %w", mailbox, uid, err)
	}
	return nil
}

// SetFlaggedMany is SetFlagged for a selection: it selects the mailbox once,
// sends one UID STORE naming the whole set, and applies the flag bit to every
// cached row in one cache write. STORE is one command for the set, so a twenty-
// message selection costs the same number of IMAP commands as a one-message
// toggle. It returns how many cached rows the write matched: a UID the server
// no longer holds was never cached, so the count is what the list can honestly
// report, not simply the size of the set asked for. An empty set is a no-op:
// nothing is selected and nothing is written. conn is borrowed and never
// released.
func (f *Flagger) SetFlaggedMany(ctx context.Context, conn FlagConn, userID int64, mailbox string, uids []uint32, flagged bool) (int64, error) {
	if len(uids) == 0 {
		return 0, nil
	}
	if _, err := conn.Select(ctx, mailbox); err != nil {
		return 0, fmt.Errorf("imap: flag %q: select: %w", mailbox, err)
	}
	set := goimap.UIDSetNum(uidsToIMAP(uids)...)
	if err := conn.StoreFlagged(ctx, set, flagged); err != nil {
		return 0, fmt.Errorf("imap: flag %q: store: %w", mailbox, err)
	}
	n, err := f.envelopes.SetFlags(ctx, userID, mailbox, conn.UIDValidity(), uids, FlagFlagged, flagged)
	if err != nil {
		return 0, fmt.Errorf("imap: flag %q: update %d cached uids: %w", mailbox, len(uids), err)
	}
	return n, nil
}

// uidsToIMAP widens the server's UID set into the protocol's UID type, which the
// STORE and MOVE commands and the cache paths all address messages by.
func uidsToIMAP(uids []uint32) []goimap.UID {
	out := make([]goimap.UID, len(uids))
	for i, uid := range uids {
		out[i] = goimap.UID(uid)
	}
	return out
}

// uidsToUint32 is the inverse of uidsToIMAP: the wire-level UIDs a server
// reported, in the plain numbers the flow's own signatures carry.
func uidsToUint32(uids []goimap.UID) []uint32 {
	out := make([]uint32, len(uids))
	for i, uid := range uids {
		out[i] = uint32(uid)
	}
	return out
}

// StoreFlagged adds or removes \Flagged on the messages in set, a UID set. It
// is the STORE half of the star toggle and never touches a sequence number.
func (c *Conn) StoreFlagged(ctx context.Context, set goimap.UIDSet, flagged bool) error {
	op := goimap.StoreFlagsAdd
	if !flagged {
		op = goimap.StoreFlagsDel
	}
	return boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		return c.client.c.Store(set, &goimap.StoreFlags{
			Op:     op,
			Flags:  []goimap.Flag{goimap.FlagFlagged},
			Silent: true,
		}, nil).Close()
	})
}
