// This file implements mailbox sync: the cold initial sync that pages every
// message's list metadata into the envelope cache, and the reopen path that
// decides through the validation ladder how much of that cache survives. Neither
// path fetches a message body — a list is served entirely from the header fetch.
//
// The persistence it writes through is taken as the narrow EnvelopeWriter and
// IndexStore seams, so the protocol package stays free of Postgres types and
// tests can inject fakes. internal/cache's repositories are adapted to these
// interfaces by the caller (see NewSyncer).
package imap

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// DefaultSyncPageSize is the number of message rows sync fetches per page when
// the caller does not choose one.
const DefaultSyncPageSize = 50

// FetchedMessage is one message's list metadata as decoded from a UID FETCH. It
// carries no body content.
type FetchedMessage struct {
	UID          goimap.UID
	Flags        int32
	ModSeq       uint64
	Size         int64
	InternalDate time.Time
	Envelope     []byte // JSONB document for envelope_cache.envelope
}

// EnvelopeRecord is one envelope_cache row sync writes: the message key, its
// decoded list metadata and the flag bitmask.
type EnvelopeRecord struct {
	UserID       int64
	Mailbox      string
	UIDValidity  uint32
	UID          uint32
	Flags        int32
	Envelope     []byte
	ModSeq       uint64
	Size         int64
	InternalDate time.Time
}

// MailboxState is the mailbox_index bookkeeping sync records once a cold sync
// completes: the values the validation ladder compares against on reconnect.
type MailboxState struct {
	UserID        int64
	Mailbox       string
	UIDValidity   uint32
	UIDNext       uint32
	HighestModSeq uint64
	Exists        uint32
}

// EnvelopeWriter persists message list metadata. internal/cache's
// EnvelopeRepository is the production store; the caller adapts it to this
// narrow seam.
type EnvelopeWriter interface {
	Upsert(ctx context.Context, record EnvelopeRecord) error
	// DeleteMailbox removes every cached envelope for (userID, mailbox) and
	// returns the number deleted. Sync calls it before a rebuild and after a
	// UIDVALIDITY change, so a row never outlives the UIDVALIDITY it was keyed
	// to.
	DeleteMailbox(ctx context.Context, userID int64, mailbox string) (int64, error)
}

// ErrNotIndexed reports that a mailbox has no index row yet, so sync must treat
// it as a first, cold sync. internal/cache maps its ErrNotFound to this value.
var ErrNotIndexed = errors.New("imap: mailbox not indexed")

// IndexStore reads and writes a mailbox's sync bookkeeping: the values the
// validation ladder compares on reconnect.
type IndexStore interface {
	Get(ctx context.Context, userID int64, mailbox string) (MailboxState, error)
	Update(ctx context.Context, state MailboxState) error
}

// MailboxConn is the connection sync runs on: the subset of Conn (and thus
// Lease) that listing a mailbox, paging its metadata and patching its changes
// needs. It is an interface so sync can be unit-tested without a server.
type MailboxConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	ListUIDs() ([]goimap.UID, error)
	FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error)
	// FetchChangedListMetadata fetches list metadata for every message whose
	// mod-sequence is greater than since, via CONDSTORE's CHANGEDSINCE. It is
	// the patch path's only fetch, so only changed messages cross the wire.
	FetchChangedListMetadata(since uint64) ([]FetchedMessage, error)
}

// SyncBranch is the rung of the validation ladder a sync took, so a caller and
// its tests can tell whether work was skipped, patched, rebuilt or wiped.
type SyncBranch int

const (
	// BranchRebuild re-fetched the whole mailbox: no usable prior index existed,
	// or the UIDNEXT/EXISTS bookkeeping could not be patched.
	BranchRebuild SyncBranch = iota
	// BranchValid left the cache untouched: HIGHESTMODSEQ was unchanged.
	BranchValid
	// BranchPatch applied the CONDSTORE CHANGEDSINCE delta: no message had been
	// expunged, so only messages whose state changed were fetched.
	BranchPatch
	// BranchWipe cleared the mailbox after its UIDVALIDITY changed, then rebuilt.
	BranchWipe
)

