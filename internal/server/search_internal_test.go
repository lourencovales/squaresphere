package server

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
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
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(logger, ren, nil, WithSearch(store))
}

// doSearch drives handleMailSearch and asserts a 200, returning the recorder so
// a test can read the body, the cookies the handler set, and the store's view of
// the query. Every entry path renders the mailbox page with the search surface in
// its pane (v2.0 ticket 06); the htmx flag is what an htmx swap sends, and it
// must not change the document.
func doSearch(t *testing.T, s *Server, target string, htmx bool, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := messageRequest(t, target)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.handleMailSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleMailSearch(%s) status = %d, want 200", target, rec.Code)
	}
	return rec
}

// renderSearch drives handleMailSearch as a plain request and returns the body of
// the mailbox page it renders.
func renderSearch(t *testing.T, s *Server, target string) string {
	t.Helper()
	return doSearch(t, s, target, false).Body.String()
}

// searchScopeCookieValue returns the value of the scope cookie the handler set,
// which is how the page remembers the last choice.
func searchScopeCookieValue(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == searchScopeCookie {
			return c.Value
		}
	}
	t.Fatalf("the search handler set no %q cookie", searchScopeCookie)
	return ""
}

// TestSearchRendersResultsAndSource pins the result rows, the cached row, and the
// data-source marker that tells a warm-cache answer from a fallback. The rows are
// the mail list's grid rows (v1.9 ticket 02), so the date is the relative label.
func TestSearchRendersResultsAndSource(t *testing.T) {
	date := time.Now().Add(-3 * time.Hour)
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 9, From: "Alice Example", Subject: "Quarterly report", Date: date, Size: 1024, Unread: true, Flagged: true}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=report")

	for _, want := range []string{
		`<div class="message-rows">`,
		`data-source="cache"`,
		`Alice Example`,
		// The row marks the query's match (v1.9 ticket 06), so the subject is
		// rendered with its term wrapped.
		`Quarterly <mark class="search-match">report</mark>`,
		`<span class="message-date">3h</span>`,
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

	if !strings.Contains(body, `class="panel empty-state" role="status">No messages match your search.`) {
		t.Errorf("empty search is missing the empty state:\n%s", body)
	}
	if strings.Contains(body, `class="message-rows"`) {
		t.Errorf("empty search rendered rows:\n%s", body)
	}
}

