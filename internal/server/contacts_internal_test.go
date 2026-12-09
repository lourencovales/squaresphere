package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeContacts is the ContactStore seam stand-in: an in-memory address book
// that records writes, so the handlers are tested without a CardDAV server.
type fakeContacts struct {
	contacts map[string]addressbook.Contact
	order    []string

	listErr error
	getErr  error
	// writeErr makes Create, Update and Delete fail, so a handler's save and
	// delete error branches can be exercised.
	writeErr error

	created []addressbook.Contact
	updated []addressbook.Contact
	deleted []string
}

func newFakeContacts() *fakeContacts {
	return &fakeContacts{contacts: make(map[string]addressbook.Contact)}
}

func (f *fakeContacts) add(c addressbook.Contact) {
	f.contacts[c.Path] = c
	f.order = append(f.order, c.Path)
}

func (f *fakeContacts) List(context.Context) ([]addressbook.Contact, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]addressbook.Contact, 0, len(f.order))
	for _, path := range f.order {
		out = append(out, f.contacts[path])
	}
	return out, nil
}

func (f *fakeContacts) Get(_ context.Context, path string) (addressbook.Contact, error) {
	if f.getErr != nil {
		return addressbook.Contact{}, f.getErr
	}
	c, ok := f.contacts[path]
	if !ok {
		return addressbook.Contact{}, errors.New("contact not found")
	}
	return c, nil
}

func (f *fakeContacts) Create(_ context.Context, c addressbook.Contact) (addressbook.Contact, error) {
	if f.writeErr != nil {
		return addressbook.Contact{}, f.writeErr
	}
	c.Path = "/book/" + c.DisplayName + ".vcf"
	if c.UID == "" {
		c.UID = "generated-uid"
	}
	f.created = append(f.created, c)
	f.add(c)
	return c, nil
}

func (f *fakeContacts) Update(_ context.Context, c addressbook.Contact) (addressbook.Contact, error) {
	if f.writeErr != nil {
		return addressbook.Contact{}, f.writeErr
	}
	f.updated = append(f.updated, c)
	f.contacts[c.Path] = c
	return c, nil
}

func (f *fakeContacts) Delete(_ context.Context, path string) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	f.deleted = append(f.deleted, path)
	delete(f.contacts, path)
	for i, p := range f.order {
		if p == path {
			f.order = append(f.order[:i], f.order[i+1:]...)
			break
		}
	}
	return nil
}

// fakeContactsFactory records the credentials it was handed and returns one
// fake store, so a test can assert the session password reached the seam.
type fakeContactsFactory struct {
	store    *fakeContacts
	username string
	password string
}

func (f *fakeContactsFactory) ForUser(username, password string) ContactStore {
	f.username = username
	f.password = password
	return f.store
}

// contactsTestServer builds the real templates over the contacts seam. A nil
// factory leaves the address book unwired.
func contactsTestServer(t *testing.T, f ContactStoreFactory) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if f == nil {
		return New(logger, ren, nil)
	}
	return New(logger, ren, nil, WithContacts(f))
}

// contactsUser is an authenticated user with a fixed CSRF token.
func contactsUser() *AuthUser {
	return &AuthUser{ID: 7, Username: "alice@example.org", Password: "s3cret", CSRFToken: "csrf-1"}
}

