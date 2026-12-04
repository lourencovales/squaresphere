// This file implements the IMAP SEARCH fallback for message search: the path
// taken when the envelope cache cannot answer a query, because it is cold or
// because the criteria are not indexed there (a body search). It asks the
// server to SEARCH/SORT by the requested criteria and returns the matching
// messages' list metadata, newest first, without fetching a message body.
//
// The order is server-side SORT (ARRIVAL, reversed) when the server advertises
// SORT; otherwise plain SEARCH plus a client-side sort of the fetched metadata,
// so a server without SORT yields the same newest-first result. See ADR-0002
// for why every result is addressed by UID, never by sequence number.
package imap

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

// maxSearchResults bounds how many matches the non-SORT fallback will consider
// before it refuses the search. The SORT path windows the UID list before the
// FETCH, so it needs no ceiling; without SORT the client orders a whole result
// set by UID, and a pathological mailbox could otherwise make it work on an
// unbounded set.
const maxSearchResults = 10_000

// ErrSearchResultTooLarge reports that a non-SORT search matched more messages
// than the fallback will consider. The caller can narrow the criteria.
var ErrSearchResultTooLarge = errors.New("imap: search matched too many messages")

// SearchCriteria is the message-search criteria the IMAP fallback sends,
// mirroring the fields the search UI exposes. A zero-value field is unset.
// Body is a full-text body search the envelope cache does not index, so it
// always takes the fallback path.
type SearchCriteria struct {
	// Subject matches the Subject header; empty is unset.
	Subject string
	// From matches the From header; empty is unset.
	From string
	// To matches the To header; empty is unset.
	To string
	// Since matches messages whose INTERNALDATE is on or after it; zero is unset.
	Since time.Time
	// Before matches messages whose INTERNALDATE is before it; zero is unset.
	Before time.Time
	// HasFlags requires every bit to be set in the message's flags; zero
	// requires nothing.
	HasFlags int32
	// NotFlags requires every bit to be clear in the message's flags; zero
	// forbids nothing.
	NotFlags int32
	// Body matches a substring of the message body; empty is unset.
	Body string

	// Offset is the zero-based index of the first match to return after
	// newest-first ordering. It applies only when Limit is positive.
	Offset int
	// Limit caps how many matches are returned. Zero returns every match,
	// newest first, so a caller that does not page keeps the unbounded result.
	Limit int
}

// flagSearchOrder pairs a cache flag bit with its IMAP flag in a fixed order, so
// the generated SEARCH criteria are deterministic.
var flagSearchOrder = []struct {
	mask int32
	flag goimap.Flag
}{
	{FlagSeen, goimap.FlagSeen},
	{FlagAnswered, goimap.FlagAnswered},
	{FlagFlagged, goimap.FlagFlagged},
	{FlagDeleted, goimap.FlagDeleted},
	{FlagDraft, goimap.FlagDraft},
}

// searchCriteria maps c to the go-imap SEARCH criteria. Fields left unset are
// omitted so SEARCH matches everything by default.
func (c SearchCriteria) searchCriteria() *goimap.SearchCriteria {
	sc := &goimap.SearchCriteria{}
	if c.Subject != "" {
		sc.Header = append(sc.Header, goimap.SearchCriteriaHeaderField{Key: "Subject", Value: c.Subject})
	}
	if c.From != "" {
		sc.Header = append(sc.Header, goimap.SearchCriteriaHeaderField{Key: "From", Value: c.From})
	}
	if c.To != "" {
		sc.Header = append(sc.Header, goimap.SearchCriteriaHeaderField{Key: "To", Value: c.To})
	}
	if !c.Since.IsZero() {
		sc.Since = c.Since
	}
	if !c.Before.IsZero() {
		sc.Before = c.Before
	}
	if c.Body != "" {
		sc.Body = []string{c.Body}
	}
	appendFlagCriteria(&sc.Flag, c.HasFlags)
	appendFlagCriteria(&sc.NotFlag, c.NotFlags)
	return sc
}

// appendFlagCriteria appends the flags whose bit is set in mask to dst, in
// flagSearchOrder.
func appendFlagCriteria(dst *[]goimap.Flag, mask int32) {
	for _, p := range flagSearchOrder {
		if mask&p.mask != 0 {
			*dst = append(*dst, p.flag)
		}
	}
}

