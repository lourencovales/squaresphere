package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/cache"
	"git.assilvestrar.club/lourenco/squaresphere/internal/imap"
)

// TestListFilterFromQueryParsesTextAndChips pins the query-string contract: one
// text term plus three present-or-absent chips, the convention the search form
// already uses.
func TestListFilterFromQueryParsesTextAndChips(t *testing.T) {
	cases := []struct {
		name   string
		target string
		want   listFilter
	}{
		{name: "empty", target: "/mail/messages?folder=INBOX", want: listFilter{}},
		{name: "text", target: "/mail/messages?q=invoice", want: listFilter{Text: "invoice"}},
		{name: "text trimmed", target: "/mail/messages?q=++invoice++", want: listFilter{Text: "invoice"}},
		{name: "blank text is no filter", target: "/mail/messages?q=++", want: listFilter{}},
		{name: "chips", target: "/mail/messages?unread=1&flagged=1&attachments=1",
			want: listFilter{Unread: true, Flagged: true, Attachments: true}},
		{name: "text and chip", target: "/mail/messages?q=ann&flagged=1",
			want: listFilter{Text: "ann", Flagged: true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", c.target, nil)
			if got := listFilterFromQuery(req.URL.Query()); got != c.want {
				t.Errorf("listFilterFromQuery(%q) = %+v, want %+v", c.target, got, c.want)
			}
		})
	}
}

// TestListFilterStoreFilterMapsChipsToCriteria pins what each chip asks the
// store for, including Unread's negation: it selects messages whose \Seen bit is
// clear. Attachments is its own criterion, not a flag bit, because the verdict
// lives in the envelope document.
func TestListFilterStoreFilterMapsChipsToCriteria(t *testing.T) {
	cases := []struct {
		name string
		in   listFilter
		want cache.ListFilter
	}{
		{name: "text only", in: listFilter{Text: "ann"}, want: cache.ListFilter{Text: "ann"}},
		{name: "unread", in: listFilter{Unread: true}, want: cache.ListFilter{NotFlags: imap.FlagSeen}},
		{name: "flagged", in: listFilter{Flagged: true}, want: cache.ListFilter{HasFlags: imap.FlagFlagged}},
		{name: "attachments", in: listFilter{Attachments: true}, want: cache.ListFilter{Attachments: true}},
		{name: "all", in: listFilter{Text: "ann", Unread: true, Flagged: true, Attachments: true},
			want: cache.ListFilter{
				Text:        "ann",
				HasFlags:    imap.FlagFlagged,
				NotFlags:    imap.FlagSeen,
				Attachments: true,
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.in.storeFilter(); got != c.want {
				t.Errorf("storeFilter(%+v) = %+v, want %+v", c.in, got, c.want)
			}
		})
	}
}

// TestMessageListPassesFilterToStore proves the handler turns the URL into the
// cache filter the store reads, and reports the list as filtered only when a
// part of it is set.
func TestMessageListPassesFilterToStore(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "invoice"}}}
	s := messageTestServer(t, store)

	renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice&unread=1&attachments=1")

	if !store.lastQuery().Filtering {
		t.Error("filtered request reached the store with Filtering = false")
	}
	want := cache.ListFilter{
		Text:        "invoice",
		NotFlags:    imap.FlagSeen,
		Attachments: true,
	}
	if store.lastQuery().Filter != want {
		t.Errorf("store filter = %+v, want %+v", store.lastQuery().Filter, want)
	}

	unfiltered := &fakeMessageStore{}
	renderMessages(t, messageTestServer(t, unfiltered), "/mail/messages?folder=INBOX")
	if unfiltered.lastQuery().Filtering {
		t.Error("plain folder request reached the store with Filtering = true")
	}
	if unfiltered.lastQuery().Filter != (cache.ListFilter{}) {
		t.Errorf("plain folder request carried filter %+v, want the zero value", unfiltered.lastQuery().Filter)
	}
}

// TestMessageListResetsPageWhenFiltering proves a filtered request always reads
// page 1, so a deep offset cannot skip the rows the filter selects.
func TestMessageListResetsPageWhenFiltering(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "invoice"}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&page=3&q=invoice")

	if store.lastQuery().Page != 1 {
		t.Errorf("store page = %d, want 1 while filtering", store.lastQuery().Page)
	}
	if store.lastListOffset() != 0 {
		t.Errorf("store offset = %d, want 0 while filtering", store.lastListOffset())
	}
	if strings.Contains(body, "pager-newer") {
		t.Errorf("filtered page offered a newer link, but it is the first page:\n%s", body)
	}
}