// getContacts drives a GET handler with the authenticated user in the context.
func getContacts(t *testing.T, s *Server, user *AuthUser, target string, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// postContacts drives a POST handler with the authenticated user and form.
func postContacts(t *testing.T, s *Server, user *AuthUser, target string, form url.Values, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

// seededContacts is two contacts with distinct names, emails and organizations.
func seededContacts() *fakeContacts {
	f := newFakeContacts()
	f.add(addressbook.Contact{
		Path:         "/book/alice.vcf",
		UID:          "uid-alice",
		DisplayName:  "Alice Gopher",
		Emails:       []string{"alice@example.org"},
		Organization: "Gophers",
	})
	f.add(addressbook.Contact{
		Path:        "/book/bob.vcf",
		UID:         "uid-bob",
		DisplayName: "Bob Builder",
		Emails:      []string{"bob@example.org"},
	})
	return f
}

// TestContactsListSortsByNameCaseInsensitively proves the list the reader sees
// is ordered by name rather than in whatever order the CardDAV collection
// answers in. The seed is deliberately not alphabetical, one name is
// lowercased, "alice" and "Bob" pin the case-insensitivity, and the nameless
// contact — which the row labels with its first email — is seeded in the middle
// and must land last instead of sitting between "Bob" and "Zoe" by that email.
// "Åse" and "émile" pin the collation: both sort among the ASCII names by the
// letter they start with, where a byte comparison would send them past "Zoe"
// into the tail of the list.
func TestContactsListSortsByNameCaseInsensitively(t *testing.T) {
	store := newFakeContacts()
	store.add(addressbook.Contact{Path: "/book/zoe.vcf", DisplayName: "Zoe", Emails: []string{"zoe@example.org"}})
	store.add(addressbook.Contact{Path: "/book/nameless.vcf", Emails: []string{"aaron@example.org"}})
	store.add(addressbook.Contact{Path: "/book/alice.vcf", DisplayName: "alice", Emails: []string{"alice@example.org"}})
	store.add(addressbook.Contact{Path: "/book/bob.vcf", DisplayName: "Bob", Emails: []string{"bob@example.org"}})
	store.add(addressbook.Contact{Path: "/book/emile.vcf", DisplayName: "émile", Emails: []string{"emile@example.org"}})
	store.add(addressbook.Contact{Path: "/book/ase.vcf", DisplayName: "Åse", Emails: []string{"ase@example.org"}})
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// "Åse" reads as an A and "émile" as an E, because the names compare by
	// English collation rather than by byte; the nameless row, labelled with the
	// email it falls back to, reads after every named one instead of between
	// them.
	want := []string{"alice", "Åse", "Bob", "émile", "Zoe", "aaron@example.org"}
	if got := contactNameOrder(t, rec.Body.String()); !slices.Equal(got, want) {
		t.Errorf("the list reads %v, want %v", got, want)
	}
}

// TestContactRowsSortsInParallel proves the sort can run in the concurrent
// renders an HTTP server gives it: a collator is not safe for shared use, so
// the pool must hand each caller its own, and one shared collator would make
// this test fail under -race.
func TestContactRowsSortsInParallel(t *testing.T) {
	contacts := []addressbook.Contact{
		{Path: "/book/zoe.vcf", DisplayName: "Zoe"},
		{Path: "/book/emile.vcf", DisplayName: "émile"},
		{Path: "/book/ase.vcf", DisplayName: "Åse"},
	}

	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			rows := contactRows(contacts, "")
			var names []string
			for _, row := range rows {
				names = append(names, row.DisplayName)
			}
			if want := []string{"Åse", "émile", "Zoe"}; !slices.Equal(names, want) {
				t.Errorf("the list reads %v, want %v", names, want)
			}
		})
	}
	wg.Wait()
}

// TestContactRowsSortsByPathOnATiedName proves the tiebreak: a book holding two
// contacts called the same thing renders them in resource-path order, so a
// reload cannot swap the two rows.
func TestContactRowsSortsByPathOnATiedName(t *testing.T) {
	rows := contactRows([]addressbook.Contact{
		{Path: "/book/b-smith.vcf", DisplayName: "Alex Smith"},
		{Path: "/book/a-smith.vcf", DisplayName: "Alex Smith"},
	}, "")
	var paths []string
	for _, row := range rows {
		paths = append(paths, row.Path)
	}
	if want := []string{"/book/a-smith.vcf", "/book/b-smith.vcf"}; !slices.Equal(paths, want) {
		t.Errorf("tied names read %v, want %v", paths, want)
	}
}

// TestContactEditKeepsTheActiveSearch proves the row's Edit link carries the
// active search, so editing a contact from a filtered list returns to that
// filtered list rather than to the whole address book.
func TestContactEditKeepsTheActiveSearch(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	filtered := getContacts(t, s, contactsUser(), "/contacts?q=bob", s.handleContacts).Body.String()
	if !strings.Contains(filtered, `hx-get="/contacts/edit?path=%2Fbook%2Fbob.vcf&amp;q=bob"`) {
		t.Errorf("the filtered list's Edit link does not carry the search:\n%s", filtered)
	}

	unfiltered := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts).Body.String()
	if !strings.Contains(unfiltered, `hx-get="/contacts/edit?path=%2Fbook%2Fbob.vcf"`) {
		t.Errorf("the unfiltered list's Edit link does not name the contact path:\n%s", unfiltered)
	}
	if strings.Contains(unfiltered, "&amp;q=") {
		t.Errorf("an unfiltered list's Edit link carries an empty search:\n%s", unfiltered)
	}
}