// SearchMessages searches the selected mailbox and returns the matching
// messages' list metadata, newest internal date first (a message with no
// INTERNALDATE sorts last, with the UID breaking ties). When the server
// advertises SORT it asks the server to sort by ARRIVAL, reversed; otherwise it
// issues a plain SEARCH and orders the UID set by UID descending, so the result
// order is newest first either way. The UID list is windowed to
// [Offset, Offset+Limit) before the FETCH when Limit is positive, so only one
// page's metadata is transferred. No message body is fetched beyond the header
// fields a list renders. The whole exchange is bounded by ctx as well as the
// pool's command timeout, so a search whose page the browser abandoned stops
// costing a pooled connection (see Conn.runBounded).
func (c *Conn) SearchMessages(ctx context.Context, criteria SearchCriteria) ([]FetchedMessage, error) {
	want := criteria.searchCriteria()
	sortable, err := c.supportsSort(ctx)
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}

	var uids []goimap.UID
	if sortable {
		uids, err = c.searchSortedUIDs(ctx, want)
	} else {
		uids, err = c.searchUIDs(ctx, want)
		if err == nil {
			// A server without SORT reports matches in ascending UID order, so
			// the newest match is the highest UID: reverse into a newest-first
			// approximation before windowing. UID order approximates arrival
			// order, which is the best the fallback can do without fetching every
			// match's date.
			slices.SortFunc(uids, func(a, b goimap.UID) int { return cmp.Compare(b, a) })
			if len(uids) > maxSearchResults {
				return nil, fmt.Errorf("imap: search messages: %w", ErrSearchResultTooLarge)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}
	if len(uids) == 0 {
		return nil, nil
	}

	// Window before the FETCH, so a large result set only transfers one page's
	// metadata instead of fetching every matching UID.
	uids = windowSearchUIDs(uids, criteria.Limit, criteria.Offset)
	if len(uids) == 0 {
		return nil, nil
	}

	msgs, err := c.FetchListMetadata(ctx, uids)
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}
	// A batched FETCH is answered in ascending UID order, not the order the UID
	// set was sent, so the result is re-ordered newest-first here rather than
	// trusting the reply order.
	sortNewestFirst(msgs)
	return msgs, nil
}

// windowSearchUIDs returns the [offset, offset+limit) window of a newest-first
// UID list. A non-positive limit means no window: every UID is returned, so an
// unpaged caller keeps the whole result set.
func windowSearchUIDs(uids []goimap.UID, limit, offset int) []goimap.UID {
	if limit <= 0 {
		return uids
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(uids) {
		return nil
	}
	uids = uids[offset:]
	if limit < len(uids) {
		uids = uids[:limit]
	}
	return uids
}

// searchSortedUIDs issues UID SORT by ARRIVAL, reversed, so the server returns
// matching UIDs newest first. It requires the SORT extension.
func (c *Conn) searchSortedUIDs(ctx context.Context, criteria *goimap.SearchCriteria) ([]goimap.UID, error) {
	var nums []uint32
	err := c.runBounded(ctx, func() error {
		var serr error
		nums, serr = c.client.c.UIDSort(&imapclient.SortOptions{
			SearchCriteria: criteria,
			SortCriteria:   []imapclient.SortCriterion{{Key: imapclient.SortKeyArrival, Reverse: true}},
		}).Wait()
		return serr
	})
	if err != nil {
		return nil, fmt.Errorf("sort: %w", err)
	}
	uids := make([]goimap.UID, len(nums))
	for i, n := range nums {
		uids[i] = goimap.UID(n)
	}
	return uids, nil
}

// searchUIDs issues UID SEARCH and returns the matching UIDs in the order the
// server reports them (ascending arrival). It requests all UIDs via ESEARCH
// when the server advertises it, and falls back to a plain SEARCH otherwise.
// The ESEARCH probe is bounded by the pool's command timeout like the SEARCH
// below it, by ctx and the pool's command timeout (see Conn.capability).
func (c *Conn) searchUIDs(ctx context.Context, criteria *goimap.SearchCriteria) ([]goimap.UID, error) {
	opts := &goimap.SearchOptions{}
	if caps, err := c.capability(ctx); err == nil && caps.Has(goimap.CapESearch) {
		opts.ReturnAll = true
	}
	var uids []goimap.UID
	err := c.runBounded(ctx, func() error {
		data, serr := c.client.c.UIDSearch(criteria, opts).Wait()
		if serr != nil {
			return serr
		}
		uids = data.AllUIDs()
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	return uids, nil
}

// sortNewestFirst orders messages by internal date descending, with a missing
// date last and the UID breaking ties, matching the cache's List order.
func sortNewestFirst(msgs []FetchedMessage) {
	slices.SortStableFunc(msgs, func(a, b FetchedMessage) int {
		az, bz := a.InternalDate.IsZero(), b.InternalDate.IsZero()
		switch {
		case az && !bz:
			return 1
		case !az && bz:
			return -1
		}
		if c := b.InternalDate.Compare(a.InternalDate); c != 0 {
			return c
		}
		return cmp.Compare(b.UID, a.UID)
	})
}
