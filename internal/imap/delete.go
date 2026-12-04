// This file implements deleting messages: mark them \Deleted, expunge them, and
// drop their envelope-cache rows. A server advertising UIDPLUS gets UID EXPUNGE,
// which limits the expunge to exactly the requested messages; a server without
// it gets plain EXPUNGE plus a pair of UID SEARCH 1:* calls whose diff recovers
// the UIDs that vanished, so a concurrent \Deleted is cleaned up too.
//
// Every command addresses messages by UID and every cache row is removed by UID,
// never by sequence number, which is session-scoped and reshuffles on EXPUNGE
// (ADR-0002). The cache is reached only through the narrow EnvelopeDeleter seam,
// so this package keeps no database dependency.
package imap

import (
	"context"
	"fmt"

	goimap "github.com/emersion/go-imap/v2"
)

// EnvelopeDeleter removes one cached envelope row keyed by
// (userID, mailbox, uidValidity, uid). internal/cache's EnvelopeRepository.Delete
// is the production store; the caller adapts it to this narrow seam.
type EnvelopeDeleter interface {
	Delete(ctx context.Context, userID int64, mailbox string, uidValidity, uid uint32) error
}

// ExpungeRecorder subtracts the messages the app itself expunged from a
// mailbox's cached count. A delete and a move are the only triage actions whose
// effect on the folder cannot be derived from the server: the rows are dropped
// here, and without this the cached count keeps claiming the messages, so the
// next sync's append-only rung cannot reconcile it with the server's smaller
// EXISTS and rebuilds the whole folder — 5,000 header fetches for one deleted
// newsletter. internal/cache's IndexStore is the production store; the caller
// adapts it to this narrow seam.
type ExpungeRecorder interface {
	RecordExpunged(ctx context.Context, userID int64, mailbox string, n uint32) error
}

// ExpungePath names the mechanism a Delete used, so a caller and its tests can
// tell the UIDPLUS path from the fallback one.
type ExpungePath int

const (
	// ExpungeUIDPlus used UID EXPUNGE (RFC 4315): only the requested UIDs were
	// expunged, so exactly those UIDs left the cache.
	ExpungeUIDPlus ExpungePath = iota
	// ExpungeFallback used plain EXPUNGE and recovered the vanished UIDs by
	// diffing UID SEARCH 1:* results, for servers without UIDPLUS.
	ExpungeFallback
)

// String renders the path for logs and test failures.
func (p ExpungePath) String() string {
	switch p {
	case ExpungeUIDPlus:
		return "uidplus"
	case ExpungeFallback:
		return "fallback"
	default:
		return fmt.Sprintf("ExpungePath(%d)", int(p))
	}
}

// DeleteResult reports a completed delete: the path it took and the UIDs that
// were expunged, whose cache rows were removed.
type DeleteResult struct {
	Path     ExpungePath
	Expunged []goimap.UID
}

// DeleteConn is the connection subset deleting needs: select the mailbox, probe
// for UIDPLUS, mark and expunge by UID, and list the surviving UIDs. It is an
// interface so the flow can be unit-tested, and *Conn implements it.
type DeleteConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	UIDValidity() uint32
	SupportsUIDPlus(ctx context.Context) (bool, error)
	MarkDeleted(ctx context.Context, set goimap.UIDSet) error
	ExpungeUIDs(ctx context.Context, set goimap.UIDSet) error
	ExpungeAll(ctx context.Context) error
	SearchUIDs(ctx context.Context) ([]goimap.UID, error)
}

// Deleter deletes messages through the injected cache seams.
type Deleter struct {
	envelopes EnvelopeDeleter
	index     ExpungeRecorder
}

// NewDeleter returns a Deleter that removes envelope-cache rows through
// envelopes and records each expunged message through index.
func NewDeleter(envelopes EnvelopeDeleter, index ExpungeRecorder) *Deleter {
	return &Deleter{envelopes: envelopes, index: index}
}

// DeleteMany marks uids \Deleted in mailbox, expunges them, and removes their
// envelope-cache rows. It prefers UID EXPUNGE when the server advertises
// UIDPLUS; otherwise it expunges and diffs UID SEARCH 1:* before and after to
// learn which UIDs actually vanished. Either way the whole set travels in one
// UID STORE and one expunge, so a batch delete costs the same commands as a
// single-message one. The mailbox is selected by this call; deleting nothing is
// a no-op. conn is borrowed and never released.
func (d *Deleter) DeleteMany(ctx context.Context, conn DeleteConn, userID int64, mailbox string, uids []goimap.UID) (DeleteResult, error) {
	if len(uids) == 0 {
		return DeleteResult{}, nil
	}
	if _, err := conn.Select(ctx, mailbox); err != nil {
		return DeleteResult{}, fmt.Errorf("imap: delete %q: select: %w", mailbox, err)
	}
	uidPlus, err := conn.SupportsUIDPlus(ctx)
	if err != nil {
		return DeleteResult{}, fmt.Errorf("imap: delete %q: capability: %w", mailbox, err)
	}

	// The fallback cannot name the expunged messages, so capture the UID list
	// before the expunge and diff it against the list afterwards. UID EXPUNGE
	// names them directly, so it needs no snapshot.
	var before []goimap.UID
	if !uidPlus {
		if before, err = conn.SearchUIDs(ctx); err != nil {
			return DeleteResult{}, fmt.Errorf("imap: delete %q: search uids: %w", mailbox, err)
		}
	}

	set := goimap.UIDSetNum(uids...)
	if err := conn.MarkDeleted(ctx, set); err != nil {
		return DeleteResult{}, fmt.Errorf("imap: delete %q: mark deleted: %w", mailbox, err)
	}

	result := DeleteResult{Path: ExpungeUIDPlus}
	if uidPlus {
		if err := conn.ExpungeUIDs(ctx, set); err != nil {
			return DeleteResult{}, fmt.Errorf("imap: delete %q: uid expunge: %w", mailbox, err)
		}
		result.Expunged = uids
	} else {
		if err := conn.ExpungeAll(ctx); err != nil {
			return DeleteResult{}, fmt.Errorf("imap: delete %q: expunge: %w", mailbox, err)
		}
		after, err := conn.SearchUIDs(ctx)
		if err != nil {
			return DeleteResult{}, fmt.Errorf("imap: delete %q: search surviving uids: %w", mailbox, err)
		}
		result.Path = ExpungeFallback
		result.Expunged = vanishedUIDs(before, after)
	}

	if err := DropExpunged(ctx, d.envelopes, d.index, userID, mailbox, conn.UIDValidity(), result.Expunged); err != nil {
		return DeleteResult{}, fmt.Errorf("imap: delete %q: %w", mailbox, err)
	}
	return result, nil
}