// TestSearchNoCriteriaRendersNeutralHint proves an empty search asks for a term
// instead of dumping the whole mailbox. The prompt is the page's normal initial
// state, so it renders as the neutral empty-state status line — never the
// assertive `search-error` alert a failed search uses — on both render paths,
// and it never reaches the store.
func TestSearchNoCriteriaRendersNeutralHint(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	full := renderSearch(t, s, "/mail/search?folder=INBOX")
	fragment := doSearch(t, s, "/mail/search?folder=INBOX", true).Body.String()

	for name, body := range map[string]string{"full page": full, "fragment": fragment} {
		if !strings.Contains(body, `class="panel empty-state" role="status"`) {
			t.Errorf("%s: empty search is missing the neutral status hint:\n%s", name, body)
		}
		if !strings.Contains(body, "Enter a search term") {
			t.Errorf("%s: empty search did not prompt for a term:\n%s", name, body)
		}
		if strings.Contains(body, "search-error") {
			t.Errorf("%s: empty search rendered the error presentation:\n%s", name, body)
		}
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
// page, and pins that a genuine failure keeps the assertive alert presentation
// the empty-query hint deliberately does not use.
func TestSearchStoreFailureRendersError(t *testing.T) {
	store := &fakeSearchStore{err: errors.New("imap unavailable")}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=x")

	for _, want := range []string{
		`class="search-error status status-error"`,
		`role="alert"`,
		"Search failed. Please try again.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("store failure is missing %q in the error notice:\n%s", want, body)
		}
	}
	// The mailbox shell around the results names its own empty folder list, so the
	// neutral state is named by its text: a failed search must not claim that
	// nothing matched.
	for _, banned := range []string{"No messages match your search.", "Enter a search term"} {
		if strings.Contains(body, banned) {
			t.Errorf("store failure rendered the neutral state %q:\n%s", banned, body)
		}
	}
}

// TestSearchQueryPassedToStore pins the parsed criteria, the account key, the
// paging arithmetic, and the folder default on the This folder scope, the one a
// body term needs.
func TestSearchQueryPassedToStore(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	renderSearch(t, s, "/mail/search?scope=folder&subject=report&from=alice&to=bob&text=hello&since=2026-01-02&before=2026-02-03&unread=1&flagged=1&page=3")

	q := store.lastQuery
	if q.UserID != 7 {
		t.Errorf("store user id = %d, want 7", q.UserID)
	}
	if q.Mailbox != "INBOX" {
		t.Errorf("store mailbox = %q, want default INBOX", q.Mailbox)
	}
	if q.AllFolders {
		t.Error("store searched every folder for a This folder query")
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
// result dates render in their timezone (review-37). The relative label only
// reaches a calendar day, so the row is placed three weeks back at 23:30 UTC: in
// Berlin (+01:00 or +02:00, never zero) that is the next day.
func TestSearchHonorsStoredPageSizeAndTimezone(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	now := time.Now().UTC()
	date := time.Date(now.Year(), now.Month(), now.Day(), 23, 30, 0, 0, time.UTC).AddDate(0, 0, -21)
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
	body := rec.Body.String()
	want := date.In(loc).Format("Jan 2")
	if !strings.Contains(body, want) {
		t.Errorf("search date not localized to the user's timezone; want %q:\n%s", want, body)
	}
	if utc := date.Format("Jan 2"); utc != want && strings.Contains(body, utc) {
		t.Errorf("search date rendered the UTC day %q, not the user's %q:\n%s", utc, want, body)
	}
}

// TestSearchPaginationCarriesCriteria proves the pager rebuilds the query, so
// page 2 does not silently drop the criteria.
func TestSearchPaginationCarriesCriteria(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Messages: make([]MailMessage, defaultMessagePageSize+1)}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=Sent&subject=report&page=2")

	// The pager swaps the pane out of the document the route answers with: the
	// measured contract is a narrow region plus outerHTML, and #mail-pane is the
	// pane on both entry paths (v2.0 tickets 02 and 06).
	for _, want := range []string{
		`hx-get="/mail/search?`,
		"subject=report",
		"folder=Sent",
		"page=3",
		"page=1",
		`hx-select="#mail-pane"`,
		`hx-target="closest .mail-pane"`,
		`hx-swap="outerHTML"`,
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

// TestSearchRendersTheMailboxPage is ticket 06's own assertion: a plain GET of
// the search route renders the mailbox document with the search surface in
// #mail-pane — the way back, the criteria form, the scope control and the
// results — and every query parameter still round-trips into that page. Each of
// the eleven is named here on purpose: dropping one to make the page pass would
// be the silent loss this test exists to catch.
func TestSearchRendersTheMailboxPage(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: make([]MailMessage, defaultMessagePageSize+1),
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := doSearch(t, s, "/mail/search?folder=Archive&scope=folder&subject=report"+
		"&from=alice&to=bob&text=hello&since=2026-01-02&before=2026-02-03"+
		"&unread=1&flagged=1&page=2", false).Body.String()

	for _, want := range []string{
		// The mailbox document the search surface is drawn in.
		"<!doctype html>",
		`<header class="app-bar">`,
		`class="mail-body"`,
		`id="mail-pane"`,
		`<footer class="app-footer">`,
		// The search surface, in the pane.
		`class="search-page"`,
		`<h1 id="search-title">Search</h1>`,
		`method="get" action="/mail/search"`,
		`class="search-results"`,
		`class="message-rows"`,
		// The eleven query parameters, each rendered back into the page.
		`type="hidden" name="folder" value="Archive"`,
		`name="scope" value="folder" checked`,
		`This folder (Archive)`,
		`id="search-subject" type="search" name="subject" value="report"`,
		`id="search-from" type="search" name="from" value="alice"`,
		`id="search-to" type="search" name="to" value="bob"`,
		`id="search-text" type="search" name="text" value="hello"`,
		`id="search-since" type="date" name="since" value="2026-01-02"`,
		`id="search-before" type="date" name="before" value="2026-02-03"`,
		`name="unread" value="1" checked`,
		`name="flagged" value="1" checked`,
		// page, through the pager's links, which carry every criterion.
		`href="/mail/search?`,
		"Page 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search page missing %q:\n%s", want, body)
		}
	}
	for _, want := range []string{"before=2026-02-03", "flagged=1", "folder=Archive", "from=alice", "page=1", "page=3", "scope=folder", "since=2026-01-02", "subject=report", "text=hello", "to=bob", "unread=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("the pager dropped the %q parameter:\n%s", want, body)
		}
	}
}

// TestSearchAnswersAnHTMXSwapWithTheSameDocument proves the route has one home:
// an htmx request — what the pager and the chips send — is answered with the
// mailbox page the plain load gets, because the swap site's hx-select picks
// #mail-pane out of it (v2.0 tickets 02 and 06).
func TestSearchAnswersAnHTMXSwapWithTheSameDocument(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 4, Subject: "Quarterly report"}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)
	target := "/mail/search?subject=report"

	page := doSearch(t, s, target, false).Body.String()
	swap := doSearch(t, s, target, true).Body.String()

	if page != swap {
		t.Errorf("the search route renders two documents; an htmx swap must get the page the plain load gets:\npage:\n%s\nswap:\n%s", page, swap)
	}
	for _, want := range []string{`<header class="app-bar">`, `id="mail-pane"`, `class="search-page"`, `class="message-rows"`} {
		if !strings.Contains(swap, want) {
			t.Errorf("the swapped document is missing %q:\n%s", want, swap)
		}
	}
}

