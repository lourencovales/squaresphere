package server

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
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

// TestContactSaveRejectsAnInvalidPhone proves a phone line that could not be
// dialled is reported on the phones row and the typed values echo back, so the
// edit is not lost to a validation failure.
func TestContactSaveRejectsAnInvalidPhone(t *testing.T) {
	book := newFakeContacts()
	s := contactsErrorServer(t, book)

	rec := postContacts(t, s, contactsUser(), "/contacts/save", url.Values{
		"csrf_token":   {"csrf-1"},
		"display_name": {"Alice Example"},
		"phones":       {"555 0100\ncall the office"},
		"note":         {"kept"},
	}, s.handleContactSave)

	body := rec.Body.String()
	if len(book.created) != 0 {
		t.Fatalf("created %d contacts despite an invalid phone number, want 0", len(book.created))
	}
	if !strings.Contains(body, "One of the phone numbers is not valid.") {
		t.Errorf("save does not report the phone validation failure:\n%s", body)
	}
	if !strings.Contains(body, `aria-invalid="true"`) {
		t.Errorf("the phones row is not marked invalid:\n%s", body)
	}
	if !strings.Contains(body, ">555 0100\ncall the office</textarea>") {
		t.Errorf("save lost the typed phone numbers:\n%s", body)
	}
	if !strings.Contains(body, ">kept</textarea>") {
		t.Errorf("save lost the typed note:\n%s", body)
	}
}

// TestParseContactPhonesEnforcesTheCap proves the phone list is bounded with its
// own message, the way the email list is, so a pasted column cannot grow without
// limit.
func TestParseContactPhonesEnforcesTheCap(t *testing.T) {
	var lines []string
	for i := range maxContactPhones + 1 {
		lines = append(lines, fmt.Sprintf("+1 555 %04d", i))
	}

	if _, err := parseContactPhones(strings.Join(lines, "\n")); err == nil {
		t.Fatal("parseContactPhones accepted more than the cap")
	}
	got, err := parseContactPhones(strings.Join(lines[:maxContactPhones], "\n"))
	if err != nil || len(got) != maxContactPhones {
		t.Errorf("parseContactPhones rejected the cap itself: got %d, err %v", len(got), err)
	}
}

// TestContactMatchesFindsAPhoneANoteAndAnAddress proves search reaches the PIM
// fields as well as the name, organization and emails: a contact is found by the
// number someone rings, the place they live and the note that explains them.
func TestContactMatchesFindsAPhoneANoteAndAnAddress(t *testing.T) {
	contact := addressbook.Contact{
		DisplayName:  "Alice Example",
		Organization: "Example Ltd",
		Title:        "Burrow Engineer",
		Emails:       []string{"alice@example.org"},
		Phones:       []addressbook.Phone{{Number: "+1 555 0100", Types: []string{"cell"}}},
		Addresses:    []addressbook.Address{{Street: "1 Main St", Locality: "Springfield"}},
		Note:         "Met at the conference.",
	}

	for _, query := range []string{"555 0100", "conference", "springfield", "burrow"} {
		if !contactMatches(contact, query) {
			t.Errorf("contactMatches missed %q", query)
		}
	}
	if contactMatches(contact, "unrelated") {
		t.Error("contactMatches matched an unrelated query")
	}
}
