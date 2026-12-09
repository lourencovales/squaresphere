package server

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"git.assilvestrar.club/lourenco/squaresphere/internal/addressbook"
	"git.assilvestrar.club/lourenco/squaresphere/internal/mailparse"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// ContactStore is the per-user address book the contacts handlers read and
// write through. It is an alias of internal/addressbook.Store so a handler-test
// fake and the production CardDAV client are interchangeable at the same seam.
type ContactStore = addressbook.Store

// ContactStoreFactory builds a per-user ContactStore from the session's mail
// credentials, so the address book needs no second credential. It is a seam so
// handler tests need no CardDAV server; production wires
// internal/addressbook.Factory.
type ContactStoreFactory interface {
	ForUser(username, password string) ContactStore
}

// WithContacts supplies the address book factory. A server built without it
// serves the contacts page as unavailable and offers no autocomplete.
func WithContacts(f ContactStoreFactory) Option {
	return func(s *Server) { s.contacts = f }
}

// maxContactSuggestions caps the compose autocomplete datalist so a large
// address book does not bloat every compose response.
const maxContactSuggestions = 100

// maxContactEmails caps the email addresses one contact may carry.
const maxContactEmails = 10

// maxContactPhones caps the phone numbers one contact may carry.
const maxContactPhones = 10

// maxContactAddresses caps the postal addresses one contact may carry. It is
// also the row count the form stops adding at, so the cap is visible in the UI
// rather than only on save.
const maxContactAddresses = 10

// contactRow is one contact as the list renders it. EditURL carries the
// resource path and the active search so editing keeps the filter.
type contactRow struct {
	Path         string
	DisplayName  string
	EmailsLabel  string
	Organization string
	EditURL      string
}

// contactsPage is the address book view model, shared by the full page and the
// search fragment.
type contactsPage struct {
	CSRFToken string
	Query     string
	Contacts  []contactRow

	// Form holds the contact being created or edited, echoing submitted values
	// on validation failure so nothing typed is lost.
	Form contactForm

	Error  string
	Notice string
	// ErrorField is the id of the contact input the error belongs to, empty
	// when the failure is about the form as a whole.
	ErrorField string

	// ListError is a load failure in the search fragment, which renders only
	// the list and so cannot use the page-level Error.
	ListError string
}

// contactPhonesField is the phones row's input id, and contactErrorID the id of
// the error element the invalid row points at.
const (
	contactPhonesField = "contact-phones"
	contactErrorID     = "contact-error"
)

// ErrorAttr is the aria-invalid/aria-describedby pair for the contact input
// named id, empty for the form's other inputs.
func (p contactsPage) ErrorAttr(id string) template.HTMLAttr {
	if p.ErrorField != id {
		return ""
	}
	return template.HTMLAttr(` aria-invalid="true" aria-describedby="` + contactErrorID + `"`)
}

// PhonesInvalid is the phones row's aria-invalid. The row's control is a
// textarea — a paired element — so it carries the error pair as attribute values
// rather than through ErrorAttr's bare attribute string; "false" is ARIA's own
// default, which is what a control without an error should say.
func (p contactsPage) PhonesInvalid() string {
	if p.ErrorField == contactPhonesField {
		return "true"
	}
	return "false"
}

// PhonesDescribedBy is the phones row's aria-describedby: the error element's id
// when that element is rendered, and an empty value — one a reader ignores — when
// it is not.
func (p contactsPage) PhonesDescribedBy() string {
	if p.ErrorField == contactPhonesField {
		return contactErrorID
	}
	return ""
}

// DeleteConfirmURL is the GET confirmation endpoint for the contact loaded in
// the form, carrying the active search so Cancel returns to the same list.
func (p contactsPage) DeleteConfirmURL() string {
	return contactDeleteConfirmURL(p.Form.Path, p.Query)
}

// contactDeleteConfirmView is the render model for the contact delete
// confirmation fragment.
type contactDeleteConfirmView struct {
	CSRFToken string
	Path      string
	Query     string
	Name      string
	Emails    string
	CancelURL string
}