// TestSearchDefaultsToAllFolders proves the default scope is All folders: the
// store is asked for a cross-mailbox search, the page selects that option, and
// the handler remembers it in the cookie.
func TestSearchDefaultsToAllFolders(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	rec := doSearch(t, s, "/mail/search?subject=report", false)

	if !store.lastQuery.AllFolders {
		t.Error("a plain search did not ask for every folder")
	}
	if got := searchScopeCookieValue(t, rec); got != string(searchScopeAll) {
		t.Errorf("remembered scope = %q, want %q", got, searchScopeAll)
	}
	if body := rec.Body.String(); !strings.Contains(body, `name="scope" value="all" checked`) {
		t.Errorf("the page does not show All folders as chosen:\n%s", body)
	}
}

// TestSearchNarrowsToThisFolderFromTheCookie proves the remembered scope: with
// no ?scope= in the URL, the cookie decides, and the page opens on that choice.
func TestSearchNarrowsToThisFolderFromTheCookie(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	rec := doSearch(t, s, "/mail/search?folder=Archive&subject=report", false,
		&http.Cookie{Name: searchScopeCookie, Value: string(searchScopeFolder)})

	if store.lastQuery.AllFolders {
		t.Error("the remembered This folder scope did not reach the store")
	}
	if store.lastQuery.Mailbox != "Archive" {
		t.Errorf("store mailbox = %q, want Archive", store.lastQuery.Mailbox)
	}
	if body := rec.Body.String(); !strings.Contains(body, `name="scope" value="folder" checked`) {
		t.Errorf("the page does not show This folder as chosen:\n%s", body)
	}
	if got := searchScopeCookieValue(t, rec); got != string(searchScopeFolder) {
		t.Errorf("remembered scope = %q, want %q", got, searchScopeFolder)
	}
}

// TestSearchURLScopeWinsOverTheCookie proves the URL is authoritative when it
// carries a scope, and that the handler then remembers the new choice.
func TestSearchURLScopeWinsOverTheCookie(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	rec := doSearch(t, s, "/mail/search?subject=report&scope=all", false,
		&http.Cookie{Name: searchScopeCookie, Value: string(searchScopeFolder)})

	if !store.lastQuery.AllFolders {
		t.Error("?scope=all did not override the remembered This folder scope")
	}
	if got := searchScopeCookieValue(t, rec); got != string(searchScopeAll) {
		t.Errorf("remembered scope = %q, want the URL's %q", got, searchScopeAll)
	}

	// An unreadable value is not a scope: the remembered one stands.
	doSearch(t, s, "/mail/search?subject=report&scope=everywhere", false,
		&http.Cookie{Name: searchScopeCookie, Value: string(searchScopeFolder)})
	if store.lastQuery.AllFolders {
		t.Error("an unknown ?scope= overrode the remembered scope")
	}
}

