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
// A move is reversible, so the result carries what an undo needs to find the
// moved messages again: the destination UIDs when the server reported COPYUID
// (RFC 4315 UIDPLUS), and otherwise their Message-IDs, captured before the
// messages leave the source. MoveBack is the inverse: it resolves whichever
// identity the move recorded and sends the same one UID MOVE the other way.
//
// Every command addresses messages by UID, never by sequence number, which is
// session-scoped and reshuffles on EXPUNGE (ADR-0002). The cache is reached only
// through the narrow EnvelopeDeleter and MailboxIndex seams, so this package
// keeps no database dependency.
package imap

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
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

// MailboxIndex is the mailbox_index surface a move writes: the destination's
// row is dropped, because the cache cannot know its new UIDVALIDITY nor which
// UIDs the messages landed on, and the source's cached count loses the moved
// messages, so the next sync patches the source instead of rebuilding it.
// internal/cache's IndexStore is the production store; the caller adapts it to
// this narrow seam. A mailbox with no row is not an error, so a second move into
// the same destination invalidates it again without failing.
type MailboxIndex interface {
	ExpungeRecorder
	Invalidate(ctx context.Context, userID int64, mailbox string) error
}

// MoveConn is the connection subset moving needs: select the source mailbox (so
// the UIDVALIDITY the cache is keyed by is known), probe for MOVE and UIDPLUS,
// read the moved messages' Message-IDs when the server will not report COPYUID,
// search them by Message-ID for an undo, and send one UID MOVE. It is an
// interface so the flow can be unit-tested, and *Conn implements it.
type MoveConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	UIDValidity() uint32
	SupportsMove(ctx context.Context) (bool, error)
	SupportsUIDPlus(ctx context.Context) (bool, error)
	MessageIDs(ctx context.Context, set goimap.UIDSet) ([]string, error)
	SearchMessageIDs(ctx context.Context, ids []string) ([]goimap.UID, error)
	Move(ctx context.Context, set goimap.UIDSet, dest string) (destUIDs []goimap.UID, err error)
}

// MoveResult reports a completed move: the source UIDs that were moved, whose
// cache rows were dropped, and the identity an undo needs to find them in the
// destination. The destination UIDs are the server's own (COPYUID); the cache
// is not patched with them because the destination is re-synced, not patched.
type MoveResult struct {
	Moved []goimap.UID
	// DestUIDs are the UIDs the destination assigned, as reported by COPYUID.
	// Empty when the server reported none (no UIDPLUS, or a reply without it).
	DestUIDs []goimap.UID
	// MessageIDs are the moved messages' Message-ID headers, captured before the
	// move when the server would not report COPYUID. Empty otherwise.
	MessageIDs []string
}

// Mover moves messages through the injected cache seams.
type Mover struct {
	envelopes EnvelopeDeleter
	mailboxes MailboxIndex
	logger    *slog.Logger
}