// TestMessagePageResetsTheRequestedPage proves the render model agrees with the
// store: the pager and the count describe page 1 even when the URL said page 3.
func TestMessagePageResetsTheRequestedPage(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})
	user := settingsUser()

	page := s.messagePage(t.Context(), user, "INBOX", 3, listFilter{Text: "invoice"})

	if page.Page != 1 {
		t.Errorf("MessagePage.Page = %d, want 1 while filtering", page.Page)
	}
	if page.HasPrev {
		t.Error("MessagePage.HasPrev = true while filtering, but the list is on page 1")
	}
}

// TestMessageListReportsMatchCount proves the header count comes from the store
// and the folder total is reported beside it.
func TestMessageListReportsMatchCount(t *testing.T) {
	store := &fakeMessageStore{
		exists:  200,
		matches: 4,
		rows:    []MailMessage{{UID: 1, Subject: "invoice"}},
	}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice")

	if !strings.Contains(body, ">200 messages<") {
		t.Errorf("list is missing the folder total:\n%s", body)
	}
	if !strings.Contains(body, ">4 matches<") {
		t.Errorf("filtered list is missing the match count:\n%s", body)
	}
}

// TestMessageListNoMatchesIsNotAnEmptyFolder proves a filter that matches
// nothing says so and offers a way out, instead of claiming the folder is empty.
func TestMessageListNoMatchesIsNotAnEmptyFolder(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{exists: 200})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=nothingmatches")

	if !strings.Contains(body, "No messages match this filter.") {
		t.Errorf("no-match state is missing its notice:\n%s", body)
	}
	if strings.Contains(body, "No messages in this folder.") {
		t.Errorf("no-match state rendered the empty-folder notice:\n%s", body)
	}
	if !strings.Contains(body, `class="quick-filter-clear"`) {
		t.Errorf("no-match state is missing the clear link:\n%s", body)
	}
	if !strings.Contains(body, `href="/mail?folder=INBOX"`) {
		t.Errorf("clear link does not point at the unfiltered folder:\n%s", body)
	}
}

// TestMessageListEmptyFolderKeepsItsOwnState proves an unfiltered folder with no
// messages still says the folder is empty, not that a filter excluded
// everything.
func TestMessageListEmptyFolderKeepsItsOwnState(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX")

	if !strings.Contains(body, "No messages in this folder.") {
		t.Errorf("empty folder is missing its notice:\n%s", body)
	}
	if strings.Contains(body, "No messages match this filter.") {
		t.Errorf("empty folder rendered the no-match notice:\n%s", body)
	}
}