// contactDeleteConfirmURL is the GET confirmation endpoint for one contact.
func contactDeleteConfirmURL(path, query string) string {
	v := url.Values{}
	v.Set("path", path)
	if query != "" {
		v.Set("q", query)
	}
	return "/contacts/delete/confirm?" + v.Encode()
}

// contactsURL is the address book URL carrying the active search, the Cancel
// target of the delete confirmation.
func contactsURL(query string) string {
	if query == "" {
		return "/contacts"
	}
	return "/contacts?q=" + url.QueryEscape(query)
}

// contactForm is the create/edit form's values. Phones is one number per line;
// Addresses is one entry per address row, and each row is the five ADR
// components the form shows, so the PO box and the extended address stay on the
// card without getting a row of their own.
type contactForm struct {
	Path         string
	UID          string
	DisplayName  string
	Emails       string
	Organization string
	Title        string
	Phones       string
	Addresses    []contactAddressForm
	Note         string
}

// contactAddressForm is one address row's five components.
type contactAddressForm struct {
	Street     string
	City       string
	Region     string
	PostalCode string
	Country    string
}

// addressRow is one address row as the template renders it: the row's index on
// the wire, the number a person reads, its field ids, and its values.
type addressRow struct {
	// Index is the row's 0-based position, which the remove button submits; it
	// is the form's wire format, not spoken or shown.
	Index int
	// Number is Index counted from one, for every human-facing label: the first
	// address is address 1.
	Number  int
	ID      string
	address contactAddressForm
}

// Street, City, Region, PostalCode and Country are the row's values, named for
// the template so a row reads one field at a time.
func (r addressRow) Street() string     { return r.address.Street }
func (r addressRow) City() string       { return r.address.City }
func (r addressRow) Region() string     { return r.address.Region }
func (r addressRow) PostalCode() string { return r.address.PostalCode }
func (r addressRow) Country() string    { return r.address.Country }

// AddressRows numbers the form's address rows and gives each one its field ids,
// so the template renders one row group per address without repeating an index.
// Index stays 0-based because the remove button submits it; Number is what the
// row's labels read.
func (p contactsPage) AddressRows() []addressRow {
	rows := make([]addressRow, len(p.Form.Addresses))
	for i, address := range p.Form.Addresses {
		rows[i] = addressRow{
			Index:   i,
			Number:  i + 1,
			ID:      "contact-address-" + strconv.Itoa(i),
			address: address,
		}
	}
	return rows
}

// handleContacts renders the address book with its optional search filter. An
// ?email= prefills the new-contact form, which is how the message header's
// "Add to contacts" action (D24) hands the sender over.
func (s *Server) handleContacts(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.renderContactsSection(w, r, user, contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
		Form:      newContactForm(r.URL.Query().Get("email")),
	})
}

// handleContactList renders the contacts page with the search results in
// #contacts-list, the as-you-type search field's target. Every entry path — the
// typed search, a URL, a reload, a history restore — is answered with the one
// contacts document the /contacts route renders, and the swap site's hx-select
// picks that region out of it (v2.0 ticket 02), so a search never replaces the
// field it was typed into.
func (s *Server) handleContactList(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
		Form:      newContactForm(""),
	}
	page.Contacts, page.ListError = s.contactRows(r.Context(), user, page.Query)
	if err := s.render.RenderPage(w, r, "contacts", page); err != nil {
		s.logger.ErrorContext(r.Context(), "render contacts list page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// handleContactEdit loads one contact into the form and renders the page with
// that form filled in. With no path it is the new-contact form, prefilled from
// ?email= the same way handleContacts does.
func (s *Server) handleContactEdit(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
	}
	path := r.URL.Query().Get("path")
	if path == "" {
		page.Form = newContactForm(r.URL.Query().Get("email"))
		s.renderContactsSection(w, r, user, page)
		return
	}
	store, ok := s.contactStore(user)
	if !ok {
		page.Error = "The address book is unavailable."
		s.renderContactsSection(w, r, user, page)
		return
	}
	contact, err := store.Get(r.Context(), path)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "contacts: load contact",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "That contact could not be loaded."
		s.renderContactsSection(w, r, user, page)
		return
	}
	page.Form = formFromContact(contact)
	s.renderContactsSection(w, r, user, page)
}