// String renders the branch for logs and test failures.
func (b SyncBranch) String() string {
	switch b {
	case BranchRebuild:
		return "rebuild"
	case BranchValid:
		return "valid"
	case BranchPatch:
		return "patch"
	case BranchWipe:
		return "wipe"
	default:
		return fmt.Sprintf("SyncBranch(%d)", int(b))
	}
}

// SyncResult summarises a completed sync.
type SyncResult struct {
	// UIDValidity is the mailbox's UIDVALIDITY when it was synced.
	UIDValidity uint32
	// Exists is the message count the server reported.
	Exists uint32
	// Cached is the number of envelope rows written by this sync.
	Cached int
	// Branch is the validation-ladder rung this sync took.
	Branch SyncBranch
}

// Syncer runs syncs of a mailbox through the injected cache seams.
type Syncer struct {
	envelopes EnvelopeWriter
	index     IndexStore
}

// NewSyncer returns a Syncer that writes message metadata through envelopes and
// mailbox bookkeeping through index.
func NewSyncer(envelopes EnvelopeWriter, index IndexStore) *Syncer {
	return &Syncer{envelopes: envelopes, index: index}
}

// Sync brings the envelope cache for mailbox in line with the server, choosing
// how much work to do with the validation ladder. On a first sync (no index
// row) it rebuilds cold; on a reopen it may leave the cache valid, patch only
// the CONDSTORE delta, wipe after a UIDVALIDITY change, or rebuild. Only the
// patch and rebuild branches fetch anything, and a message body is never
// fetched.
//
// conn is borrowed; the caller owns it and must Release it. Sync never closes or
// re-acquires it.
func (s *Syncer) Sync(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int) (SyncResult, error) {
	if pageSize <= 0 {
		pageSize = DefaultSyncPageSize
	}

	sel, err := conn.Select(ctx, mailbox)
	if err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: select: %w", mailbox, err)
	}

	prev, err := s.index.Get(ctx, userID, mailbox)
	if err != nil && !errors.Is(err, ErrNotIndexed) {
		return SyncResult{}, fmt.Errorf("imap: sync %q: read index: %w", mailbox, err)
	}
	hasIndex := err == nil

	branch := BranchRebuild
	if hasIndex {
		branch = chooseBranch(prev, sel)
	}
	switch branch {
	case BranchValid:
		// Nothing changed, but refresh EXISTS/UIDNEXT so the index stays current.
		if err := s.index.Update(ctx, stateFrom(userID, mailbox, sel)); err != nil {
			return SyncResult{}, fmt.Errorf("imap: sync %q: update index: %w", mailbox, err)
		}
		return SyncResult{UIDValidity: sel.UIDValidity, Exists: sel.NumMessages, Branch: BranchValid}, nil
	case BranchPatch:
		return s.patch(ctx, conn, userID, mailbox, sel, prev)
	}

	// Rebuild and wipe both re-list the whole mailbox; they differ only in why.
	// Wipe is reached from a UIDVALIDITY change, rebuild from bookkeeping that
	// cannot be patched. Both clear the cache first so stale rows never survive:
	// not rows cached under the old UIDVALIDITY, and not rows a prior cold sync
	// left behind if it crashed before recording its index row.
	if _, err := s.envelopes.DeleteMailbox(ctx, userID, mailbox); err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: wipe cache: %w", mailbox, err)
	}
	return s.coldSync(ctx, conn, userID, mailbox, pageSize, sel, branch)
}