// NewMover returns a Mover that removes source cache rows through envelopes and
// writes the index rows of both mailboxes through mailboxes. A nil logger
// discards the cache-cleanup warnings.
func NewMover(envelopes EnvelopeDeleter, mailboxes MailboxIndex, logger *slog.Logger) *Mover {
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

	set := goimap.UIDSetNum(uidsToIMAP(uids)...)
	uidPlus, err := conn.SupportsUIDPlus(ctx)
	if err != nil {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: uidplus: %w", mailbox, dest, err)
	}
	// Only a server that reports COPYUID names the moved messages in the
	// destination's numbering. For any other server the identity an undo needs
	// has to be read out of the source before the messages leave it; a failure
	// there costs the undo, not the move.
	var messageIDs []string
	if !uidPlus {
		messageIDs, err = conn.MessageIDs(ctx, set)
		if err != nil {
			m.logger.WarnContext(ctx, "imap: move: no Message-IDs, the move will not be undoable",
				"user_id", userID, "mailbox", mailbox, "destination", dest, "error", err)
		}
	}

	destUIDs, err := conn.Move(ctx, set, dest)
	if err != nil {
		return MoveResult{}, fmt.Errorf("imap: move %q to %q: %w", mailbox, dest, err)
	}
	result := MoveResult{Moved: uidsToIMAP(uids), DestUIDs: destUIDs, MessageIDs: messageIDs}
	if len(destUIDs) == 0 {
		// Two ways to end up without destination UIDs, and they differ in what
		// the undo can do: a server without UIDPLUS was known in advance, so
		// the Message-IDs stand in; a UIDPLUS server that answered MOVE without
		// a COPYUID leaves the undo with no identity at all.
		if uidPlus {
			m.logger.DebugContext(ctx, "imap: move: server advertised UIDPLUS but reported no COPYUID, the move has no destination UIDs and is not undoable",
				"user_id", userID, "mailbox", mailbox, "destination", dest)
		} else if len(messageIDs) > 0 {
			m.logger.DebugContext(ctx, "imap: move: server reported no COPYUID, the undo resolves by Message-ID",
				"user_id", userID, "mailbox", mailbox, "destination", dest, "messages", len(messageIDs))
		}
	}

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

	// The moved messages have left the source, so its cached count follows them:
	// the next sync's append-only rung compares the server's EXISTS against this
	// count, and one still claiming them would rebuild the whole source folder
	// for a move it already served. Like the row drops above, a failure here is
	// logged rather than returned — the move happened, and the next sync
	// reconciles the source.
	if moved := len(result.Moved); moved > 0 {
		if err := m.mailboxes.RecordExpunged(ctx, userID, mailbox, uint32(moved)); err != nil {
			m.logger.WarnContext(ctx, "imap: move: record the source's expunged count",
				"user_id", userID, "mailbox", mailbox, "destination", dest, "error", err)
		}
	}

	if err := m.mailboxes.Invalidate(ctx, userID, dest); err != nil {
		return result, fmt.Errorf("imap: move %q to %q: invalidate destination: %w", mailbox, dest, err)
	}
	return result, nil
}

// MoveBack moves the messages a completed Move put in mailbox back into dest:
// the inverse of that move. Which messages it moves is decided by what the move
// recorded. When the server reported COPYUID the destination UIDs are sent as
// they are; otherwise the messages are found by Message-ID, and the search
// happens in the mailbox they were moved into, because the source no longer has
// them. The fallback is logged at debug: it is the case where undo pays one
// extra round trip and can miss a message the account itself changed.
//
// A move that recorded neither identity cannot be undone, and says so instead of
// moving anything. conn is borrowed and never released.
func (m *Mover) MoveBack(ctx context.Context, conn MoveConn, userID int64, mailbox string, destUIDs []goimap.UID, messageIDs []string, dest string) (MoveResult, error) {
	uids := destUIDs
	if len(uids) == 0 {
		if len(messageIDs) == 0 {
			return MoveResult{}, fmt.Errorf("imap: move back %q to %q: %w", mailbox, dest, errMoveNoIdentity)
		}
		if _, err := conn.Select(ctx, mailbox); err != nil {
			return MoveResult{}, fmt.Errorf("imap: move back %q to %q: select: %w", mailbox, dest, err)
		}
		resolved, err := conn.SearchMessageIDs(ctx, messageIDs)
		if err != nil {
			return MoveResult{}, fmt.Errorf("imap: move back %q to %q: search message-ids: %w", mailbox, dest, err)
		}
		if len(resolved) == 0 {
			return MoveResult{}, fmt.Errorf("imap: move back %q to %q: %w", mailbox, dest, errMoveMessagesGone)
		}
		m.logger.DebugContext(ctx, "imap: move back: resolving the inverse by Message-ID",
			"user_id", userID, "mailbox", mailbox, "destination", dest,
			"searched", len(messageIDs), "found", len(resolved))
		uids = resolved
	}
	return m.Move(ctx, conn, userID, mailbox, uidsToUint32(uids), dest)
}