// contactNameOrder returns the display names the list rendered, in the order it
// rendered them, so an assertion reads the order the person reads.
func contactNameOrder(t *testing.T, body string) []string {
	t.Helper()
	const open = `class="contact-name">`
	var names []string
	for rest := body; ; {
		start := strings.Index(rest, open)
		if start < 0 {
			return names
		}
		rest = rest[start+len(open):]
		end := strings.Index(rest, "</span>")
		if end < 0 {
			t.Fatalf("a rendered contact name has no closing span:\n%s", body)
		}
		names = append(names, rest[:end])
		rest = rest[end:]
	}
}

func TestContactsPageListsAndCarriesCredentials(t *testing.T) {
	store := seededContacts()
	factory := &fakeContactsFactory{store: store}
	s := contactsTestServer(t, factory)

	rec := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	// Unfiltered, a row is the contact's name and its action: the emails are
	// drawn only while a query is active, where they are what explains a match
	// (TestContactsSearchShowsTheFieldsAMatchCanHideIn).
	for _, want := range []string{"Alice Gopher", "Bob Builder"} {
		if !strings.Contains(body, want) {
			t.Errorf("contacts page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `class="contact-emails"`) {
		t.Errorf("the unfiltered list draws a contact's emails, which is not what the row is for:\n%s", body)
	}
	if factory.username != "alice@example.org" || factory.password != "s3cret" {
		t.Errorf("factory got (%q, %q), want the session credentials", factory.username, factory.password)
	}
}

// TestContactsSearchShowsTheFieldsAMatchCanHideIn proves a filtered row draws the
// fields a query can match on: the search reads the organization, job title,
// note, addresses, emails and phones, so a name-only row would answer with a
// result whose reason is invisible.
func TestContactsSearchShowsTheFieldsAMatchCanHideIn(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	body := getContacts(t, s, contactsUser(), "/contacts?q=example.org", s.handleContacts).Body.String()
	for _, want := range []string{"Bob Builder", "bob@example.org"} {
		if !strings.Contains(body, want) {
			t.Errorf("a filtered row does not show the field the query matched; missing %q:\n%s", want, body)
		}
	}
}

func TestContactsSearchFiltersTheList(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts?q=bob", s.handleContacts)
	body := rec.Body.String()
	if !strings.Contains(body, "Bob Builder") {
		t.Errorf("search for bob dropped the match:\n%s", body)
	}
	if strings.Contains(body, "Alice Gopher") {
		t.Errorf("search for bob kept a non-match:\n%s", body)
	}
}

// TestContactListRendersThePageWithFilteredResults proves the search route is the
// contacts page carrying one set of results: an as-you-type search is answered
// with the whole document (v2.0 ticket 04b), and the swap site's hx-select takes
// #contacts-list out of it. The search field is in the response on purpose — a
// reader who lands on this URL types in it — and it is the narrow hx-select, not
// a missing field, that keeps the typed-in one in place.
func TestContactListRendersThePageWithFilteredResults(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts/list?q=alice", s.handleContactList)
	body := rec.Body.String()
	if !strings.Contains(body, "Alice Gopher") {
		t.Errorf("contacts page missing the match:\n%s", body)
	}
	if strings.Contains(body, "Bob Builder") {
		t.Errorf("contacts page kept a non-match:\n%s", body)
	}
	for _, want := range []string{`<section class="contacts page" id="contacts"`, `id="contacts-query"`, `<main id="main"`, `<header class="app-bar"`} {
		if !strings.Contains(body, want) {
			t.Errorf("contacts page missing %q:\n%s", want, body)
		}
	}
	if got := strings.Count(body, `id="contacts-list"`); got != 1 {
		t.Errorf("the page drew %d #contacts-list regions, want exactly 1:\n%s", got, body)
	}
}

// TestContactListRendersTheLoadError proves a failed address-book read is
// reported on the page the search route now answers with.
func TestContactListRendersTheLoadError(t *testing.T) {
	store := seededContacts()
	store.listErr = errors.New("carddav down")
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/list", s.handleContactList)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "could not be loaded") {
		t.Errorf("contacts page missing the load error:\n%s", rec.Body.String())
	}
}

func TestContactEditLoadsTheForm(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts/edit?path=%2Fbook%2Fbob.vcf", s.handleContactEdit)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(body, `name="path" value="/book/bob.vcf"`) {
		t.Errorf("edit form missing the resource path:\n%s", body)
	}
	if !strings.Contains(body, `value="Bob Builder"`) {
		t.Errorf("edit form missing the contact name:\n%s", body)
	}
	if !strings.Contains(body, "/contacts/delete") {
		t.Errorf("edit form missing the delete control:\n%s", body)
	}
}