// handleContactSave creates a new contact or updates the one named by the
// form's path. The whole section is re-rendered so the list and the form agree.
func (s *Server) handleContactSave(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	page := contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.FormValue("q")),
		Form:      formFromRequest(r),
	}
	// The address rows' add and remove buttons submit the form itself: the row
	// edit is applied to the values it echoed and re-rendered, so nothing typed
	// is lost and no script is needed (the app's CSP allows no inline script).
	if r.FormValue("add_address") != "" || r.FormValue("remove_address") != "" {
		page.Form.Addresses = editAddressRow(page.Form.Addresses, r)
		s.renderContactsSection(w, r, user, page)
		return
	}
	contact, field, err := contactFromForm(page.Form)
	if err != nil {
		page.Error = uerr.PageMessage(err)
		page.ErrorField = field
		s.renderContactsSection(w, r, user, page)
		return
	}
	store, ok := s.contactStore(user)
	if !ok {
		page.Error = "The address book is unavailable."
		s.renderContactsSection(w, r, user, page)
		return
	}
	if contact.Path == "" {
		_, err = store.Create(r.Context(), contact)
	} else {
		_, err = store.Update(r.Context(), contact)
	}
	if err != nil {
		s.logger.ErrorContext(r.Context(), "contacts: save contact",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "The contact could not be saved. Please try again."
		s.renderContactsSection(w, r, user, page)
		return
	}
	page.Form = contactForm{}
	page.Notice = "Contact saved."
	// The list this response re-renders is a page the bar does not name: the
	// form was reached through a pushed edit URL. Name the address book page
	// the response renders (ADR on back/forward: the response-header half of
	// the history rule), the same way the calendar save does.
	w.Header().Set("HX-Push-Url", contactsURL(page.Query))
	s.renderContactsSection(w, r, user, page)
}

// editAddressRow applies the address row the submitted button acts on: an add
// appends one empty row (up to the cap the save enforces) and a remove drops the
// row whose index the button carried. An action that names an out-of-range row
// changes nothing rather than failing the form, because the row list the button
// was rendered from cannot be trusted more than the index it submits.
func editAddressRow(rows []contactAddressForm, r *http.Request) []contactAddressForm {
	if r.FormValue("add_address") != "" {
		if len(rows) >= maxContactAddresses {
			return rows
		}
		return append(rows, contactAddressForm{})
	}
	index, err := strconv.Atoi(r.FormValue("remove_address"))
	if err != nil || index < 0 || index >= len(rows) {
		return rows
	}
	return slices.Delete(rows, index, index+1)
}

// handleContactDelete removes the contact named by the form's path.
func (s *Server) handleContactDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	page := contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.FormValue("q")),
	}
	store, ok := s.contactStore(user)
	if !ok {
		page.Error = "The address book is unavailable."
		s.renderContactsSection(w, r, user, page)
		return
	}
	path := r.FormValue("path")
	if path == "" {
		page.Error = "No contact was selected."
		s.renderContactsSection(w, r, user, page)
		return
	}
	if err := store.Delete(r.Context(), path); err != nil {
		s.logger.ErrorContext(r.Context(), "contacts: delete contact",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page.Error = "The contact could not be deleted. Please try again."
		s.renderContactsSection(w, r, user, page)
		return
	}
	page.Notice = "Contact deleted."
	s.renderContactsSection(w, r, user, page)
}

