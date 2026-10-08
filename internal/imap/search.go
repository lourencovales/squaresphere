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
	"fmt"
	"slices"
	"time"

	goimap "github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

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
// issues a plain SEARCH and sorts the fetched metadata client-side, so the
// result order is the same either way. No message body is fetched beyond the
// header fields a list renders.
func (c *Conn) SearchMessages(criteria SearchCriteria) ([]FetchedMessage, error) {
	want := criteria.searchCriteria()
	sortable, err := c.supportsSort()
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}

	var uids []goimap.UID
	if sortable {
		uids, err = c.searchSortedUIDs(want)
	} else {
		uids, err = c.searchUIDs(want)
	}
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}
	if len(uids) == 0 {
		return nil, nil
	}

	msgs, err := c.FetchListMetadata(uids)
	if err != nil {
		return nil, fmt.Errorf("imap: search messages: %w", err)
	}
	if !sortable {
		sortNewestFirst(msgs)
	}
	return msgs, nil
}

// searchSortedUIDs issues UID SORT by ARRIVAL, reversed, so the server returns
// matching UIDs newest first. It requires the SORT extension.
func (c *Conn) searchSortedUIDs(criteria *goimap.SearchCriteria) ([]goimap.UID, error) {
	var nums []uint32
	err := c.runBounded(func() error {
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
func (c *Conn) searchUIDs(criteria *goimap.SearchCriteria) ([]goimap.UID, error) {
	opts := &goimap.SearchOptions{}
	if caps, err := c.client.c.Capability().Wait(); err == nil && caps.Has(goimap.CapESearch) {
		opts.ReturnAll = true
	}
	var uids []goimap.UID
	err := c.runBounded(func() error {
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