func TestContactSaveCreates(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"display_name": {"Carol Coder"},
		"emails":       {"carol@example.org"},
		"organization": {"Coders"},
	}, s.handleContactSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.created) != 1 {
		t.Fatalf("created %d contacts, want 1", len(store.created))
	}
	if store.created[0].DisplayName != "Carol Coder" || store.created[0].Emails[0] != "carol@example.org" {
		t.Errorf("created = %+v", store.created[0])
	}
	if !strings.Contains(rec.Body.String(), "Contact saved.") {
		t.Errorf("response missing the saved notice:\n%s", rec.Body.String())
	}
}

func TestContactSaveUpdatesExisting(t *testing.T) {
	store := seededContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {"/book/bob.vcf"},
		"uid":          {"uid-bob"},
		"display_name": {"Robert Builder"},
		"emails":       {"robert@example.org"},
	}, s.handleContactSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.updated) != 1 {
		t.Fatalf("updated %d contacts, want 1", len(store.updated))
	}
	if store.updated[0].Path != "/book/bob.vcf" || store.updated[0].UID != "uid-bob" {
		t.Errorf("updated = %+v", store.updated[0])
	}
}

func TestContactSaveRejectsEmptyContact(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token": {"csrf-1"},
	}, s.handleContactSave)
	if len(store.created) != 0 {
		t.Errorf("created %d contacts, want 0", len(store.created))
	}
	if !strings.Contains(rec.Body.String(), "Add a name or at least one email address.") {
		t.Errorf("response missing the validation message:\n%s", rec.Body.String())
	}
}

func TestContactSaveRejectsBadEmail(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token": {"csrf-1"},
		"emails":     {"not-an-email"},
	}, s.handleContactSave)
	if len(store.created) != 0 {
		t.Errorf("created %d contacts, want 0", len(store.created))
	}
	if !strings.Contains(rec.Body.String(), "not valid") {
		t.Errorf("response missing the email validation message:\n%s", rec.Body.String())
	}
}

func TestContactSaveRejectsBadCSRF(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"wrong"},
		"display_name": {"Mallory"},
	}, s.handleContactSave)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(store.created) != 0 {
		t.Errorf("created %d contacts despite bad CSRF", len(store.created))
	}
}

func TestContactDeleteRemovesTheContact(t *testing.T) {
	store := seededContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/book/bob.vcf"},
	}, s.handleContactDelete)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.deleted) != 1 || store.deleted[0] != "/book/bob.vcf" {
		t.Fatalf("deleted = %v, want [/book/bob.vcf]", store.deleted)
	}
	if !strings.Contains(rec.Body.String(), "Contact deleted.") {
		t.Errorf("response missing the deleted notice:\n%s", rec.Body.String())
	}
}

func TestContactsUnavailableWithoutFactory(t *testing.T) {
	s := contactsTestServer(t, nil)

	rec := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts)
	if !strings.Contains(rec.Body.String(), "unavailable") {
		t.Errorf("unwired contacts page should say unavailable:\n%s", rec.Body.String())
	}
}

func TestComposeSuggestionsPopulateDatalist(t *testing.T) {
	store := seededContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/compose", s.handleCompose)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	for _, want := range []string{`datalist id="contact-suggestions"`, `value="alice@example.org"`, `value="bob@example.org"`} {
		if !strings.Contains(body, want) {
			t.Errorf("compose page missing %q:\n%s", want, body)
		}
	}
}

