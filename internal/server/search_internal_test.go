package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/imap"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeSearchStore is the SearchStore seam stand-in. It records the query and the
// paging window so a test can assert what the handler asked for.
type fakeSearchStore struct {
	result SearchResults
	err    error

	calls      int
	lastQuery  SearchQuery
	lastLimit  int
	lastOffset int
}

func (f *fakeSearchStore) Search(_ context.Context, q SearchQuery, limit, offset int) (SearchResults, error) {
	f.calls++
	f.lastQuery, f.lastLimit, f.lastOffset = q, limit, offset
	return f.result, f.err
}

// searchTestServer builds the real templates over a fake search store.
func searchTestServer(t *testing.T, store SearchStore) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(logger, ren, nil, WithSearch(store))
}

// renderSearch drives handleMailSearch and asserts a 200, returning the body.
func renderSearch(t *testing.T, s *Server, target string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleMailSearch(rec, messageRequest(t, target))
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailSearch(%s) status = %d, want 200", target, rec.Code)
	}
	return rec.Body.String()
}

// TestSearchRendersResultsAndSource pins the result columns, the cached row, and
// the data-source marker that tells a warm-cache answer from a fallback.
func TestSearchRendersResultsAndSource(t *testing.T) {
	date := time.Date(2026, 7, 4, 8, 30, 0, 0, time.UTC)
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 9, From: "Alice Example", Subject: "Quarterly report", Date: date, Size: 1024, Unread: true, Flagged: true}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=report")

	for _, want := range []string{
		`<table class="message-table search-table">`,
		`data-source="cache"`,
		`Alice Example`,
		`Quarterly report`,
		`2026-07-04 08:30`,
		`class="message-unread-dot" aria-hidden="true"`,
		`class="message-row unread"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search results missing %q:\n%s", want, body)
		}
	}
}

// TestSearchReportsFallbackSource proves a server-sourced result is marked as
// such, so the fallback path is visible.
func TestSearchReportsFallbackSource(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Source: SearchSourceServer}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=x")

	if !strings.Contains(body, `data-source="server"`) {
		t.Errorf("fallback result is not marked server-sourced:\n%s", body)
	}
}

// TestSearchEmptyState covers a search that matches nothing.
func TestSearchEmptyState(t *testing.T) {
	s := searchTestServer(t, &fakeSearchStore{})

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=absent")

	if !strings.Contains(body, `class="search-empty"`) {
		t.Errorf("empty search is missing the empty state:\n%s", body)
	}
	if strings.Contains(body, `class="message-table`) {
		t.Errorf("empty search rendered a table:\n%s", body)
	}
}

// TestSearchNoCriteriaPrompts proves an empty search asks for a term instead of
// dumping the whole mailbox, and never reaches the store.
func TestSearchNoCriteriaPrompts(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX")

	if !strings.Contains(body, "Enter a search term.") {
		t.Errorf("empty search did not prompt for a term:\n%s", body)
	}
	if store.calls != 0 {
		t.Errorf("empty search reached the store %d time(s), want 0", store.calls)
	}
}

// TestSearchWithoutStore proves a server with no search store reports it
// gracefully rather than panicking.
func TestSearchWithoutStore(t *testing.T) {
	s := searchTestServer(t, nil)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=x")

	if !strings.Contains(body, "Search is unavailable.") {
		t.Errorf("missing store did not report unavailability:\n%s", body)
	}
}

// TestSearchStoreFailureRendersError keeps a store failure from failing the
// page.
func TestSearchStoreFailureRendersError(t *testing.T) {
	store := &fakeSearchStore{err: errors.New("imap unavailable")}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=x")

	if !strings.Contains(body, `class="search-error"`) {
		t.Errorf("store failure is missing the error notice:\n%s", body)
	}
}

// TestSearchQueryPassedToStore pins the parsed criteria, the account key, the
// paging arithmetic, and the folder default.
func TestSearchQueryPassedToStore(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	renderSearch(t, s, "/mail/search?subject=report&from=alice&to=bob&text=hello&since=2026-01-02&before=2026-02-03&unread=1&flagged=1&page=3")

	q := store.lastQuery
	if q.UserID != 7 {
		t.Errorf("store user id = %d, want 7", q.UserID)
	}
	if q.Mailbox != "INBOX" {
		t.Errorf("store mailbox = %q, want default INBOX", q.Mailbox)
	}
	for _, tc := range []struct{ name, got, want string }{
		{"subject", q.Subject, "report"},
		{"from", q.From, "alice"},
		{"to", q.To, "bob"},
		{"text", q.Text, "hello"},
	} {
		if tc.got != tc.want {
			t.Errorf("store %s = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if want := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC); !q.Since.Equal(want) {
		t.Errorf("store since = %v, want %v", q.Since, want)
	}
	if want := time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC); !q.Before.Equal(want) {
		t.Errorf("store before = %v, want %v", q.Before, want)
	}
	if !q.Unread || !q.Flagged {
		t.Errorf("store flags = unread %v flagged %v, want both true", q.Unread, q.Flagged)
	}
	if store.lastLimit != defaultMessagePageSize+1 {
		t.Errorf("store limit = %d, want page size + lookahead (%d)", store.lastLimit, defaultMessagePageSize+1)
	}
	if want := 2 * defaultMessagePageSize; store.lastOffset != want {
		t.Errorf("store offset = %d, want %d", store.lastOffset, want)
	}
}

// TestSearchHonorsStoredPageSizeAndTimezone proves search reads the same stored
// preferences as the message list: the page window is the user's page size and
// result dates render in their timezone (review-37).
func TestSearchHonorsStoredPageSizeAndTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	date := time.Date(2026, 7, 4, 8, 30, 0, 0, time.UTC)
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 9, Subject: "Quarterly report", Date: date}},
	}}
	s := searchTestServer(t, store)

	user := &AuthUser{ID: 7, Username: "test1@example.test", Password: "s3cret", PageSize: 10, Location: loc}
	req := httptest.NewRequest(http.MethodGet, "/mail/search?subject=report", nil).
		WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	s.handleMailSearch(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailSearch status = %d, want 200", rec.Code)
	}
	if store.lastLimit != 11 {
		t.Errorf("store limit = %d, want stored page size + lookahead (11)", store.lastLimit)
	}
	if want := "2026-07-04 09:30"; !strings.Contains(rec.Body.String(), want) {
		t.Errorf("search date not localized to the user's timezone; want %q:\n%s", want, rec.Body.String())
	}
}