// TestSearchScopeCookieIsAPreferenceNotSecurityState proves the cookie is scoped
// to the site, is SameSite=Lax, and is readable rather than a session secret.
func TestSearchScopeCookieIsAPreferenceNotSecurityState(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	rec := doSearch(t, s, "/mail/search?subject=report&scope=folder", false)

	var found *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == searchScopeCookie {
			found = c
		}
	}
	if found == nil {
		t.Fatalf("the search handler set no %q cookie", searchScopeCookie)
	}
	if found.Path != "/" {
		t.Errorf("cookie path = %q, want /", found.Path)
	}
	if found.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie SameSite = %v, want Lax", found.SameSite)
	}
	if found.HttpOnly {
		t.Error("the remembered scope is not security state; the cookie should not be HttpOnly")
	}
	if found.MaxAge <= 0 {
		t.Errorf("cookie MaxAge = %d, want a persistent preference", found.MaxAge)
	}
}

// TestSearchBodyTermNeedsAFolder proves a body term under All folders is refused
// with the scope notice and never reaches the store, while the same term under
// This folder runs the existing folder search — which is the one that can fall
// back to IMAP.
func TestSearchBodyTermNeedsAFolder(t *testing.T) {
	store := &fakeSearchStore{}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?text=hello")
	if !strings.Contains(body, bodyScopeError) {
		t.Errorf("a body term under All folders is missing %q:\n%s", bodyScopeError, body)
	}
	if store.calls != 0 {
		t.Errorf("a body term under All folders reached the store %d time(s), want 0", store.calls)
	}
	// The choice the notice names is on the page, so it can be acted on.
	if !strings.Contains(body, `name="scope" value="folder"`) {
		t.Errorf("the refused search does not offer the This folder choice:\n%s", body)
	}

	body = renderSearch(t, s, "/mail/search?text=hello&scope=folder")
	if strings.Contains(body, bodyScopeError) {
		t.Errorf("a body term under This folder was refused:\n%s", body)
	}
	if store.lastQuery.Text != "hello" || store.lastQuery.AllFolders {
		t.Errorf("store query = %+v, want a body term scoped to one folder", store.lastQuery)
	}
}

// TestSearchChipsRemoveOneCriterion proves each active criterion renders as a
// chip whose link re-runs the search without that criterion, from page 1, with
// the scope still applied; and that the scope is a chip too.
func TestSearchChipsRemoveOneCriterion(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Messages: []MailMessage{{UID: 1, Folder: "Archive"}}}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=Archive&scope=folder&subject=report&from=alice&unread=1&page=2")

	for _, label := range []string{"Folder: Archive", "Subject: report", "From: alice", "Unread"} {
		if !strings.Contains(body, label) {
			t.Errorf("missing the %q chip:\n%s", label, body)
		}
	}

	// Dropping one criterion keeps the others and the scope, and has no page.
	withoutSubject := url.Values{
		"folder": {"Archive"}, "scope": {"folder"}, "from": {"alice"}, "unread": {"1"},
	}
	if want := "/mail/search?" + withoutSubject.Encode(); !strings.Contains(body, `href="`+html.EscapeString(want)+`"`) {
		t.Errorf("no subject-removal chip link %q:\n%s", want, body)
	}
	// Dropping the scope goes back to All folders explicitly, because an absent
	// ?scope= would fall back to the remembered This folder.
	allFolders := url.Values{
		"folder": {"Archive"}, "scope": {"all"}, "subject": {"report"}, "from": {"alice"}, "unread": {"1"},
	}
	if want := "/mail/search?" + allFolders.Encode(); !strings.Contains(body, `href="`+html.EscapeString(want)+`"`) {
		t.Errorf("no scope-removal chip link %q:\n%s", want, body)
	}
}