// TestContactDeleteConfirmNamesTheContact proves the contact delete
// confirmation fragment names the card that would go, submits to the unchanged
// POST route, and links back to the address book with the active search.
func TestContactDeleteConfirmNamesTheContact(t *testing.T) {
	store := seededContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/delete/confirm?path=%2Fbook%2Fbob.vcf&q=bob", s.handleContactDeleteConfirm)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.deleted) != 0 {
		t.Fatalf("delete confirmation deleted %v, want nothing deleted yet", store.deleted)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"data-focus-after-swap",
		"Delete this contact?",
		"Bob Builder",
		"bob@example.org",
		`action="/contacts/delete"`,
		`hx-post="/contacts/delete"`,
		`name="path" value="/book/bob.vcf"`,
		`name="q" value="bob"`,
		`href="/contacts?q=bob"`,
		`name="csrf_token"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("delete confirmation missing %q:\n%s", want, body)
		}
	}
}

// TestContactDeleteConfirmReportsAnUnknownPath proves an unknown contact falls
// back to the address book carrying an error rather than confirming a delete
// that cannot happen.
func TestContactDeleteConfirmReportsAnUnknownPath(t *testing.T) {
	store := seededContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/delete/confirm?path=%2Fbook%2Fmissing.vcf", s.handleContactDeleteConfirm)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "That contact could not be loaded.") {
		t.Errorf("unknown contact did not surface an error:\n%s", body)
	}
	if strings.Contains(body, "Delete this contact?") {
		t.Errorf("unknown contact still rendered a confirmation:\n%s", body)
	}
}

// TestContactExistsComparesCaseInsensitively pins the message header's address
// book check (ticket 10): a sender already in the book is recognised whatever
// case the From header and the card spell the address in.
func TestContactExistsComparesCaseInsensitively(t *testing.T) {
	store := newFakeContacts()
	store.add(addressbook.Contact{
		Path:        "/book/alice.vcf",
		DisplayName: "Alice",
		Emails:      []string{"Alice@Example.ORG"},
	})
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	for _, email := range []string{"alice@example.org", "Alice@Example.ORG", " alice@example.org "} {
		exists, available := s.contactExists(t.Context(), contactsUser(), email)
		if !exists || !available {
			t.Errorf("contactExists(%q) = (exists %v, available %v), want (true, true)", email, exists, available)
		}
	}
}

// TestContactExistsReportsAMissingAddress is the other half: an address the
// book does not hold is absent from a book that could be read, which is what
// makes the message header offer "Add to contacts".
func TestContactExistsReportsAMissingAddress(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	exists, available := s.contactExists(t.Context(), contactsUser(), "stranger@example.org")
	if exists || !available {
		t.Errorf("contactExists(stranger) = (exists %v, available %v), want (false, true)", exists, available)
	}
}

// TestContactExistsReportsAnUnavailableBook covers both ways the book can be
// unreadable — no factory configured and a failed listing — because the message
// header must hide the action rather than offer a link that would fail.
func TestContactExistsReportsAnUnavailableBook(t *testing.T) {
	unwired := contactsTestServer(t, nil)
	if exists, available := unwired.contactExists(t.Context(), contactsUser(), "alice@example.org"); exists || available {
		t.Errorf("unwired contactExists = (exists %v, available %v), want (false, false)", exists, available)
	}

	store := seededContacts()
	store.listErr = errors.New("carddav down")
	broken := contactsTestServer(t, &fakeContactsFactory{store: store})
	if exists, available := broken.contactExists(t.Context(), contactsUser(), "alice@example.org"); exists || available {
		t.Errorf("failed-listing contactExists = (exists %v, available %v), want (false, false)", exists, available)
	}
}

// TestContactsPagePrefillsTheEmailFromTheURL covers the message header's handoff
// (D24): /contacts?email= opens the new-contact form with Emails filled and no
// contact loaded for editing.
func TestContactsPagePrefillsTheEmailFromTheURL(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts?email=alice%40example.test", s.handleContacts)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="path" value=""`) {
		t.Errorf("prefilled page is not the new-contact form:\n%s", body)
	}
	if !strings.Contains(body, `name="emails" type="text" value="alice@example.test"`) {
		t.Errorf("new-contact form is not prefilled with the sender:\n%s", body)
	}
}

