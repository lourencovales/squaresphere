package cache

import (
	"fmt"
	"testing"
	"time"
)

// search flag bits, mirroring internal/imap's FlagSeen/FlagFlagged. They are
// repeated here so the cache tests do not depend on the protocol package.
const (
	searchFlagSeen    int32 = 1 << 0
	searchFlagFlagged int32 = 1 << 3
)

// searchEnvelope builds a valid envelope_cache JSON document with address
// arrays, so the from/to criteria can be exercised the way sync writes them.
func searchEnvelope(subject, fromName, fromMailbox, toName, toMailbox string) []byte {
	return fmt.Appendf(nil,
		`{"subject":%q,"from":[{"name":%q,"mailbox":%q,"host":"example.test"}],"to":[{"name":%q,"mailbox":%q,"host":"example.test"}]}`,
		subject, fromName, fromMailbox, toName, toMailbox)
}

// seedSearchRows stores a small, fixed set of envelopes for the search tests.
func seedSearchRows(t *testing.T, repo *EnvelopeRepository, userID int64, uidValidity uint32, base time.Time) {
	t.Helper()
	rows := []Envelope{
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 10,
			Flags:        searchFlagSeen,
			Envelope:     searchEnvelope("Quarterly report", "Alice Example", "alice", "Bob Example", "bob"),
			InternalDate: base.Add(1 * time.Hour), Size: 100,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 11,
			Flags:        searchFlagSeen | searchFlagFlagged,
			Envelope:     searchEnvelope("Weekly sync notes", "Carol Example", "carol", "Bob Example", "bob"),
			InternalDate: base.Add(2 * time.Hour), Size: 200,
		},
		{
			UserID: userID, Mailbox: "INBOX", UIDValidity: uidValidity, UID: 12,
			Flags:        0,
			Envelope:     searchEnvelope("Unrelated invoice", "Dave Example", "dave", "Erin Example", "erin"),
			InternalDate: base.Add(3 * time.Hour), Size: 300,
		},
	}
	for _, e := range rows {
		if err := repo.Upsert(t.Context(), e); err != nil {
			t.Fatalf("upsert uid %d: %v", e.UID, err)
		}
	}
}

// TestEnvelopeRepositorySearchMatchesFields pins subject (case-insensitive),
// from and to address matching, and that an unmatched row is excluded.
func TestEnvelopeRepositorySearchMatchesFields(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	userID := createUser(t, pool, "searcher")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	cases := []struct {
		name   string
		filter SearchFilter
		want   []uint32
	}{
		{"subject substring", SearchFilter{Subject: "report"}, []uint32{10}},
		{"subject case-insensitive", SearchFilter{Subject: "REPORT"}, []uint32{10}},
		{"subject no match", SearchFilter{Subject: "absent"}, nil},
		{"from display name", SearchFilter{From: "carol"}, []uint32{11}},
		{"from address domain", SearchFilter{From: "example.test"}, []uint32{12, 11, 10}},
		{"to address", SearchFilter{To: "bob"}, []uint32{11, 10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := repo.Search(t.Context(), userID, "INBOX", 1000, tc.filter, 50, 0)
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			uids := make([]uint32, 0, len(got))
			for _, e := range got {
				uids = append(uids, e.UID)
			}
			if len(uids) != len(tc.want) {
				t.Fatalf("uids = %v, want %v", uids, tc.want)
			}
			for i := range uids {
				if uids[i] != tc.want[i] {
					t.Fatalf("uids = %v, want %v (newest first)", uids, tc.want)
				}
			}
		})
	}
}

// TestEnvelopeRepositorySearchDateRange proves the INTERNALDATE bounds are
// inclusive/exclusive as documented.
func TestEnvelopeRepositorySearchDateRange(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	userID := createUser(t, pool, "dater")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	got, err := repo.Search(t.Context(), userID, "INBOX", 1000,
		SearchFilter{Since: base.Add(2 * time.Hour), Before: base.Add(3 * time.Hour)}, 50, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(got) != 1 || got[0].UID != 11 {
		t.Fatalf("date-range search = %+v, want only uid 11", got)
	}
}

// TestEnvelopeRepositorySearchFlags proves the flag bitmask criteria: unread is
// "seen bit clear" and flagged is "flagged bit set".
func TestEnvelopeRepositorySearchFlags(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	userID := createUser(t, pool, "flagger")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	unread, err := repo.Search(t.Context(), userID, "INBOX", 1000, SearchFilter{NotFlags: searchFlagSeen}, 50, 0)
	if err != nil {
		t.Fatalf("search unread: %v", err)
	}
	if len(unread) != 1 || unread[0].UID != 12 {
		t.Fatalf("unread search = %+v, want only uid 12", unread)
	}

	flagged, err := repo.Search(t.Context(), userID, "INBOX", 1000, SearchFilter{HasFlags: searchFlagFlagged}, 50, 0)
	if err != nil {
		t.Fatalf("search flagged: %v", err)
	}
	if len(flagged) != 1 || flagged[0].UID != 11 {
		t.Fatalf("flagged search = %+v, want only uid 11", flagged)
	}
}

// TestEnvelopeRepositorySearchPaginates proves paging returns the newest-first
// window without overlap and separate pages are stable.
func TestEnvelopeRepositorySearchPaginates(t *testing.T) {
	pool := testPool(t)
	repo := NewEnvelopeRepository(pool)
	userID := createUser(t, pool, "pager")
	base := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	seedSearchRows(t, repo, userID, 1000, base)

	first, err := repo.Search(t.Context(), userID, "INBOX", 1000, SearchFilter{}, 2, 0)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	second, err := repo.Search(t.Context(), userID, "INBOX", 1000, SearchFilter{}, 2, 2)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if len(first) != 2 || first[0].UID != 12 || first[1].UID != 11 {
		t.Fatalf("first page = %+v, want uids 12, 11", first)
	}
	if len(second) != 1 || second[0].UID != 10 {
		t.Fatalf("second page = %+v, want uid 10", second)
	}
}

// TestEnvelopeRepositorySearchValidatesInput rejects a non-positive limit and a
// negative offset, matching List.
func TestEnvelopeRepositorySearchValidatesInput(t *testing.T) {
	repo := NewEnvelopeRepository(nil)
	if _, err := repo.Search(t.Context(), 1, "INBOX", 1, SearchFilter{}, 0, 0); err == nil {
		t.Error("Search with limit 0 returned no error")
	}
	if _, err := repo.Search(t.Context(), 1, "INBOX", 1, SearchFilter{}, 1, -1); err == nil {
		t.Error("Search with negative offset returned no error")
	}
}