// The refusals an undo gets. They are sentinel values so the handler keeps one
// place that turns them into the user-facing notice.
var (
	// errMoveNoIdentity reports an undo whose move recorded neither the
	// destination UIDs nor the Message-IDs, so nothing names the messages.
	errMoveNoIdentity = errors.New("no recorded identity for the moved messages")
	// errMoveMessagesGone reports an undo whose Message-ID search found nothing:
	// the messages are no longer where the move put them.
	errMoveMessagesGone = errors.New("no message in the destination carries the recorded Message-ID")
)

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
// timeout, and returns the destination UIDs the server reported in COPYUID.
//
// It refuses unless a prior SupportsMove on this connection confirmed the
// extension. go-imap's client silently falls back to COPY + STORE \Deleted +
// EXPUNGE when its capability set lacks MOVE, and D10 forbids that path, so the
// guard is what keeps the fallback unreachable rather than a comment asking
// callers to probe first.
//
// The returned slice is empty when the server reported no COPYUID — a server
// without UIDPLUS answers the MOVE with a bare OK, and the undo then has to
// resolve by Message-ID instead.
func (c *Conn) Move(ctx context.Context, set goimap.UIDSet, dest string) ([]goimap.UID, error) {
	if c.moveSupport == nil || !*c.moveSupport {
		return nil, ErrMoveUnsupported
	}
	var destUIDs []goimap.UID
	err := boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		data, err := c.client.c.Move(set, dest).Wait()
		if err != nil {
			return err
		}
		if data == nil {
			return nil
		}
		set, ok := data.DestUIDs.(goimap.UIDSet)
		if !ok {
			return nil
		}
		if uids, ok := set.Nums(); ok {
			destUIDs = uids
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return destUIDs, nil
}

// MessageIDs returns the Message-ID header of each message in set, in the order
// the server answers. It is how a move on a server without UIDPLUS keeps the
// identity of the messages it is about to move: one UID FETCH of one header
// field, with PEEK so the move does not mark the messages \Seen.
func (c *Conn) MessageIDs(ctx context.Context, set goimap.UIDSet) ([]string, error) {
	bufs, err := boundedValue(ctx, c.pool.commandTimeout, c.client, func() ([]*imapclient.FetchMessageBuffer, error) {
		return c.client.c.Fetch(set, &goimap.FetchOptions{
			UID: true,
			BodySection: []*goimap.FetchItemBodySection{{
				Specifier:    goimap.PartSpecifierHeader,
				HeaderFields: []string{"Message-ID"},
				Peek:         true,
			}},
		}).Collect()
	})
	if err != nil {
		return nil, fmt.Errorf("fetch message-ids: %w", err)
	}
	ids := make([]string, 0, len(bufs))
	for _, buf := range bufs {
		id, err := headerMessageID(buf)
		if err != nil {
			return nil, fmt.Errorf("fetch message-ids: %w", err)
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// headerMessageID parses the Message-ID out of one fetched header section,
// reporting an empty id for a message that carries none.
func headerMessageID(buf *imapclient.FetchMessageBuffer) (string, error) {
	for _, section := range buf.BodySection {
		if section.Section.Specifier != goimap.PartSpecifierHeader {
			continue
		}
		msg, err := mail.ReadMessage(bytes.NewReader(section.Bytes))
		if err != nil {
			return "", fmt.Errorf("parse header: %w", err)
		}
		return firstMessageID(msg.Header.Get("Message-ID")), nil
	}
	return "", nil
}

// SearchMessageIDs returns the UIDs of the selected mailbox's messages whose
// Message-ID header contains one of ids, ascending. It is the resolution an undo
// takes when the move could not record COPYUID.
func (c *Conn) SearchMessageIDs(ctx context.Context, ids []string) ([]goimap.UID, error) {
	criteria := messageIDCriteria(ids)
	if criteria == nil {
		return nil, nil
	}
	var uids []goimap.UID
	err := c.runBounded(ctx, func() error {
		data, serr := c.client.c.UIDSearch(criteria, &goimap.SearchOptions{}).Wait()
		if serr != nil {
			return serr
		}
		uids = data.AllUIDs()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("search message-ids: %w", err)
	}
	return uids, nil
}

// messageIDCriteria builds one SEARCH of HEADER Message-ID comparisons. The
// header fields of a single criteria are AND-ed, so several Message-IDs need an
// OR tree: ids[0] OR (ids[1] OR ...), which also keeps the command's length
// linear in the number of messages. A blank id is dropped (it names nothing) and
// the result is nil when none is left.
func messageIDCriteria(ids []string) *goimap.SearchCriteria {
	wanted := make([]string, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			wanted = append(wanted, id)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	return messageIDOr(wanted)
}

// messageIDOr folds ids into a right-nested OR tree of single-field criteria.
func messageIDOr(ids []string) *goimap.SearchCriteria {
	first := goimap.SearchCriteria{Header: []goimap.SearchCriteriaHeaderField{{Key: "Message-ID", Value: ids[0]}}}
	if len(ids) == 1 {
		return &first
	}
	return &goimap.SearchCriteria{Or: [][2]goimap.SearchCriteria{{first, *messageIDOr(ids[1:])}}}
}