// TestContactsPageIgnoresAnUnparseablePrefill keeps a hand-edited link from
// filling the form with something that would only fail on save.
func TestContactsPageIgnoresAnUnparseablePrefill(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: newFakeContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts?email=alice%3Cnot-an-address", s.handleContacts)
	if !strings.Contains(rec.Body.String(), `name="emails" type="text" value=""`) {
		t.Errorf("unparseable prefill reached the form:\n%s", rec.Body.String())
	}
}

// TestContactEditWithoutPathPrefillsTheNewContactForm covers the edit route's
// half of the handoff: no path is the create form, prefilled from ?email=
// rather than failing to load a contact that was never named.
func TestContactEditWithoutPathPrefillsTheNewContactForm(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: newFakeContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts/edit?email=alice%40example.test", s.handleContactEdit)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `name="emails" type="text" value="alice@example.test"`) {
		t.Errorf("edit route did not prefill the new-contact form:\n%s", body)
	}
	if strings.Contains(body, "could not be loaded") {
		t.Errorf("edit route without a path reported a load failure:\n%s", body)
	}
}

// TestContactSaveCreatesFromThePrefilledForm closes the loop the header action
// opens: the address the prefill put in the form saves as a real contact.
func TestContactSaveCreatesFromThePrefilledForm(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"path":         {""},
		"display_name": {"Alice Sender"},
		"emails":       {"alice@example.test"},
	}, s.handleContactSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.created) != 1 || store.created[0].Emails[0] != "alice@example.test" {
		t.Fatalf("created = %+v, want one contact carrying the prefilled address", store.created)
	}
}

// pimContact is a contact carrying every tier-1 PIM field, so the form's echo
// and save paths are exercised on all of them.
func pimContact() addressbook.Contact {
	return addressbook.Contact{
		Path:         "/book/alice.vcf",
		UID:          "uid-alice",
		DisplayName:  "Alice Gopher",
		Emails:       []string{"alice@example.org"},
		Organization: "Gophers",
		Title:        "Burrow Engineer",
		Phones: []addressbook.Phone{
			{Number: "555 0100", Types: []string{"cell"}},
			{Number: "555 0101"},
		},
		Addresses: []addressbook.Address{{
			POBox:      "Box 7",
			Extended:   "Suite 2",
			Street:     "1 Main St",
			Locality:   "Springfield",
			Region:     "OR",
			PostalCode: "97403",
			Country:    "USA",
		}},
		Note: "Met at the conference.",
	}
}

// TestContactSaveStoresThePimFields proves a submitted form reaches the store as
// a contact carrying the title, every phone line, the address rows and the note,
// so widening the form cannot silently stop at the seam.
func TestContactSaveStoresThePimFields(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"display_name": {"Alice Gopher"},
		"emails":       {"alice@example.org"},
		"organization": {"Gophers"},
		"title":        {"Burrow Engineer"},
		"phones":       {"+1 555 0100\n\n+1 555 0101\n"},
		"street":       {"1 Main St"},
		"city":         {"Springfield"},
		"region":       {"OR"},
		"postal_code":  {"97403"},
		"country":      {"USA"},
		"note":         {"Met at the conference."},
	}, s.handleContactSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.created) != 1 {
		t.Fatalf("created %d contacts, want 1", len(store.created))
	}
	created := store.created[0]
	if created.Title != "Burrow Engineer" {
		t.Errorf("Title = %q", created.Title)
	}
	if created.Note != "Met at the conference." {
		t.Errorf("Note = %q", created.Note)
	}
	if len(created.Phones) != 2 || created.Phones[0].Number != "+1 555 0100" || created.Phones[1].Number != "+1 555 0101" {
		t.Errorf("Phones = %v, want the two typed numbers", created.Phones)
	}
	want := []addressbook.Address{{Street: "1 Main St", Locality: "Springfield", Region: "OR", PostalCode: "97403", Country: "USA"}}
	if !slices.EqualFunc(created.Addresses, want, func(a, b addressbook.Address) bool {
		return a.POBox == b.POBox && a.Extended == b.Extended && a.Street == b.Street &&
			a.Locality == b.Locality && a.Region == b.Region &&
			a.PostalCode == b.PostalCode && a.Country == b.Country
	}) {
		t.Errorf("Addresses = %+v, want %+v", created.Addresses, want)
	}
}