// TestMessageListPagerPreservesFilter proves the older link keeps the quick
// filter, so paging never silently widens what the user is looking at, and that
// the link keeps its two URLs apart: the href and the pushed history entry are
// the mail page carrying the filter, while hx-get asks the list fragment route
// for the rows (v1.7.1 ticket 01).
func TestMessageListPagerPreservesFilter(t *testing.T) {
	store := &fakeMessageStore{rows: make([]MailMessage, defaultMessagePageSize+1)}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice&unread=1&flagged=1&attachments=1")

	for _, want := range []string{
		`hx-get="/mail/messages?attachments=1&amp;flagged=1&amp;focus=list&amp;folder=INBOX&amp;page=2&amp;q=invoice&amp;unread=1"`,
		`href="/mail?attachments=1&amp;flagged=1&amp;folder=INBOX&amp;page=2&amp;q=invoice&amp;unread=1"`,
		`hx-push-url="/mail?attachments=1&amp;flagged=1&amp;folder=INBOX&amp;page=2&amp;q=invoice&amp;unread=1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filtered pager missing %q:\n%s", want, body)
		}
	}
}

// TestMailPageHeaderNamesTheFolderAndCounts proves the header answers "where am
// I": the folder name replaces the product name, and the folder total sits
// beside it.
func TestMailPageHeaderNamesTheFolderAndCounts(t *testing.T) {
	store := &fakeMessageStore{exists: 128, rows: []MailMessage{{UID: 1, Subject: "in inbox"}}}
	s := messageTestServer(t, store)

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX"))
	if rec.Code != 200 {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	if !strings.Contains(body, `<h1 id="mail-title" class="visually-hidden">INBOX</h1>`) {
		t.Errorf("header does not name the folder:\n%s", body)
	}
	if strings.Contains(body, `<h1 id="mail-title">Webmail</h1>`) {
		t.Errorf("header still carries the product name:\n%s", body)
	}
	if !strings.Contains(body, ">128 messages<") {
		t.Errorf("header is missing the folder total:\n%s", body)
	}
}

// TestMailPageHeaderRendersTheQuickFilter proves the quick filter's controls and
// htmx wiring: one labelled text input, three named chips, the list as the only
// target, and — since ticket 09 — a plain link to the dedicated search page in
// place of the old seven-field form.
func TestMailPageHeaderRendersTheQuickFilter(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1, Subject: "row"}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&q=ann&unread=1"))
	if rec.Code != 200 {
		t.Fatalf("handleMail status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	for _, want := range []string{
		`class="quick-filter"`,
		// The no-JS action is the mail page: without htmx the form is a plain GET,
		// and the fragment route would render a shell-less list (and leak the
		// refine marker into the address bar). htmx uses hx-get, never action.
		`method="get" action="/mail"`,
		`hx-get="/mail/messages"`,
		`hx-target="#message-list"`,
		`hx-swap="outerHTML"`,
		`hx-trigger="input delay:250ms, search, change"`,
		`hx-indicator="#message-list-loading"`,
		`<label class="visually-hidden" for="quick-filter-q">`,
		`class="quick-filter-text" type="search" name="q" value="ann"`,
		`<input class="visually-hidden" type="checkbox" name="unread" value="1" checked>`,
		`<input class="visually-hidden" type="checkbox" name="flagged" value="1">`,
		`<input class="visually-hidden" type="checkbox" name="attachments" value="1">`,
		`<span>Unread</span>`,
		`<span>Flagged</span>`,
		`<span>Attachments</span>`,
		`type="hidden" name="folder" value="INBOX"`,
		// The refinement marker is what makes the list route answer with
		// HX-Replace-Url naming the mail page (v1.7.1 ticket 01); the form no
		// longer lets htmx take the fragment route from the response URL.
		`type="hidden" name="refine" value="1"`,
		// The dedicated search page replaces the header form (ticket 09). The
		// glyph and the words inside it are the phone's and the desktop's two
		// shapes of one control (v2.0 ticket 08d).
		`<a class="mail-search-link" aria-label="Search" href="/mail/search?folder=INBOX">`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail header missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `hx-replace-url`) {
		t.Errorf("quick filter still lets htmx write the fragment route into the address bar:\n%s", body)
	}
	// htmx 4's `changed` modifier compares the listening element's own value,
	// which is undefined on the form, so the form-level trigger must not use it
	// (the same trap TestComposeFormAutosaveTrigger pins).
	if strings.Contains(body, "changed") {
		t.Errorf("quick filter still uses the htmx 4-dead `changed` trigger:\n%s", body)
	}
}

// TestMailHeaderHasNoAdvancedSearchForm proves the seven-field form left the
// header (ticket 09): the header now offers a plain link to the dedicated search
// page carrying the folder, and none of the old form's fields render there. The
// quick filter is untouched.
func TestMailHeaderHasNoAdvancedSearchForm(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=Archive"))
	body := rec.Body.String()

	// The header ends where the mail body starts; the search page is not part of
	// this document, so an old field name anywhere is a leftover.
	for _, banned := range []string{
		`class="mail-search"`,
		`name="subject"`,
		`name="from"`,
		`name="text"`,
		`name="since"`,
		`name="before"`,
		`class="search-filters"`,
	} {
		if strings.Contains(body, banned) {
			t.Errorf("mail page still carries the retired search form (%q):\n%s", banned, body)
		}
	}
	for _, want := range []string{
		`<a class="mail-search-link" aria-label="Search" href="/mail/search?folder=Archive">`,
		`id="quick-filter-q"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("mail header missing %q:\n%s", want, body)
		}
	}
}

// TestQuickFilterChipsKeepTheirState proves a reload keeps the chips checked and
// the term in the field, so the URL is the whole filter state.
func TestQuickFilterChipsKeepTheirState(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&flagged=1&attachments=1"))
	body := rec.Body.String()

	for _, want := range []string{
		`<input class="visually-hidden" type="checkbox" name="flagged" value="1" checked>`,
		`<input class="visually-hidden" type="checkbox" name="attachments" value="1" checked>`,
		`<input class="visually-hidden" type="checkbox" name="unread" value="1">`,
		`name="q" value=""`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("quick filter did not keep its state (%q):\n%s", want, body)
		}
	}
}

