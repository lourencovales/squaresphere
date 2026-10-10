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
}

// FlagConn is the connection subset flag toggling needs: select the mailbox (so
// the UIDVALIDITY is known for the cache key), and STORE one flag by UID. It is
// an interface so the flow can be unit-tested, and *Conn implements it.
type FlagConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	UIDValidity() uint32
	StoreFlagged(set goimap.UIDSet, flagged bool) error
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
	if err := conn.StoreFlagged(set, flagged); err != nil {
		return fmt.Errorf("imap: flag %q: store: %w", mailbox, err)
	}
	if err := f.envelopes.SetFlag(ctx, userID, mailbox, conn.UIDValidity(), uid, FlagFlagged, flagged); err != nil {
		return fmt.Errorf("imap: flag %q: update cached uid %d: %w", mailbox, uid, err)
	}
	return nil
}

// StoreFlagged adds or removes \Flagged on the messages in set, a UID set. It
// is the STORE half of the star toggle and never touches a sequence number.
func (c *Conn) StoreFlagged(set goimap.UIDSet, flagged bool) error {
	op := goimap.StoreFlagsAdd
	if !flagged {
		op = goimap.StoreFlagsDel
	}
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, func() error {
		return c.client.c.Store(set, &goimap.StoreFlags{
			Op:     op,
			Flags:  []goimap.Flag{goimap.FlagFlagged},
			Silent: true,
		}, nil).Close()
	})
}