// TestContactEditPrefillsEveryRow proves editing is the detail view: every tier-1
// field the card holds is filled into its row, one phone per line, with the PO
// box and extended address not invented into the form.
func TestContactEditPrefillsEveryRow(t *testing.T) {
	store := newFakeContacts()
	store.add(pimContact())
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/edit?path=%2Fbook%2Falice.vcf", s.handleContactEdit)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`value="Burrow Engineer"`,
		`value="1 Main St"`,
		`value="Springfield"`,
		`value="OR"`,
		`value="97403"`,
		`value="USA"`,
		// One phone per line, in the order the card holds them.
		">555 0100\n555 0101</textarea>",
		`>Met at the conference.</textarea>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit form missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Box 7") {
		t.Errorf("edit form shows the PO box the form does not model:\n%s", body)
	}
}

// TestContactSaveStoresEveryAddressRow proves the form's repeated address rows
// reach the store as an ordered list and that an all-blank row is dropped rather
// than written as an empty ADR: the row count is the browser's, and a contact
// with one filled row and one empty one carries exactly one address.
func TestContactSaveStoresEveryAddressRow(t *testing.T) {
	store := newFakeContacts()
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"display_name": {"Alice Gopher"},
		"street":       {"1 Main St", ""},
		"city":         {"Springfield", ""},
		"region":       {"OR", ""},
		"postal_code":  {"97403", ""},
		"country":      {"USA", ""},
	}, s.handleContactSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(store.created) != 1 {
		t.Fatalf("created %d contacts, want 1", len(store.created))
	}
	addresses := store.created[0].Addresses
	if len(addresses) != 1 {
		t.Fatalf("Addresses = %+v, want the one filled row and no blank ADR", addresses)
	}
	if addresses[0].Street != "1 Main St" || addresses[0].Locality != "Springfield" || addresses[0].Region != "OR" {
		t.Errorf("Addresses[0] = %+v, want the typed row", addresses[0])
	}
}

// TestContactAddressRowAddAndRemove proves the address rows' two controls work
// without a script: both buttons submit the form to the save handler, which
// applies the row edit to the values it echoed and re-renders without writing.
// The submitted contact is never reached, so a half-typed edit survives the row
// edit.
func TestContactAddressRowAddAndRemove(t *testing.T) {
	cases := []struct {
		name   string
		form   url.Values
		rows   int // the address row groups the re-rendered form carries
		street string
	}{
		{
			name: "add another row",
			form: url.Values{
				"csrf_token": {"csrf-1"}, "display_name": {"Alice Gopher"},
				"add_address": {"1"},
				"street":      {"1 Main St"}, "city": {"Springfield"},
			},
			rows:   2,
			street: "1 Main St",
		},
		{
			name: "remove the first row",
			form: url.Values{
				"csrf_token": {"csrf-1"}, "display_name": {"Alice Gopher"},
				"remove_address": {"0"},
				"street":         {"1 Main St", "9 Office Park"}, "city": {"Springfield", "Portland"},
			},
			rows:   1,
			street: "9 Office Park",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeContacts()
			s := contactsTestServer(t, &fakeContactsFactory{store: store})

			rec := postContacts(t, s, contactsUser(), "/contacts/save", tc.form, s.handleContactSave)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if len(store.created) != 0 || len(store.updated) != 0 {
				t.Errorf("a row edit wrote to the store: created %d, updated %d", len(store.created), len(store.updated))
			}
			body := rec.Body.String()
			if got := strings.Count(body, `class="address-row"`); got != tc.rows {
				t.Errorf("form carries %d address rows, want %d:\n%s", got, tc.rows, body)
			}
			if !strings.Contains(body, `value="`+tc.street+`"`) {
				t.Errorf("the re-rendered form lost the typed street %q:\n%s", tc.street, body)
			}
		})
	}
}

// TestContactEditRendersOneRowGroupPerAddress proves the edit form shows every
// address the card carries, each with its own remove control, instead of
// collapsing them onto one set of street/city rows.
func TestContactEditRendersOneRowGroupPerAddress(t *testing.T) {
	store := newFakeContacts()
	store.add(addressbook.Contact{
		Path:        "/book/alice.vcf",
		UID:         "uid-alice",
		DisplayName: "Alice Gopher",
		Addresses: []addressbook.Address{
			{Street: "1 Main St", Locality: "Springfield", Region: "OR", PostalCode: "97403", Country: "USA"},
			{Street: "9 Office Park", Locality: "Portland"},
		},
	})
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/edit?path=%2Fbook%2Falice.vcf", s.handleContactEdit)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if got := strings.Count(body, `class="address-row"`); got != 2 {
		t.Errorf("form carries %d address rows, want one per stored address:\n%s", got, body)
	}
	for _, want := range []string{
		`value="1 Main St"`, `value="9 Office Park"`,
		// The rows are numbered from one for a person reading them, while the
		// index each remove button submits stays 0-based.
		`aria-label="Address 1"`, `aria-label="Address 2"`,
		`>Remove address 1</button>`, `>Remove address 2</button>`,
		`name="remove_address" value="0"`, `name="remove_address" value="1"`,
		`name="add_address"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the edit form is missing %q:\n%s", want, body)
		}
	}
	// A contact with no address renders no row group, only the add control.
	store2 := newFakeContacts()
	store2.add(addressbook.Contact{Path: "/book/alice.vcf", UID: "uid-alice", DisplayName: "Alice Gopher"})
	plain := contactsTestServer(t, &fakeContactsFactory{store: store2})
	rec = getContacts(t, plain, contactsUser(), "/contacts/edit?path=%2Fbook%2Falice.vcf", plain.handleContactEdit)
	if strings.Contains(rec.Body.String(), `class="address-row"`) {
		t.Error("a contact with no address rendered an address row")
	}
	if !strings.Contains(rec.Body.String(), `name="add_address"`) {
		t.Error("a contact with no address has no control to add one")
	}
}