// TestSearchPaginationCarriesCriteria proves the pager rebuilds the query, so
// page 2 does not silently drop the criteria.
func TestSearchPaginationCarriesCriteria(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Messages: make([]MailMessage, defaultMessagePageSize+1)}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=Sent&subject=report&page=2")

	for _, want := range []string{
		`hx-get="/mail/search?`,
		"subject=report",
		"folder=Sent",
		"page=3",
		"page=1",
		`hx-target="#mail-pane"`,
		`hx-swap="innerHTML"`,
		"Page 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search pager missing %q:\n%s", want, body)
		}
	}
}

// TestSearchPageNoNextLinkOnLastPage keeps the older link off the final page.
func TestSearchPageNoNextLinkOnLastPage(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Messages: []MailMessage{{UID: 1}}}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=x&page=2")

	if strings.Contains(body, "pager-older") {
		t.Errorf("last page rendered an older link:\n%s", body)
	}
	if !strings.Contains(body, "pager-newer") {
		t.Errorf("page 2 is missing its newer link:\n%s", body)
	}
}

// TestSearchQueryMappings pins the translation from the handler query to the
// cache filter and the IMAP fallback criteria.
func TestSearchQueryMappings(t *testing.T) {
	q := SearchQuery{
		Subject: "report",
		From:    "alice",
		To:      "bob",
		Text:    "hello",
		Since:   time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		Unread:  true,
		Flagged: true,
	}
	if q.cacheIndexable() {
		t.Error("a body search must not be cache-indexable")
	}
	if (SearchQuery{Subject: "x"}).cacheIndexable() == false {
		t.Error("a subject-only search should be cache-indexable")
	}

	f := q.filter()
	if f.Subject != "report" || f.From != "alice" || f.To != "bob" {
		t.Errorf("filter headers = %+v, want the query's", f)
	}
	if f.NotFlags&imap.FlagSeen == 0 {
		t.Errorf("unread filter = %d, want the seen bit in NotFlags", f.NotFlags)
	}
	if f.HasFlags&imap.FlagFlagged == 0 {
		t.Errorf("flagged filter = %d, want the flagged bit in HasFlags", f.HasFlags)
	}

	c := q.criteria()
	if c.Subject != "report" || c.From != "alice" || c.To != "bob" || c.Body != "hello" {
		t.Errorf("criteria = %+v, want the query's fields", c)
	}
	if c.NotFlags&imap.FlagSeen == 0 || c.HasFlags&imap.FlagFlagged == 0 {
		t.Errorf("criteria flags = has %d not %d, want flagged/unseen", c.HasFlags, c.NotFlags)
	}
}

// TestCachedSearchStoreFilterAndPaging exercises the pieces of the production
// store that do not need Postgres or IMAP: the cache-filter mapping and the
// result window arithmetic.
func TestCachedSearchStoreFilterAndPaging(t *testing.T) {
	msgs := []MailMessage{{UID: 1}, {UID: 2}, {UID: 3}}
	got := pageOf(msgs, 2, 1)
	if len(got) != 2 || got[0].UID != 2 || got[1].UID != 3 {
		t.Errorf("pageOf(limit 2, offset 1) = %+v, want uids 2,3", got)
	}
	if got := pageOf(msgs, 2, 5); got != nil {
		t.Errorf("pageOf past the end = %+v, want nil", got)
	}

	q := SearchQuery{Unread: true, Flagged: true}
	f := q.filter()
	if f.NotFlags != imap.FlagSeen {
		t.Errorf("unread NotFlags = %d, want %d", f.NotFlags, imap.FlagSeen)
	}
	if f.HasFlags != imap.FlagFlagged {
		t.Errorf("flagged HasFlags = %d, want %d", f.HasFlags, imap.FlagFlagged)
	}
}

// TestSearchRejectsUnparseableDate proves a date the form submitted but the
// parser could not read is reported against its input instead of silently
// returning unfiltered results.
func TestSearchRejectsUnparseableDate(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&since=31%2F02%2F2026")

	if store.calls != 0 {
		t.Errorf("search ran %d times, want 0 for an unreadable date", store.calls)
	}
	if !strings.Contains(body, "The Since date is not a valid date.") {
		t.Errorf("body missing the date validation message:\n%s", body)
	}
	if !strings.Contains(body, `id="search-error"`) || !strings.Contains(body, `data-error-for="search-since"`) {
		t.Errorf("date error is not associated with the Since input:\n%s", body)
	}
}