// DropExpunged removes the envelope-cache rows of uids and subtracts them from
// mailbox's cached count. It is the cache half of every expunge the app itself
// performs: a delete, a move, and the draft save and send, which expunge the
// previous marked draft. Dropping the rows is what keeps the list from showing a
// message the server no longer has — a ghost row whose open answers "message not
// found"; subtracting the count is what keeps the next sync's append-only rung
// from rebuilding the whole folder for an expunge it already served.
//
// The caller passes the UIDVALIDITY the rows were cached under, because a
// mailbox recreated since holds the same UIDs under a different one.
func DropExpunged(ctx context.Context, envelopes EnvelopeDeleter, index ExpungeRecorder, userID int64, mailbox string, uidValidity uint32, uids []goimap.UID) error {
	for _, uid := range uids {
		if err := envelopes.Delete(ctx, userID, mailbox, uidValidity, uint32(uid)); err != nil {
			return fmt.Errorf("drop cached uid %d: %w", uid, err)
		}
	}
	if len(uids) > 0 {
		if err := index.RecordExpunged(ctx, userID, mailbox, uint32(len(uids))); err != nil {
			return fmt.Errorf("record expunge: %w", err)
		}
	}
	return nil
}

// vanishedUIDs returns the UIDs of before that are absent from after, in before
// order — the messages an expunge removed.
func vanishedUIDs(before, after []goimap.UID) []goimap.UID {
	remaining := make(map[goimap.UID]struct{}, len(after))
	for _, uid := range after {
		remaining[uid] = struct{}{}
	}
	out := make([]goimap.UID, 0, len(before))
	for _, uid := range before {
		if _, ok := remaining[uid]; !ok {
			out = append(out, uid)
		}
	}
	return out
}

// SupportsUIDPlus reports whether the server advertises the UIDPLUS extension,
// which provides UID EXPUNGE. The probe is bounded by ctx and the pool's
// command timeout: a server that answers LOGIN and then stalls on CAPABILITY
// must not hold the connection the delete borrowed.
func (c *Conn) SupportsUIDPlus(ctx context.Context) (bool, error) {
	caps, err := c.capability(ctx)
	if err != nil {
		return false, err
	}
	return caps.Has(goimap.CapUIDPlus), nil
}

// MarkDeleted adds \Deleted to the messages in set, a UID set. It is the STORE
// half of every delete and never touches a sequence number.
func (c *Conn) MarkDeleted(ctx context.Context, set goimap.UIDSet) error {
	return boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		return c.client.c.Store(set, &goimap.StoreFlags{
			Op:     goimap.StoreFlagsAdd,
			Flags:  []goimap.Flag{goimap.FlagDeleted},
			Silent: true,
		}, nil).Close()
	})
}

// ExpungeUIDs issues UID EXPUNGE for set, removing only the messages in set that
// are \Deleted. It requires UIDPLUS (or IMAP4rev2).
func (c *Conn) ExpungeUIDs(ctx context.Context, set goimap.UIDSet) error {
	return boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		return c.client.c.UIDExpunge(set).Close()
	})
}

// ExpungeAll issues plain EXPUNGE, removing every \Deleted message in the
// selected mailbox. It is the fallback when UIDPLUS is unavailable.
func (c *Conn) ExpungeAll(ctx context.Context) error {
	return boundedWait(ctx, c.pool.commandTimeout, c.client, func() error {
		return c.client.c.Expunge().Close()
	})
}

// SearchUIDs returns every message's UID in the selected mailbox, ascending, as
// UID SEARCH 1:* reports them. The fallback delete diffs two calls to recover
// the UIDs an expunge removed.
func (c *Conn) SearchUIDs(ctx context.Context) ([]goimap.UID, error) {
	// boundedValue, not a captured variable: on timeout the closure's goroutine is
	// still running, so writing a variable the caller then reads races it.
	uids, err := boundedValue(ctx, c.pool.commandTimeout, c.client, func() ([]goimap.UID, error) {
		var set goimap.SeqSet
		set.AddRange(1, 0) // 1:* — every message
		data, err := c.client.c.UIDSearch(&goimap.SearchCriteria{SeqNum: []goimap.SeqSet{set}}, nil).Wait()
		if err != nil {
			return nil, err
		}
		return data.AllUIDs(), nil
	})
	if err != nil {
		return nil, fmt.Errorf("imap: search uids: %w", err)
	}
	return uids, nil
}
