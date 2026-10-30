package server

import (
	"net/http"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/store"
)

// accountPageRoots pairs each account page's handler with the class list its
// template gives the page root. The CSS composes a page from `.page`, so the
// seam the stylesheet depends on is this class: without it a surface falls back
// to the unbounded blocks the grammar exists to stop.
func accountPageRoots(t *testing.T) map[string]string {
	t.Helper()

	identities := &fakeIdentityStore{rows: []store.Identity{
		{ID: 1, UserID: 4, Address: "alice@example.org", DisplayName: "Alice"},
	}}
	settings := identityTestServer(t, identities)
	contacts := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	filters := filtersTestServer(t, testFilterStore())

	return map[string]string{
		`class="settings page"`: getContacts(t, settings, settingsUser(), "/settings", settings.handleSettings).Body.String(),
		`class="contacts page"`: getContacts(t, contacts, contactsUser(), "/contacts", contacts.handleContacts).Body.String(),
		`class="filters page"`:  filtersRequest(t, filters, http.MethodGet, "/filters", nil, filters.handleFilters).Body.String(),
	}
}

// TestAccountPagesCarryThePageClass proves the three account pages are rendered
// as pages: the root of each carries `.page` beside its own surface class, which
// is what makes it one measured column of panels.
func TestAccountPagesCarryThePageClass(t *testing.T) {
	for want, body := range accountPageRoots(t) {
		if !strings.Contains(body, want) {
			t.Errorf("the rendered page root does not carry %s:\n%s", want, firstSection(body))
		}
	}
}

// TestAccountDeleteConfirmationsAreNotPages proves the confirmation fragment the
// same handlers render replaces the page rather than joining it: it carries
// `.confirm-delete`, whose dialog measure and centring place it, and not
// `.page`, whose column would stack it against the shell's edge.
func TestAccountDeleteConfirmationsAreNotPages(t *testing.T) {
	identities := &fakeIdentityStore{rows: []store.Identity{
		{ID: 1, UserID: 4, Address: "alice@example.org", DisplayName: "Alice"},
	}}
	settings := identityTestServer(t, identities)
	contacts := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	filters := filtersTestServer(t, testFilterStore())

	cases := map[string]string{
		`class="settings confirm-delete"`: getContacts(t, settings, settingsUser(),
			"/settings/identities/delete/confirm?identity_id=1", settings.handleIdentityDeleteConfirm).Body.String(),
		`class="contacts confirm-delete"`: getContacts(t, contacts, contactsUser(),
			"/contacts/delete/confirm?path=/book/alice.vcf", contacts.handleContactDeleteConfirm).Body.String(),
		`class="filters confirm-delete"`: filtersRequest(t, filters, http.MethodGet,
			"/filters/delete/confirm?script=work", nil, filters.handleFilterDeleteConfirm).Body.String(),
	}
	for want, body := range cases {
		if !strings.Contains(body, want) {
			t.Errorf("the delete confirmation does not carry %s:\n%s", want, firstSection(body))
		}
		if strings.Contains(firstSection(body), "page") {
			t.Errorf("the delete confirmation joined the page column instead of standing alone:\n%s", firstSection(body))
		}
	}
}

// firstSection returns the rendered page's opening section tag, so a failure
// message shows the root that carries the classes instead of the whole document.
func firstSection(body string) string {
	start := strings.Index(body, "<section")
	if start < 0 {
		return body
	}
	end := strings.Index(body[start:], ">")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end+1]
}