// TestQuickFilterClearLinkOnlyWhileFiltering proves the page offers a way back
// to the whole folder only when there is a filter to clear.
func TestQuickFilterClearLinkOnlyWhileFiltering(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{rows: []MailMessage{{UID: 1}}})

	rec := httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX"))
	if strings.Contains(rec.Body.String(), `class="quick-filter-clear"`) {
		t.Errorf("an unfiltered list offered a clear link:\n%s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	s.handleMail(rec, messageRequest(t, "/mail?folder=INBOX&q=ann"))
	if !strings.Contains(rec.Body.String(), `class="quick-filter-clear"`) {
		t.Errorf("a filtered list is missing the clear link:\n%s", rec.Body.String())
	}
}

// TestMessageListFragmentCarriesTheClearLink proves the clear link rides in the
// swapped list fragment, not in the quick filter's own form: the form is never
// re-rendered by a filter swap, so a link inside it would go stale the moment
// the first filtered list arrived.
func TestMessageListFragmentCarriesTheClearLink(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{exists: 20, matches: 1, rows: []MailMessage{{UID: 1, Subject: "invoice"}}})

	filtered := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice")
	if !strings.Contains(filtered, `class="mail-count-row"`) {
		t.Errorf("filtered fragment has no count row:\n%s", filtered)
	}
	if !strings.Contains(filtered, `class="quick-filter-clear"`) {
		t.Errorf("filtered fragment is missing the clear link:\n%s", filtered)
	}
	if !strings.Contains(filtered, `href="/mail?folder=INBOX"`) {
		t.Errorf("fragment's clear link does not point at the unfiltered folder:\n%s", filtered)
	}

	unfiltered := renderMessages(t, s, "/mail/messages?folder=INBOX")
	if !strings.Contains(unfiltered, `class="mail-count-row"`) {
		t.Errorf("unfiltered fragment has no count row:\n%s", unfiltered)
	}
	if strings.Contains(unfiltered, `class="quick-filter-clear"`) {
		t.Errorf("an unfiltered fragment offered a clear link:\n%s", unfiltered)
	}
}

// TestMessageListNoMatchStateKeepsAWayOut proves the no-match state still offers
// the clear link, even though the notice itself no longer duplicates it: the
// count row above the notice carries it.
func TestMessageListNoMatchStateKeepsAWayOut(t *testing.T) {
	s := messageTestServer(t, &fakeMessageStore{exists: 200})

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=nothingmatches")

	if !strings.Contains(body, "No messages match this filter.") {
		t.Errorf("no-match state is missing its notice:\n%s", body)
	}
	if !strings.Contains(body, `class="quick-filter-clear"`) {
		t.Errorf("no-match state is missing the clear link:\n%s", body)
	}
	if !strings.Contains(body, `href="/mail?folder=INBOX"`) {
		t.Errorf("no-match clear link does not point at the unfiltered folder:\n%s", body)
	}
}

// TestMessageListSyncingFilterIsNotANoMatchState proves a still-filling folder
// does not claim the filter excluded everything: rows it would match may simply
// not be cached yet, so the progress line stays the honest answer.
func TestMessageListSyncingFilterIsNotANoMatchState(t *testing.T) {
	store := &fakeMessageStore{syncing: true, cached: 7, exists: 200}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice")

	if strings.Contains(body, "No messages match this filter.") {
		t.Errorf("a syncing folder claimed the filter matched nothing:\n%s", body)
	}
	if !strings.Contains(body, "Syncing… 7 of 200") {
		t.Errorf("a syncing filtered folder dropped its progress line:\n%s", body)
	}
}

// TestFilteredListMessageBackKeepsTheFilter proves a message opened from a
// filtered list returns to that same filtered list, not the unfiltered folder.
func TestFilteredListMessageBackKeepsTheFilter(t *testing.T) {
	store := &fakeMessageStore{rows: []MailMessage{{UID: 7, Subject: "invoice"}}}
	s := messageTestServer(t, store)

	body := renderMessages(t, s, "/mail/messages?folder=INBOX&q=invoice&unread=1")

	for _, want := range []string{
		`back=%2Fmail%3Ffolder%3DINBOX%26page%3D1%26q%3Dinvoice%26unread%3D1`,
		`hx-push-url="true"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("filtered message link missing %q:\n%s", want, body)
		}
	}
}