// TestSearchPagerKeepsTheScope proves paging carries the scope as well as every
// criterion, so page 2 is the same search.
func TestSearchPagerKeepsTheScope(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Messages: make([]MailMessage, defaultMessagePageSize+1)}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=Sent&scope=folder&subject=report&page=2")

	for _, want := range []string{"scope=folder", "subject=report", "folder=Sent", "page=3", "page=1"} {
		if !strings.Contains(body, want) {
			t.Errorf("search pager missing %q:\n%s", want, body)
		}
	}
}

// TestSearchResultsLabelAndLinkTheirFolder proves a cross-folder result says
// which folder it came from and links to the message inside that folder, not the
// folder the page happened to start in.
func TestSearchResultsLabelAndLinkTheirFolder(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{
			{UID: 4, Subject: "Quarterly report", Folder: "Archive"},
			{UID: 7, Subject: "Quarterly report sent", Folder: "Sent"},
		},
		Source: SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&subject=report")

	for _, want := range []string{
		`<span class="message-folder">Archive</span>`,
		`<span class="message-folder">Sent</span>`,
		`href="/mail/message?back=%2Fmail%2Fsearch%3Ffolder%3DINBOX%26page%3D1%26scope%3Dall%26subject%3Dreport&amp;folder=Archive&amp;page=1&amp;uid=4"`,
		`href="/mail/message?back=%2Fmail%2Fsearch%3Ffolder%3DINBOX%26page%3D1%26scope%3Dall%26subject%3Dreport&amp;folder=Sent&amp;page=1&amp;uid=7"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("cross-folder result missing %q:\n%s", want, body)
		}
	}
}

// TestSearchEmptyStateKeepsTheCriteriaVisible proves an empty result still shows
// what was searched for, so the user can widen or correct it rather than facing a
// blank page.
func TestSearchEmptyStateKeepsTheCriteriaVisible(t *testing.T) {
	s := searchTestServer(t, &fakeSearchStore{})

	body := renderSearch(t, s, "/mail/search?subject=absent&from=alice")

	if !strings.Contains(body, "No messages match your search.") {
		t.Errorf("empty search is missing its notice:\n%s", body)
	}
	for _, want := range []string{"Subject: absent", "From: alice", `id="search-subject" type="search" name="subject" value="absent"`} {
		if !strings.Contains(body, want) {
			t.Errorf("empty search hid %q:\n%s", want, body)
		}
	}
}

// TestSearchResultLinksReturnToTheSearch proves a result row carries the whole
// search page — criteria, scope and page — as the message link's back
// parameter, so opening a result can return to it.
func TestSearchResultLinksReturnToTheSearch(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{
		Messages: []MailMessage{{UID: 4, Subject: "Quarterly report", Folder: "Archive"}},
		Source:   SearchSourceCache,
	}}
	s := searchTestServer(t, store)

	body := renderSearch(t, s, "/mail/search?folder=INBOX&scope=folder&subject=report&from=ada%40example.test")
	back := `back=%2Fmail%2Fsearch%3Ffolder%3DINBOX%26from%3Dada%2540example.test%26page%3D1%26scope%3Dfolder%26subject%3Dreport`
	if !strings.Contains(body, back) {
		t.Errorf("result link has no search back parameter %q:\n%s", back, body)
	}
}

// TestSearchHistoryRestoreRendersTheFullPage proves htmx's body-level history
// restore of a search URL gets the whole page, including the form and the shell
// it is drawn in.
func TestSearchHistoryRestoreRendersTheFullPage(t *testing.T) {
	store := &fakeSearchStore{result: SearchResults{Source: SearchSourceCache}}
	s := searchTestServer(t, store)

	req := messageRequest(t, "/mail/search?subject=report")
	// Exactly what htmx sends on a traverse: the restore marker, and no
	// HX-Request (v2.0 ticket 02 measured a real restore's headers).
	req.Header.Set("HX-History-Restore-Request", "true")
	rec := httptest.NewRecorder()
	s.handleMailSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"<!doctype html>", `class="search-page"`, `class="search-form panel"`, `<header class="app-bar">`} {
		if !strings.Contains(body, want) {
			t.Errorf("history restore missing %q:\n%s", want, body)
		}
	}
}
