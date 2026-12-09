package server

import (
	"context"
	"errors"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// CachedSearchStore is the production SearchStore: it answers from the ticket-13
// envelope cache when the cache can, and otherwise falls back to IMAP SEARCH
// over the ticket-44 connection registry. It reads the cache through the same
// repositories the message list uses, so a warm-cache result is identical to a
// list row.
type CachedSearchStore struct {
	registry  *imap.Registry
	index     cache.IndexStore
	envelopes cache.EnvelopeStore
}

// NewCachedSearchStore wires the connection registry and the cache repositories
// into the SearchStore seam.
func NewCachedSearchStore(registry *imap.Registry, index cache.IndexStore, envelopes cache.EnvelopeStore) *CachedSearchStore {
	return &CachedSearchStore{registry: registry, index: index, envelopes: envelopes}
}

// Search answers q from the envelope cache when the mailbox is indexed and the
// query is cache-indexable, and falls back to IMAP otherwise (a cold mailbox,
// or a body search the cache does not index). Results are always newest first.
// A query scoped to every folder is cache-only (D12).
func (s *CachedSearchStore) Search(ctx context.Context, q SearchQuery, limit, offset int) (SearchResults, error) {
	if q.AllFolders {
		return s.searchAll(ctx, q, limit, offset)
	}
	if !q.cacheIndexable() {
		return s.searchServer(ctx, q, limit, offset)
	}
	state, err := s.index.Get(ctx, q.UserID, q.Mailbox)
	if errors.Is(err, cache.ErrNotFound) {
		// The envelope cache has no rows for this mailbox: answer from IMAP.
		return s.searchServer(ctx, q, limit, offset)
	}
	if err != nil {
		return SearchResults{}, err
	}
	rows, err := s.envelopes.Search(ctx, q.UserID, q.Mailbox, state.UIDValidity, q.filter(), limit, offset)
	if err != nil {
		return SearchResults{}, err
	}
	msgs, err := mailMessages(rows)
	if err != nil {
		return SearchResults{}, err
	}
	return SearchResults{Messages: msgs, Source: SearchSourceCache}, nil
}

// searchAll answers q from the envelope cache across every mailbox the user has
// cached, which is the only index that spans folders (D12). Each result carries
// the mailbox it came from. There is no IMAP fallback here: fanning SEARCH out
// across folders is exactly what the decision rules out, and a body term cannot
// be answered from the cache at all — the page rejects it before a search runs,
// and returning an error keeps that boundary honest rather than dropping it.
func (s *CachedSearchStore) searchAll(ctx context.Context, q SearchQuery, limit, offset int) (SearchResults, error) {
	if q.Text != "" {
		return SearchResults{}, errBodySearchNeedsAFolder
	}
	rows, err := s.envelopes.SearchAll(ctx, q.UserID, q.filter(), limit, offset)
	if err != nil {
		return SearchResults{}, err
	}
	msgs, err := mailMessagesFromFolders(rows)
	if err != nil {
		return SearchResults{}, err
	}
	return SearchResults{Messages: msgs, Source: SearchSourceCache}, nil
}

// searchServer answers q from IMAP: it selects the mailbox on a pooled
// connection, runs SEARCH (SORT when the server supports it), and returns the
// matching list metadata paged to limit/offset. Nothing is written back to the
// cache: the fallback exists precisely because the cache cannot be trusted to
// answer, so persisting a partial result set would be wrong.
func (s *CachedSearchStore) searchServer(ctx context.Context, q SearchQuery, limit, offset int) (SearchResults, error) {
	lease, err := s.registry.Acquire(ctx, q.Username, q.Password)
	if err != nil {
		return SearchResults{}, err
	}
	defer lease.Release()

	if lease.Mailbox() != q.Mailbox {
		if _, err := lease.Select(ctx, q.Mailbox); err != nil {
			return SearchResults{}, err
		}
	}
	criteria := q.criteria()
	// Pass the page window to the IMAP fallback so it windows the UID list
	// before fetching: only one page's metadata crosses the wire.
	criteria.Limit = limit
	criteria.Offset = offset
	found, err := lease.SearchMessages(ctx, criteria)
	if err != nil {
		return SearchResults{}, err
	}

	uidValidity := lease.UIDValidity()
	rows := make([]cache.Envelope, 0, len(found))
	for _, m := range found {
		rows = append(rows, cache.Envelope{
			UserID:       q.UserID,
			Mailbox:      q.Mailbox,
			UIDValidity:  uidValidity,
			UID:          uint32(m.UID),
			Flags:        m.Flags,
			Envelope:     m.Envelope,
			ModSeq:       m.ModSeq,
			Size:         m.Size,
			InternalDate: m.InternalDate,
		})
	}
	msgs, err := mailMessages(rows)
	if err != nil {
		return SearchResults{}, err
	}
	return SearchResults{Messages: msgs, Source: SearchSourceServer}, nil
}

// filter maps q's criteria to the cache's SearchFilter.
func (q SearchQuery) filter() cache.SearchFilter {
	f := cache.SearchFilter{
		Subject: q.Subject,
		From:    q.From,
		To:      q.To,
		Since:   q.Since,
		Before:  q.Before,
	}
	if q.Unread {
		f.NotFlags |= imap.FlagSeen
	}
	if q.Flagged {
		f.HasFlags |= imap.FlagFlagged
	}
	return f
}

// criteria maps q's criteria to the IMAP fallback's SearchCriteria.
func (q SearchQuery) criteria() imap.SearchCriteria {
	c := imap.SearchCriteria{
		Subject: q.Subject,
		From:    q.From,
		To:      q.To,
		Body:    q.Text,
		Since:   q.Since,
		Before:  q.Before,
	}
	if q.Unread {
		c.NotFlags |= imap.FlagSeen
	}
	if q.Flagged {
		c.HasFlags |= imap.FlagFlagged
	}
	return c
}

// pageOf returns the window [offset, offset+limit) of msgs, tolerating an
// offset past the end.
func pageOf(msgs []MailMessage, limit, offset int) []MailMessage {
	if offset > 0 {
		if offset >= len(msgs) {
			return nil
		}
		msgs = msgs[offset:]
	}
	if limit < len(msgs) {
		msgs = msgs[:limit]
	}
	return msgs
}

// Compile-time proof the adapter satisfies the seam.
var _ SearchStore = (*CachedSearchStore)(nil)
