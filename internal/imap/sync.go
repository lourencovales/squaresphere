// This file implements the cold initial sync of a mailbox: paging through every
// message's list metadata and writing it to the envelope cache. It never
// fetches a message body — a list is served entirely from the header fetch.
//
// The persistence it writes through is taken as the narrow EnvelopeWriter and
// IndexWriter seams, so the protocol package stays free of Postgres types and
// tests can inject fakes. internal/cache's repositories are adapted to these
// interfaces by the caller (see NewSyncer).
package imap

import (
	"context"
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
}

// IndexWriter records a mailbox's sync bookkeeping.
type IndexWriter interface {
	Update(ctx context.Context, state MailboxState) error
}

// MailboxConn is the connection sync runs on: the subset of Conn (and thus
// Lease) that listing a mailbox and paging its metadata needs. It is an
// interface so sync can be unit-tested without a server.
type MailboxConn interface {
	Select(ctx context.Context, mailbox string) (*goimap.SelectData, error)
	ListUIDs() ([]goimap.UID, error)
	FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error)
}

// SyncResult summarises a completed cold sync.
type SyncResult struct {
	// UIDValidity is the mailbox's UIDVALIDITY when it was synced.
	UIDValidity uint32
	// Exists is the message count the server reported.
	Exists uint32
	// Cached is the number of envelope rows written.
	Cached int
}

// Syncer runs cold syncs of a mailbox through the injected cache seams.
type Syncer struct {
	envelopes EnvelopeWriter
	index     IndexWriter
}

// NewSyncer returns a Syncer that writes message metadata through envelopes and
// mailbox bookkeeping through index.
func NewSyncer(envelopes EnvelopeWriter, index IndexWriter) *Syncer {
	return &Syncer{envelopes: envelopes, index: index}
}

// Sync performs a cold sync of mailbox on conn: it pages through every
// message's list metadata in batches of pageSize and writes each page to the
// envelope cache, then records the mailbox index. It assumes the cache is empty
// — deciding what of an existing cache survives a reconnect is the incremental
// sync's job (ticket 16).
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

	uids, err := conn.ListUIDs()
	if err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: list uids: %w", mailbox, err)
	}

	result := SyncResult{UIDValidity: sel.UIDValidity, Exists: sel.NumMessages}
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
			record := EnvelopeRecord{
				UserID:       userID,
				Mailbox:      mailbox,
				UIDValidity:  sel.UIDValidity,
				UID:          uint32(m.UID),
				Flags:        m.Flags,
				Envelope:     m.Envelope,
				ModSeq:       m.ModSeq,
				Size:         m.Size,
				InternalDate: m.InternalDate,
			}
			if err := s.envelopes.Upsert(ctx, record); err != nil {
				return SyncResult{}, fmt.Errorf("imap: sync %q: cache uid %d: %w", mailbox, m.UID, err)
			}
			result.Cached++
		}
		if !hasNext {
			break // no lookahead UID: this was the final page
		}
	}

	state := MailboxState{
		UserID:        userID,
		Mailbox:       mailbox,
		UIDValidity:   sel.UIDValidity,
		UIDNext:       uint32(sel.UIDNext),
		HighestModSeq: sel.HighestModSeq,
		Exists:        sel.NumMessages,
	}
	if err := s.index.Update(ctx, state); err != nil {
		return SyncResult{}, fmt.Errorf("imap: sync %q: update index: %w", mailbox, err)
	}
	return result, nil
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
// list never transfers message content.
func (c *Conn) FetchListMetadata(uids []goimap.UID) ([]FetchedMessage, error) {
	if len(uids) == 0 {
		return nil, nil
	}
	opts := &goimap.FetchOptions{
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

	var bufs []*imapclient.FetchMessageBuffer
	err := c.runBounded(func() error {
		var serr error
		bufs, serr = c.client.c.Fetch(goimap.UIDSetNum(uids...), opts).Collect()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("imap: fetch list metadata: %w", err)
	}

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
