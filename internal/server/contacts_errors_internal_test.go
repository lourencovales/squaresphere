package server

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/addressbook"
)

// contactsErrorServer builds a server over a fake address book that can be told
// to fail reads or writes.
func contactsErrorServer(t *testing.T, book *fakeContacts) *Server {
	t.Helper()
	return contactsTestServer(t, &fakeContactsFactory{store: book})
}

// TestContactDeleteConfirmRequiresAContact proves the confirmation names the
// missing selection instead of rendering an empty destructive panel.
func TestContactDeleteConfirmRequiresAContact(t *testing.T) {
	s := contactsErrorServer(t, newFakeContacts())

	rec := getContacts(t, s, contactsUser(), "/contacts/delete/confirm?q=ann", s.handleContactDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "No contact was selected.") {
		t.Errorf("confirmation does not ask for a contact:\n%s", body)
	}
}

// TestContactDeleteConfirmReportsAnUnloadableContact proves a CardDAV read
// failure is reported on the page, not answered by an empty confirmation.
func TestContactDeleteConfirmReportsAnUnloadableContact(t *testing.T) {
	book := newFakeContacts()
	book.getErr = errors.New("carddav unreachable")
	s := contactsErrorServer(t, book)

	rec := getContacts(t, s, contactsUser(), "/contacts/delete/confirm?path=/book/a.vcf", s.handleContactDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "That contact could not be loaded.") {
		t.Errorf("confirmation does not report the load failure:\n%s", body)
	}
}

// TestContactDeleteRequiresAContact proves the POST cannot delete without
// naming a card, and that nothing is written when it does not.
func TestContactDeleteRequiresAContact(t *testing.T) {
	book := newFakeContacts()
	s := contactsErrorServer(t, book)

	rec := postContacts(t, s, contactsUser(), "/contacts/delete",
		url.Values{"csrf_token": {"csrf-1"}}, s.handleContactDelete)

	if body := rec.Body.String(); !strings.Contains(body, "No contact was selected.") {
		t.Errorf("delete does not ask for a contact:\n%s", body)
	}
	if len(book.deleted) != 0 {
		t.Errorf("delete wrote without a path: %v", book.deleted)
	}
}

// TestContactDeleteReportsAStoreFailure proves a failed delete keeps the card
// and tells the user, rather than reporting success.
func TestContactDeleteReportsAStoreFailure(t *testing.T) {
	book := newFakeContacts()
	book.writeErr = errors.New("carddav refused")
	s := contactsErrorServer(t, book)

	rec := postContacts(t, s, contactsUser(), "/contacts/delete",
		url.Values{"csrf_token": {"csrf-1"}, "path": {"/book/a.vcf"}}, s.handleContactDelete)

	body := rec.Body.String()
	if !strings.Contains(body, "The contact could not be deleted. Please try again.") {
		t.Errorf("delete does not report the store failure:\n%s", body)
	}
	if strings.Contains(body, "Contact deleted.") {
		t.Errorf("delete reported success after a store failure:\n%s", body)
	}
}

// TestContactSaveReportsAStoreFailure proves a refused write is reported and the
// typed values stay in the form, so the edit is not lost.
func TestContactSaveReportsAStoreFailure(t *testing.T) {
	book := newFakeContacts()
	book.writeErr = errors.New("carddav refused")
	s := contactsErrorServer(t, book)

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"display_name": {"Alice Example"},
		"emails":       {"alice@example.org"},
	}, s.handleContactSave)

	body := rec.Body.String()
	if !strings.Contains(body, "The contact could not be saved. Please try again.") {
		t.Errorf("save does not report the store failure:\n%s", body)
	}
	if !strings.Contains(body, `value="Alice Example"`) {
		t.Errorf("save lost the typed values after a failure:\n%s", body)
	}
}

