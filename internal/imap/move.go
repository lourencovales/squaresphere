// This file implements moving messages: RFC 6851 UID MOVE plus the cache
// bookkeeping a move needs. A move is the one triage action whose result the
// cache cannot derive — the server assigns the destination new UIDs — so the
// source rows are dropped and the destination's mailbox index is invalidated
// rather than patched. The destination then cold-syncs on its next open and
// learns the new UIDVALIDITY and UIDNEXT from the server.
//
// D10 allows MOVE only. There is no COPY+STORE+EXPUNGE fallback: it is three
// commands instead of one, it leaves the source's \Deleted state as a side
// effect, and it cannot report which destination UIDs were created. A server
// without the extension gets ErrMoveUnsupported and no command at all.
//
// Every command addresses messages by UID, never by sequence number, which is
// session-scoped and reshuffles on EXPUNGE (ADR-0002). The cache is reached only
// through the narrow EnvelopeDeleter and MailboxInvalidator seams, so this
// package keeps no database dependency.
package imap

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	goimap "github.com/emersion/go-imap/v2"
)

// ErrMoveUnsupported reports that the server does not advertise MOVE (RFC
// 6851), so messages cannot be moved at all and no move command was sent.
// D10 forbids a COPY+STORE+EXPUNGE fallback, so this is a refusal rather than a
// reason to take a longer path.
var ErrMoveUnsupported = errors.New("imap: server does not support MOVE")

// errMoveNoUIDs reports a move of nothing. Unlike a delete, which may be a
// no-op, a move towards a destination with no messages is a caller bug: it must
// not select a mailbox or send a command that could move everything.
var errMoveNoUIDs = errors.New("imap: move requires at least one uid")

// MailboxInvalidator deletes a mailbox's cached index row keyed by
// (userID, mailbox). internal/cache's IndexStore.Invalidate is the production
// store; the caller adapts it to this narrow seam. A mailbox with no row is not
// an error, so a second move into the same destination invalidates it again
// without failing.
type MailboxInvalidator interface {
	Invalidate(ctx context.Context, userID int64, mailbox string) error
}

// MoveConn is the connection subset moving needs: select the source mailbox (so
// the UIDVALIDITY the cache is keyed by is known), probe for MOVE, and send one
// UID MOVE. It is an interface so the flow can be unit-tested, and *Conn
// implements it.
type MoveConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	UIDValidity() uint32
	SupportsMove(ctx context.Context) (bool, error)
	Move(set goimap.UIDSet, dest string) error
}

// MoveResult reports a completed move: the source UIDs that were moved, whose
// cache rows were dropped. The destination UIDs are not reported because the
// server assigns them and the destination is re-synced, not patched.
type MoveResult struct {
	Moved []goimap.UID
}

// Mover moves messages through the injected cache seams.
type Mover struct {
	envelopes EnvelopeDeleter
	mailboxes MailboxInvalidator
	logger    *slog.Logger
}

// NewMover returns a Mover that removes source cache rows through envelopes and
// invalidates the destination's index row through mailboxes. A nil logger
// discards the cache-cleanup warnings.
func NewMover(envelopes EnvelopeDeleter, mailboxes MailboxInvalidator, logger *slog.Logger) *Mover {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Mover{envelopes: envelopes, mailboxes: mailboxes, logger: logger}
}

// Move moves uids from mailbox into dest with one UID MOVE. It selects the
// source mailbox once, refuses when the server does not advertise MOVE, and
// refuses an empty set. After the move it drops the source rows and invalidates
// the destination's index row; conn is borrowed and never released.
//
// The IMAP move is authoritative, so a source row that cannot be dropped is
// logged and the move is still reported as successful: the next sync reconciles
// the source. The destination invalidation is not optional — the cache cannot
// know the destination's new UIDVALIDITY or which UIDs the messages landed on —
// so a failure there is returned and the caller must treat the destination list
// as stale, even though the messages did move.
func (m *Mover) Move(ctx context.Context, conn MoveConn, userID int64, mailbox string, uids []uint32, dest string) (MoveResult, error) {
	if len(uids) == 0 {
		return MoveResult{}, errMoveNoUIDs
	}
	if _, err := conn.Select(ctx, mailbox); err != nil {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: select: %w", mailbox, dest, err)
	}
	supported, err := conn.SupportsMove(ctx)
	if err != nil {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: capability: %w", mailbox, dest, err)
	}
	if !supported {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: %w", mailbox, dest, ErrMoveUnsupported)
	}

	if err := conn.Move(goimap.UIDSetNum(uidsToIMAP(uids)...), dest); err != nil {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: %w", mailbox, dest, err)
	}
	result := MoveResult{Moved: uidsToIMAP(uids)}

	// The UIDVALIDITY the source was just selected under is the one its cache
	// rows are keyed by, so a folder recreated since the last sync is not
	// mistaken for the one the move emptied.
	uidValidity := conn.UIDValidity()
	for _, uid := range result.Moved {
		if err := m.envelopes.Delete(ctx, userID, mailbox, uidValidity, uint32(uid)); err != nil {
			m.logger.WarnContext(ctx, "imap: move: drop cached source row",
				"user_id", userID, "mailbox", mailbox, "uid", uint32(uid), "destination", dest, "error", err)
		}
	}

	if err := m.mailboxes.Invalidate(ctx, userID, dest); err != nil {
		return result, fmt.Errorf("imap: move %q to %q: invalidate destination: %w", mailbox, dest, err)
	}
	return result, nil
}

// SupportsMove reports whether the server advertises the MOVE extension (RFC
// 6851). The answer is asked once per connection and cached: a page render and
// the move it precedes both ask, and capabilities cannot change on an
// authenticated connection. The probe is bounded by ctx and the pool's command
// timeout like every other pooled command.
func (c *Conn) SupportsMove(ctx context.Context) (bool, error) {
	if c.moveSupport != nil {
		return *c.moveSupport, nil
	}
	caps, err := c.capability(ctx)
	if err != nil {
		return false, err
	}
	supported := caps.Has(goimap.CapMove)
	c.moveSupport = new(supported)
	return supported, nil
}

// Move issues one UID MOVE of set into dest, bounded by the pool's command
// timeout.
//
// It refuses unless a prior SupportsMove on this connection confirmed the
// extension. go-imap's client silently falls back to COPY + STORE \Deleted +
// EXPUNGE when its capability set lacks MOVE, and D10 forbids that path, so the
// guard is what keeps the fallback unreachable rather than a comment asking
// callers to probe first.
func (c *Conn) Move(set goimap.UIDSet, dest string) error {
	if c.moveSupport == nil || !*c.moveSupport {
		return ErrMoveUnsupported
	}
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, func() error {
		_, err := c.client.c.Move(set, dest).Wait()
		return err
	})
}