// coldSync re-fetches every message's list metadata in pages of pageSize and
// records the mailbox index, taking sel as the already-fetched SELECT data.
func (s *Syncer) coldSync(ctx context.Context, conn MailboxConn, userID int64, mailbox string, pageSize int, sel *goimap.SelectData, branch SyncBranch) (SyncResult, error) {
	uids, err := conn.ListUIDs()
	if err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: list uids: %w", mailbox, err)
	}

	result := SyncResult{UIDValidity: sel.UIDValidity, Exists: sel.NumMessages, Branch: branch}
	for start := 0; start < len(uids); start += pageSize {
		if err := ctx.Err(); err != nil {
			return SyncResult{}, err
		}
		pageUIDs := uids[start:min(start+pageSize, len(uids))]
		hasNext := start+pageSize < len(uids)
		// Fetch one past the page: a lookahead UID proves another page follows.
		window := pageUIDs
		if hasNext {
			window = uids[start : start+pageSize+1]
		}
		fetched, err := conn.FetchListMetadata(window)
		if err != nil {
			return SyncResult{}, fmt.Errorf("imap: sync %q: fetch uids %d..%d: %w", mailbox, window[0], window[len(window)-1], err)
		}
		// The server answers in ascending UID order, not the requested order, so
		// write exactly the page's UIDs and ignore the lookahead's row.
		pageSet := goimap.UIDSetNum(pageUIDs...)
		for _, m := range fetched {
			if !pageSet.Contains(m.UID) {
				continue
			}
			if err := s.envelopes.Upsert(ctx, envelopeRecord(userID, mailbox, sel.UIDValidity, m)); err != nil {
				return SyncResult{}, fmt.Errorf("imap: sync %q: cache uid %d: %w", mailbox, m.UID, err)
			}
			result.Cached++
		}
		if !hasNext {
			break // no lookahead UID: this was the final page
		}
	}

	if err := s.index.Update(ctx, stateFrom(userID, mailbox, sel)); err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: update index: %w", mailbox, err)
	}
	return result, nil
}

// envelopeRecord maps one fetched message to the cache row sync writes.
func envelopeRecord(userID int64, mailbox string, uidValidity uint32, m FetchedMessage) EnvelopeRecord {
	return EnvelopeRecord{
		UserID:       userID,
		Mailbox:      mailbox,
		UIDValidity:  uidValidity,
		UID:          uint32(m.UID),
		Flags:        m.Flags,
		Envelope:     m.Envelope,
		ModSeq:       m.ModSeq,
		Size:         m.Size,
		InternalDate: m.InternalDate,
	}
}

// stateFrom maps fresh SELECT data to the mailbox index row sync records.
func stateFrom(userID int64, mailbox string, sel *goimap.SelectData) MailboxState {
	return MailboxState{
		UserID:        userID,
		Mailbox:       mailbox,
		UIDValidity:   sel.UIDValidity,
		UIDNext:       uint32(sel.UIDNext),
		HighestModSeq: sel.HighestModSeq,
		Exists:        sel.NumMessages,
	}
}

// ListUIDs returns every message's UID in the selected mailbox, newest first.
// It prefers server-side SORT (ARRIVAL) when the server advertises SORT, and
// otherwise falls back to UID SEARCH ALL, whose ascending arrival order it
// reverses. Neither path fetches message data.
func (c *Conn) ListUIDs() ([]goimap.UID, error) {
	if sortable, err := c.supportsSort(); err != nil {
		return nil, err
	} else if sortable {
		return c.uidSortByArrival()
	}
	return c.uidSearchAll()
}

// supportsSort reports whether the server advertises the SORT extension.
func (c *Conn) supportsSort() (bool, error) {
	caps, err := c.client.c.Capability().Wait()
	if err != nil {
		return false, fmt.Errorf("imap: capability: %w", err)
	}
	return caps.Has(goimap.CapSort), nil
}

