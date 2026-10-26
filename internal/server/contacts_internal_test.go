package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/addressbook"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fakeContacts is the ContactStore seam stand-in: an in-memory address book
// that records writes, so the handlers are tested without a CardDAV server.
type fakeContacts struct {
	contacts map[string]addressbook.Contact
	order    []string

	listErr error
	getErr  error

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
	c.Path = "/book/" + c.DisplayName + ".vcf"
	if c.UID == "" {
		c.UID = "generated-uid"
	}
	f.created = append(f.created, c)
	f.add(c)
	return c, nil
}

func (f *fakeContacts) Update(_ context.Context, c addressbook.Contact) (addressbook.Contact, error) {
	f.updated = append(f.updated, c)
	f.contacts[c.Path] = c
	return c, nil
}

func (f *fakeContacts) Delete(_ context.Context, path string) error {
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
	ren, err := web.New(webmail.Templates())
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

func TestContactsPageListsAndCarriesCredentials(t *testing.T) {
	store := seededContacts()
	factory := &fakeContactsFactory{store: store}
	s := contactsTestServer(t, factory)

	rec := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Alice Gopher", "alice@example.org", "Bob Builder", "bob@example.org"} {
		if !strings.Contains(body, want) {
			t.Errorf("contacts page missing %q:\n%s", want, body)
		}
	}
	if factory.username != "alice@example.org" || factory.password != "s3cret" {
		t.Errorf("factory got (%q, %q), want the session credentials", factory.username, factory.password)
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

func TestContactListFragmentFiltersWithoutTheForm(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})

	rec := getContacts(t, s, contactsUser(), "/contacts/list?q=alice", s.handleContactList)
	body := rec.Body.String()
	if !strings.Contains(body, "Alice Gopher") {
		t.Errorf("list fragment missing the match:\n%s", body)
	}
	if strings.Contains(body, "<form") {
		t.Errorf("list fragment should not include the edit form:\n%s", body)
	}
	if strings.Contains(body, "Bob Builder") {
		t.Errorf("list fragment kept a non-match:\n%s", body)
	}
}

func TestContactListFragmentShowsLoadError(t *testing.T) {
	store := seededContacts()
	store.listErr = errors.New("carddav down")
	s := contactsTestServer(t, &fakeContactsFactory{store: store})

	rec := getContacts(t, s, contactsUser(), "/contacts/list", s.handleContactList)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "could not be loaded") {
		t.Errorf("list fragment missing the load error:\n%s", rec.Body.String())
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