// handleContactDeleteConfirm renders the delete confirmation for one contact
// into the address book region, so Delete asks before it removes the card. The
// POST route it submits to is unchanged.
func (s *Server) handleContactDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	path := strings.TrimSpace(r.URL.Query().Get("path"))
	if path == "" {
		page := contactsPage{CSRFToken: user.CSRFToken, Query: query, Error: "No contact was selected."}
		s.renderContactsSection(w, r, user, page)
		return
	}
	store, ok := s.contactStore(user)
	if !ok {
		page := contactsPage{CSRFToken: user.CSRFToken, Query: query, Error: "The address book is unavailable."}
		s.renderContactsSection(w, r, user, page)
		return
	}
	contact, err := store.Get(r.Context(), path)
	if err != nil {
		s.logger.ErrorContext(r.Context(), "contacts: load contact",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		page := contactsPage{CSRFToken: user.CSRFToken, Query: query, Error: "That contact could not be loaded."}
		s.renderContactsSection(w, r, user, page)
		return
	}
	view := contactDeleteConfirmView{
		CSRFToken: user.CSRFToken,
		Path:      path,
		Query:     query,
		Name:      contact.DisplayName,
		Emails:    strings.Join(contact.Emails, ", "),
		CancelURL: contactsURL(query),
	}
	if err := s.render.Render(w, r, "contact-delete-confirm", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render contact delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// contactExists reports whether email is already in the user's address book,
// and whether the book could be read at all. The message header uses it to
// offer "Add to contacts" only for an address that is genuinely missing: an
// unreachable address book reports available false, which hides the action
// instead of showing a link that would fail. The address book's List is fronted
// by the factory's short read cache, so this costs a message render no more
// than compose autocomplete already does. Addresses are compared
// case-insensitively and trimmed, matching how one person's address is spelled
// by different senders.
func (s *Server) contactExists(ctx context.Context, user *AuthUser, email string) (exists, available bool) {
	store, ok := s.contactStore(user)
	if !ok {
		return false, false
	}
	contacts, err := store.List(ctx)
	if err != nil {
		s.logger.WarnContext(ctx, "contacts: check sender in address book",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return false, false
	}
	want := mailparse.CompareKey(email)
	return slices.ContainsFunc(contacts, func(contact addressbook.Contact) bool {
		return slices.ContainsFunc(contact.Emails, func(known string) bool {
			return mailparse.CompareKey(known) == want
		})
	}), true
}

// contactStore resolves the user's address book store, or reports false when no
// factory is configured.
func (s *Server) contactStore(user *AuthUser) (ContactStore, bool) {
	if s.contacts == nil {
		return nil, false
	}
	return s.contacts.ForUser(user.Username, user.Password), true
}

// renderContactsSection lists the (filtered) contacts and renders the full
// address book section, so every write and the edit load share one code path.
func (s *Server) renderContactsSection(w http.ResponseWriter, r *http.Request, user *AuthUser, page contactsPage) {
	rows, loadErr := s.contactRows(r.Context(), user, page.Query)
	if loadErr != "" && page.Error == "" {
		page.Error = loadErr
	}
	page.Contacts = rows
	s.renderContacts(w, r, page)
}

// contactRows fetches and filters the user's contacts, returning a message for
// the page when the address book cannot be reached.
func (s *Server) contactRows(ctx context.Context, user *AuthUser, query string) ([]contactRow, string) {
	store, ok := s.contactStore(user)
	if !ok {
		return nil, "The address book is unavailable."
	}
	contacts, err := store.List(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "contacts: list contacts",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return nil, "Contacts could not be loaded. Please try again."
	}
	return contactRows(filterContacts(contacts, query), query), ""
}

// renderContacts renders the contacts page, logging a render failure rather than
// emitting a half-written response.
func (s *Server) renderContacts(w http.ResponseWriter, r *http.Request, page contactsPage) {
	if err := s.render.Render(w, r, "contacts", page); err != nil {
		s.logger.ErrorContext(r.Context(), "render contacts",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// newContactForm returns the empty create form, with Emails prefilled from the
// ?email= parameter the message header's "Add to contacts" link carries. Only a
// value that parses as exactly one RFC 5322 address is used, so a hand-edited
// link cannot put something unparseable into a field that would fail on save.
func newContactForm(email string) contactForm {
	// A new contact starts with one empty address row, so the form offers the
	// first address without an extra click; a blank row is dropped on save.
	form := contactForm{Addresses: []contactAddressForm{{}}}
	email = strings.TrimSpace(email)
	if email == "" {
		return form
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return form
	}
	form.Emails = addr.Address
	return form
}

// contactAddresses maps the form's rows onto the contact model, dropping a row
// whose five components are all blank: a row the user never filled in is not an
// address, and writing it would put an empty ADR on the card.
func contactAddresses(rows []contactAddressForm) []addressbook.Address {
	out := make([]addressbook.Address, 0, len(rows))
	for _, row := range rows {
		address := addressbook.Address{
			Street:     row.Street,
			Locality:   row.City,
			Region:     row.Region,
			PostalCode: row.PostalCode,
			Country:    row.Country,
		}
		if address.IsEmpty() {
			continue
		}
		out = append(out, address)
	}
	return out
}

// formFromRequest echoes the submitted contact form for re-rendering.
func formFromRequest(r *http.Request) contactForm {
	return contactForm{
		Path:         strings.TrimSpace(r.FormValue("path")),
		UID:          strings.TrimSpace(r.FormValue("uid")),
		DisplayName:  strings.TrimSpace(r.FormValue("display_name")),
		Emails:       strings.TrimSpace(r.FormValue("emails")),
		Organization: strings.TrimSpace(r.FormValue("organization")),
		Title:        strings.TrimSpace(r.FormValue("title")),
		// The textareas keep their line breaks; trimming the ends only drops
		// the blank lines around a pasted list.
		Phones:    strings.TrimSpace(r.FormValue("phones")),
		Addresses: addressRowsFromRequest(r),
		Note:      strings.TrimSpace(r.FormValue("note")),
	}
}

// addressRowsFromRequest reads the form's repeated address rows. The five
// components are five parallel lists — the browser submits them in document
// order — so the row count is the longest list and a component the browser omitted
// (a disabled input, say) is empty rather than shifting the row above it.
func addressRowsFromRequest(r *http.Request) []contactAddressForm {
	retrieve := func(name string) []string { return r.PostForm[name] }
	components := [5][]string{
		retrieve("street"), retrieve("city"), retrieve("region"),
		retrieve("postal_code"), retrieve("country"),
	}
	rows := slices.Max(slices.Collect(func(yield func(int) bool) {
		for _, values := range components {
			if !yield(len(values)) {
				return
			}
		}
	}))
	rows = min(rows, maxContactAddresses)
	out := make([]contactAddressForm, 0, rows)
	for i := range rows {
		at := func(values []string) string {
			if i < len(values) {
				return strings.TrimSpace(values[i])
			}
			return ""
		}
		out = append(out, contactAddressForm{
			Street:     at(components[0]),
			City:       at(components[1]),
			Region:     at(components[2]),
			PostalCode: at(components[3]),
			Country:    at(components[4]),
		})
	}
	return out
}

// formFromContact fills the edit form from a stored contact. One phone per line
// is the whole of the TEL model the form shows; the card's TYPE parameters stay
// on the stored values and are written back by the store.
func formFromContact(contact addressbook.Contact) contactForm {
	phones := make([]string, 0, len(contact.Phones))
	for _, phone := range contact.Phones {
		phones = append(phones, phone.Number)
	}
	addresses := make([]contactAddressForm, 0, len(contact.Addresses))
	for _, address := range contact.Addresses {
		addresses = append(addresses, contactAddressForm{
			Street:     address.Street,
			City:       address.Locality,
			Region:     address.Region,
			PostalCode: address.PostalCode,
			Country:    address.Country,
		})
	}
	return contactForm{
		Path:         contact.Path,
		UID:          contact.UID,
		DisplayName:  contact.DisplayName,
		Emails:       strings.Join(contact.Emails, ", "),
		Organization: contact.Organization,
		Title:        contact.Title,
		Phones:       strings.Join(phones, "\n"),
		Addresses:    addresses,
		Note:         contact.Note,
	}
}

// contactFromForm validates the form and builds a Contact. A contact must carry
// at least a name or one email address. The address's PO box and extended
// address are left empty here: the form has no row for them, and the store keeps
// the ones the card already holds.
func contactFromForm(form contactForm) (addressbook.Contact, string, error) {
	emails, err := parseContactEmails(form.Emails)
	if err != nil {
		return addressbook.Contact{}, "contact-emails", err
	}
	phones, err := parseContactPhones(form.Phones)
	if err != nil {
		return addressbook.Contact{}, contactPhonesField, err
	}
	if form.DisplayName == "" && len(emails) == 0 {
		return addressbook.Contact{}, "contact-name", &uerr.Message{Text: "Add a name or at least one email address."}
	}
	return addressbook.Contact{
		Path:         form.Path,
		UID:          form.UID,
		DisplayName:  form.DisplayName,
		Emails:       emails,
		Organization: form.Organization,
		Title:        form.Title,
		Phones:       phones,
		Addresses:    contactAddresses(form.Addresses),
		Note:         form.Note,
	}, "", nil
}

// parseContactEmails splits a comma-separated email field and validates every
// address against RFC 5322.
func parseContactEmails(raw string) ([]string, error) {
	var emails []string
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, err := mail.ParseAddress(part)
		if err != nil {
			return nil, uerr.WithMessage(err, "One of the email addresses is not valid.")
		}
		if len(emails) >= maxContactEmails {
			return nil, &uerr.Message{Text: "A contact can have at most ten email addresses."}
		}
		emails = append(emails, addr.Address)
	}
	return emails, nil
}

// parseContactPhones splits the one-number-per-line phone field. A number is
// anything that could be dialled: digits with the separators a written number
// carries (spaces, + - . and brackets) and at least two digits. A line that is
// not a number is rejected rather than stored, because a contact whose phone
// cannot be dialled is worse than an edit the user has to correct.
func parseContactPhones(raw string) ([]addressbook.Phone, error) {
	var phones []addressbook.Phone
	for line := range strings.SplitSeq(raw, "\n") {
		number := strings.TrimSpace(line)
		if number == "" {
			continue
		}
		if !looksLikePhoneNumber(number) {
			return nil, &uerr.Message{Text: "One of the phone numbers is not valid."}
		}
		if len(phones) >= maxContactPhones {
			return nil, &uerr.Message{Text: "A contact can have at most ten phone numbers."}
		}
		phones = append(phones, addressbook.Phone{Number: number})
	}
	return phones, nil
}

// looksLikePhoneNumber reports whether s could be dialled: digits and the
// separators a number is written with, with at least two digits to dial.
func looksLikePhoneNumber(s string) bool {
	digits := 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r == ' ' || r == '+' || r == '-' || r == '.' || r == '(' || r == ')':
		default:
			return false
		}
	}
	return digits >= 2
}

// filterContacts keeps the contacts matching query in the display name,
// organization, or any email. An empty query matches everything.
func filterContacts(contacts []addressbook.Contact, query string) []addressbook.Contact {
	if query == "" {
		return contacts
	}
	q := strings.ToLower(query)
	out := make([]addressbook.Contact, 0, len(contacts))
	for _, contact := range contacts {
		if contactMatches(contact, q) {
			out = append(out, contact)
		}
	}
	return out
}

// contactMatches reports whether any searchable field contains the lowercased
// query. A contact is a PIM entry, so the phone numbers, the postal address, the
// job title and the note are searchable alongside the name, organization and
// emails — "who was the plumber" is answered by the note as often as by the name.
func contactMatches(contact addressbook.Contact, lowerQuery string) bool {
	fields := []string{
		contact.DisplayName,
		contact.Organization,
		contact.Title,
		contact.Note,
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), lowerQuery) {
			return true
		}
	}
	for _, address := range contact.Addresses {
		for _, field := range []string{
			address.POBox,
			address.Extended,
			address.Street,
			address.Locality,
			address.Region,
			address.PostalCode,
			address.Country,
		} {
			if strings.Contains(strings.ToLower(field), lowerQuery) {
				return true
			}
		}
	}
	for _, email := range contact.Emails {
		if strings.Contains(strings.ToLower(email), lowerQuery) {
			return true
		}
	}
	for _, phone := range contact.Phones {
		if strings.Contains(strings.ToLower(phone.Number), lowerQuery) {
			return true
		}
	}
	return false
}

// contactRows maps stored contacts onto the list's rows, in the order the list
// reads: by display name in English collation, case-insensitively, with the
// CardDAV resource path as the tiebreak so two contacts with one name keep one
// order between requests. The store returns the server's own order, which is
// why the list looked unsorted.
func contactRows(contacts []addressbook.Contact, query string) []contactRow {
	sorted := slices.Clone(contacts)
	collator := contactCollator.Get().(*collate.Collator)
	defer contactCollator.Put(collator)
	slices.SortFunc(sorted, func(a, b addressbook.Contact) int {
		return compareContactNames(collator, a, b)
	})
	rows := make([]contactRow, 0, len(sorted))
	for _, contact := range sorted {
		rows = append(rows, contactRow{
			Path:         contact.Path,
			DisplayName:  contactDisplayName(contact),
			EmailsLabel:  strings.Join(contact.Emails, ", "),
			Organization: contact.Organization,
			EditURL:      contactEditURL(contact.Path, query),
		})
	}
	return rows
}

// contactEditURL is the edit endpoint for one contact, carrying the active
// search so editing keeps the list filtered around the contact.
func contactEditURL(path, query string) string {
	v := url.Values{}
	v.Set("path", path)
	if query != "" {
		v.Set("q", query)
	}
	return "/contacts/edit?" + v.Encode()
}

// contactCollator hands out the collator the list sorts with. A *collate.Collator
// is not safe for concurrent use and the sort runs in an HTTP handler, so each
// render borrows one and hands it back instead of sharing a package-level value;
// a pool keeps a collator per concurrent request without building the English
// tables again each time.
var contactCollator = sync.Pool{
	New: func() any { return collate.New(language.English, collate.IgnoreCase) },
}

// compareContactNames orders two contacts the way the list reads them. The
// name is contactDisplayName — the value the row shows — so a contact that
// falls back to its first email sorts where the reader sees it, and a contact
// with no name at all sorts after every named one rather than scattering
// through the alphabet under the address that stands in for it. Names compare
// by English collation, so "Åse" reads among the A's and "émile" among the E's
// rather than after the ASCII letters as byte order would put them, and
// IgnoreCase makes "alice" and "Alice" one entry in the order; the resource
// path breaks the remaining ties, and it is unique, so the order is total
// rather than dependent on the order the server happened to answer in.
func compareContactNames(collator *collate.Collator, a, b addressbook.Contact) int {
	if c := cmp.Compare(namelessRank(a), namelessRank(b)); c != 0 {
		return c
	}
	if c := collator.CompareString(contactDisplayName(a), contactDisplayName(b)); c != 0 {
		return c
	}
	return cmp.Compare(a.Path, b.Path)
}

// namelessRank sorts a contact with no display name after every named one, so
// the nameless are one block at the end instead of a scatter through the list.
// A name of only spaces is no name.
func namelessRank(contact addressbook.Contact) int {
	if strings.TrimSpace(contact.DisplayName) == "" {
		return 1
	}
	return 0
}

// contactDisplayName falls back to the first email when a contact has no name,
// so a row is never blank.
func contactDisplayName(contact addressbook.Contact) string {
	if contact.DisplayName != "" {
		return contact.DisplayName
	}
	if len(contact.Emails) > 0 {
		return contact.Emails[0]
	}
	return "(no name)"
}

// contactSuggestion is one compose autocomplete entry: an email with the
// contact's name as its label.
type contactSuggestion struct {
	Name  string
	Email string
}

// contactSuggestions returns a bounded list of email suggestions for compose
// autocomplete. A failure to load contacts yields no suggestions rather than an
// error, so a broken address book never blocks composing.
func (s *Server) contactSuggestions(ctx context.Context, user *AuthUser) []contactSuggestion {
	store, ok := s.contactStore(user)
	if !ok {
		return nil
	}
	contacts, err := store.List(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "contacts: autocomplete list",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return nil
	}
	var out []contactSuggestion
	for _, contact := range contacts {
		name := contactDisplayName(contact)
		for _, email := range contact.Emails {
			if len(out) >= maxContactSuggestions {
				return out
			}
			out = append(out, contactSuggestion{Name: name, Email: email})
		}
	}
	return out
}