// TestContactMatchesFindsAnEmailOnlyMatch proves the search covers the email
// list, not only the name and organization fields.
func TestContactMatchesFindsAnEmailOnlyMatch(t *testing.T) {
	contact := addressbook.Contact{
		DisplayName:  "Alice Example",
		Organization: "Example Ltd",
		Emails:       []string{"alice@example.org"},
	}

	if !contactMatches(contact, "example.org") {
		t.Error("contactMatches missed an email-only match")
	}
	if contactMatches(contact, "unrelated") {
		t.Error("contactMatches matched an unrelated query")
	}
}

// TestContactDisplayNameNeverRendersBlank pins the fallback order a row uses:
// the stored name, else the first address, else a literal placeholder.
func TestContactDisplayNameNeverRendersBlank(t *testing.T) {
	cases := map[string]struct {
		contact addressbook.Contact
		want    string
	}{
		"named":        {addressbook.Contact{DisplayName: "Alice", Emails: []string{"alice@example.org"}}, "Alice"},
		"first email":  {addressbook.Contact{Emails: []string{"alice@example.org", "a2@example.org"}}, "alice@example.org"},
		"no name/addr": {addressbook.Contact{}, "(no name)"},
	}
	for name, tc := range cases {
		if got := contactDisplayName(tc.contact); got != tc.want {
			t.Errorf("%s: contactDisplayName = %q, want %q", name, got, tc.want)
		}
	}
}

// TestParseContactEmailsRejectsTooManyAddresses proves the per-contact cap is
// enforced with its own message, so a pasted list cannot grow without bound.
func TestParseContactEmailsRejectsTooManyAddresses(t *testing.T) {
	var parts []string
	for i := range maxContactEmails + 1 {
		parts = append(parts, fmt.Sprintf("person%d@example.org", i))
	}

	if _, err := parseContactEmails(strings.Join(parts, ", ")); err == nil {
		t.Fatal("parseContactEmails accepted more than the cap")
	}
	if got, err := parseContactEmails(strings.Join(parts[:maxContactEmails], ", ")); err != nil || len(got) != maxContactEmails {
		t.Errorf("parseContactEmails rejected the cap itself: got %d, err %v", len(got), err)
	}
}

// TestContactSuggestionsAreBoundedAndFailQuietly proves compose autocomplete
// never blocks on a broken address book and never exceeds its cap.
func TestContactSuggestionsAreBoundedAndFailQuietly(t *testing.T) {
	book := newFakeContacts()
	for i := range maxContactSuggestions {
		book.add(addressbook.Contact{
			Path:        fmt.Sprintf("/book/%d.vcf", i),
			DisplayName: fmt.Sprintf("Person %d", i),
			Emails:      []string{fmt.Sprintf("p%d@example.org", i), fmt.Sprintf("q%d@example.org", i)},
		})
	}
	s := contactsErrorServer(t, book)

	if got := s.contactSuggestions(t.Context(), contactsUser()); len(got) != maxContactSuggestions {
		t.Errorf("suggestions = %d, want the %d cap", len(got), maxContactSuggestions)
	}

	book.listErr = errors.New("carddav unreachable")
	if got := s.contactSuggestions(t.Context(), contactsUser()); got != nil {
		t.Errorf("suggestions = %v after a read failure, want none", got)
	}
}

// TestContactStoreIsUnavailableWithoutAFactory proves the contacts handlers ask
// the seam before assuming an address book exists.
func TestContactStoreIsUnavailableWithoutAFactory(t *testing.T) {
	s := contactsTestServer(t, nil)
	if _, ok := s.contactStore(contactsUser()); ok {
		t.Error("contactStore reported an address book without a factory")
	}
	rec := postContacts(t, s, contactsUser(), "/contacts/delete",
		url.Values{"csrf_token": {"csrf-1"}, "path": {"/book/a.vcf"}}, s.handleContactDelete)
	if body := rec.Body.String(); !strings.Contains(body, "The address book is unavailable.") {
		t.Errorf("delete does not report the missing address book:\n%s", body)
	}
}