// uidSortByArrival asks the server to sort by arrival, newest first.
func (c *Conn) uidSortByArrival() ([]goimap.UID, error) {
	var nums []uint32
	err := c.runBounded(func() error {
		var serr error
		nums, serr = c.client.c.UIDSort(&imapclient.SortOptions{
			SearchCriteria: new(goimap.SearchCriteria),
			SortCriteria:   []imapclient.SortCriterion{{Key: imapclient.SortKeyArrival, Reverse: true}},
		}).Wait()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: sort uids: %w", err)
	}
	uids := make([]goimap.UID, len(nums))
	for i, n := range nums {
		uids[i] = goimap.UID(n)
	}
	return uids, nil
}

// uidSearchAll lists every UID and reverses it into newest-first order, since
// UID SEARCH reports ascending arrival.
func (c *Conn) uidSearchAll() ([]goimap.UID, error) {
	var uids []goimap.UID
	err := c.runBounded(func() error {
		data, serr := c.client.c.UIDSearch(new(goimap.SearchCriteria), &goimap.SearchOptions{ReturnAll: true}).Wait()
		if serr != nil {
			return serr
		}
		uids = data.AllUIDs()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("imap: search uids: %w", err)
	}
	slices.Reverse(uids)
	return uids, nil
}

// FetchListMetadata issues one batched UID FETCH for uids and returns each
// message's decoded list metadata. It fetches BODY.PEEK[HEADER.FIELDS (...)]
// plus BODYSTRUCTURE, FLAGS, INTERNALDATE and RFC822.SIZE — never a body — so a
// list never transfers message content. When the server advertises CONDSTORE it
// also fetches MODSEQ, so each envelope row carries a real mod-sequence for the
// incremental ladder; without CONDSTORE the option is left off (the server
// would reject it) and the row keeps a zero modseq, which the ladder treats as
// untrackable and rebuilds from.
func (c *Conn) FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error) {
	if len(uids) == 0 {
		return nil, nil
	}

	opts := listMetadataOptions()
	condStore, err := c.supportsCondStore()
	if err != nil {
		return nil, fmt.Errorf("imap: fetch list metadata: %w", err)
	}
	opts.ModSeq = condStore

	var bufs []*imapclient.FetchMessageBuffer
	err = c.runBounded(func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(goimap.UIDSetNum(uids...), opts).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: fetch list metadata: %w", err)
	}
	return decodeListMetadata(bufs)
}

// listMetadataOptions is the FETCH item set shared by the cold and incremental
// paths: the headers a message list renders, the body structure that decides
// the attachment marker, and the flags, date and size — but no body. Callers
// may add the CONDSTORE items (MODSEQ, CHANGEDSINCE).
func listMetadataOptions() *goimap.FetchOptions {
	return &goimap.FetchOptions{
		UID:           true,
		Flags:         true,
		InternalDate:  true,
		RFC822Size:    true,
		BodyStructure: &goimap.FetchItemBodyStructure{Extended: true},
		BodySection: []*goimap.FetchItemBodySection{{
			Specifier:    goimap.PartSpecifierHeader,
			HeaderFields: listHeaderFields,
			Peek:         true,
		}},
	}
}

// decodeListMetadata turns collected FETCH buffers into list metadata, decoding
// each message's envelope JSON from its header section.
func decodeListMetadata(bufs []*imapclient.FetchMessageBuffer) ([]FetchedMessage, error) {
	out := make([]FetchedMessage, 0, len(bufs))
	for _, buf := range bufs {
		envelope, err := decodeEnvelope(headerBytes(buf), hasAttachment(buf.BodyStructure))
		if err != nil {
			return nil, fmt.Errorf("imap: decode uid %d: %w", buf.UID, err)
		}
		out = append(out, FetchedMessage{
			UID:          buf.UID,
			Flags:        flagsBitmask(buf.Flags),
			ModSeq:       buf.ModSeq,
			Size:         buf.RFC822Size,
			InternalDate: buf.InternalDate,
			Envelope:     envelope,
		})
	}
	return out, nil
}

// headerBytes returns the raw header section from a collected FETCH buffer.
func headerBytes(buf *imapclient.FetchMessageBuffer) []byte {
	for _, section := range buf.BodySection {
		if len(section.Bytes) > 0 {
			return section.Bytes
		}
	}
	return nil
}

// runBounded runs fn, which blocks on a server reply, under the pool's command
// timeout so a stalled server cannot hang sync. On timeout the connection is
// closed; the pool reconnects on the next Acquire.
func (c *Conn) runBounded(fn func() error) error {
	return boundedWait(context.Background(), c.pool.commandTimeout, c.client, fn)
}