// TestContactAddressRowLabelledOneSubmitsIndexZero pins the two halves of the
// row numbering together: the first row is "Address 1" to a person and
// `remove_address=0` on the wire, so relabelling the rows from one cannot
// silently shift which row a remove button deletes.
func TestContactAddressRowLabelledOneSubmitsIndexZero(t *testing.T) {
	store := newFakeContacts()
	store.add(addressbook.Contact{
		Path:        "/book/alice.vcf",
		UID:         "uid-alice",
		DisplayName: "Alice Gopher",
		Addresses: []addressbook.Address{
			{Street: "1 Main St", Locality: "Springfield"},
			{Street: "9 Office Park", Locality: "Portland"},
		},
	})
	s := contactsTestServer(t, &fakeContactsFactory{store: store})
	body := getContacts(t, s, contactsUser(), "/contacts/edit?path=%2Fbook%2Falice.vcf", s.handleContactEdit).Body.String()

	const firstRemove = `>Remove address 1</button>`
	if !strings.Contains(body, `aria-label="Address 1"`) || !strings.Contains(body, firstRemove) {
		t.Fatalf("the first row is not labelled as address 1:\n%s", body)
	}
	if strings.Contains(body, `aria-label="Address 0"`) || strings.Contains(body, "Remove address 0") {
		t.Errorf("an address row is still labelled from zero:\n%s", body)
	}

	// The remove control the label names carries the 0-based index of that row.
	at := strings.Index(body, firstRemove)
	button := body[strings.LastIndex(body[:at], "<button"):at]
	const prefix = `name="remove_address" value="`
	start := strings.Index(button, prefix)
	if start < 0 {
		t.Fatalf("the first row's remove button carries no index: %s", button)
	}
	index, _, ok := strings.Cut(button[start+len(prefix):], `"`)
	if !ok {
		t.Fatalf("the first row's remove button has an unterminated index: %s", button)
	}
	if index != "0" {
		t.Errorf("the row labelled Address 1 submits remove_address=%q, want the 0-based index \"0\"", index)
	}

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":     {"csrf-1"},
		"display_name":   {"Alice Gopher"},
		"remove_address": {index},
		"street":         {"1 Main St", "9 Office Park"},
		"city":           {"Springfield", "Portland"},
	}, s.handleContactSave)
	rendered := rec.Body.String()
	if strings.Contains(rendered, `value="1 Main St"`) || !strings.Contains(rendered, `value="9 Office Park"`) {
		t.Errorf("removing the row labelled Address 1 did not drop the first row:\n%s", rendered)
	}
}
