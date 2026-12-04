// Package mailbox is the vocabulary the handlers speak about an account's
// mailboxes: a folder's well-known role, the account quota, and the outcome of
// a batch mutation. It exists so that internal/server's handler layer never
// names an internal/imap type — only the pool_* and cache_* adapters do, and
// they translate here at the boundary, in one direction.
//
// The types are plain data, except where an app-level value would otherwise be
// a bare number copied from the transport: SpecialUse and DraftMarkerHeader are
// derived from the IMAP package rather than restated, and the two error values
// wrap the IMAP sentinels so errors.Is keeps matching in both directions.
package mailbox

import (
	"context"
	"fmt"

	"git.assilvestrar.club/lourenco/webmail/internal/imap"
)

// SpecialUse is a mailbox's well-known role from RFC 6154, as the folder tree
// and the sidebar's folder classes need it. The numbering is part of the
// rendered output — the folder list writes it into data-special-use — so it
// mirrors the transport's stable numbering and a role is only ever added at the
// end.
type SpecialUse uint8

const (
	// SpecialUseNone marks a folder with no recognized special-use role.
	SpecialUseNone SpecialUse = iota
	// SpecialUseSent is the folder holding sent messages.
	SpecialUseSent
	// SpecialUseDrafts is the folder holding drafts.
	SpecialUseDrafts
	// SpecialUseTrash is the folder holding deleted messages.
	SpecialUseTrash
	// SpecialUseJunk is the folder holding spam.
	SpecialUseJunk
	// SpecialUseArchive is the folder holding archived messages.
	SpecialUseArchive
)

// Quota is an account's STORAGE quota. Available is false when the server does
// not advertise QUOTA or reports no STORAGE resource; Used and Limit are then
// zero, so a caller shows the unavailable state rather than an error.
type Quota struct {
	// Used is the STORAGE usage in bytes, or 0 when unavailable.
	Used int64
	// Limit is the STORAGE limit in bytes, or 0 when unavailable.
	Limit int64
	// Available reports whether the server supplied a STORAGE resource.
	Available bool
}

// DeleteResult reports a completed batch delete: the UIDs that were expunged
// and whose cache rows were removed. The expunge path the IMAP layer also
// reports is not carried here: no handler reads it, so it stays where it is
// chosen.
type DeleteResult struct {
	Expunged []uint32
}

// MoveResult reports a completed batch move: the source UIDs that were moved,
// and the identity an undo needs to find them in the destination.
type MoveResult struct {
	// Moved are the source UIDs the move took out of the mailbox.
	Moved []uint32
	// DestUIDs are the UIDs the destination assigned, as reported by COPYUID.
	// Empty when the server reported none (no UIDPLUS, or a reply without it).
	DestUIDs []uint32
	// MessageIDs are the moved messages' Message-ID headers, captured before
	// the move when the server would not report COPYUID. Empty otherwise.
	MessageIDs []string
}

// The refusals a handler turns into a user-facing notice. Each wraps the IMAP
// sentinel it stands for, so a caller may compare against either, and an error
// that still carries the transport sentinel matches the app value the adapter
// returned.
var (
	// ErrMoveUnsupported reports that the server does not advertise MOVE, so no
	// move is offered at all.
	ErrMoveUnsupported = fmt.Errorf("mailbox: %w", imap.ErrMoveUnsupported)
)

// DraftMarkerHeader is the header the compose UI stamps on every draft it
// saves. It is the key a later compose session finds the draft by, and the key
// the send path clears once the message is filed in \Sent.
const DraftMarkerHeader = imap.DraftMarkerHeader

// Flag bits as the envelope cache stores them, for a caller comparing a
// fetched message's flags. Each is derived from the transport constant rather
// than restated, so the two cannot drift.
const (
	// FlagSeen is the \Seen bit.
	FlagSeen = int32(imap.FlagSeen)
	// FlagFlagged is the \Flagged bit.
	FlagFlagged = int32(imap.FlagFlagged)
)

// TrafficCounter tallies the IMAP commands and pooled acquires one request
// issued, for the per-route debug record. It is the transport's own counter
// rather than a copy: the numbers are counted inside internal/imap, and a local
// type would only relocate the seam without removing it.
type TrafficCounter = imap.TrafficCounter

// StartTraffic returns ctx carrying a traffic counter and that counter. A
// context that already carries one is left alone and its counter returned, so
// one request is tallied exactly once however many layers start counting it.
func StartTraffic(ctx context.Context) (context.Context, *TrafficCounter) {
	return imap.StartTraffic(ctx)
}
