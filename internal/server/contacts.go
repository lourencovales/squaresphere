package server

import (
	"context"
	"html/template"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"git.assilvestrar.club/lourenco/webmail/internal/addressbook"
	"git.assilvestrar.club/lourenco/webmail/internal/uerr"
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

// ErrorAttr is the aria-invalid/aria-describedby pair for the contact input
// named id, empty for the form's other inputs.
func (p contactsPage) ErrorAttr(id string) template.HTMLAttr {
	if p.ErrorField != id {
		return ""
	}
	return template.HTMLAttr(` aria-invalid="true" aria-describedby="contact-error"`)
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

// contactForm is the create/edit form's values.
type contactForm struct {
	Path         string
	UID          string
	DisplayName  string
	Emails       string
	Organization string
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

// handleContactList renders only the list, so an as-you-type search swaps the
// rows without replacing (and blurring) the search box.
func (s *Server) handleContactList(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	page := contactsPage{
		CSRFToken: user.CSRFToken,
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
	}
	page.Contacts, page.ListError = s.contactRows(r.Context(), user, page.Query)
	s.renderContacts(w, r, "contacts-list", page)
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
	s.renderContactsSection(w, r, user, page)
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
	want := strings.TrimSpace(email)
	return slices.ContainsFunc(contacts, func(contact addressbook.Contact) bool {
		return slices.ContainsFunc(contact.Emails, func(known string) bool {
			return strings.EqualFold(strings.TrimSpace(known), want)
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
	s.renderContacts(w, r, "contacts", page)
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
	return contactRows(filterContacts(contacts, query)), ""
}

// renderContacts renders the named contacts template, logging a render
// failure rather than emitting a half-written response.
func (s *Server) renderContacts(w http.ResponseWriter, r *http.Request, name string, page contactsPage) {
	if err := s.render.Render(w, r, name, page); err != nil {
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
	email = strings.TrimSpace(email)
	if email == "" {
		return contactForm{}
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return contactForm{}
	}
	return contactForm{Emails: addr.Address}
}

// formFromRequest echoes the submitted contact form for re-rendering.
func formFromRequest(r *http.Request) contactForm {
	return contactForm{
		Path:         strings.TrimSpace(r.FormValue("path")),
		UID:          strings.TrimSpace(r.FormValue("uid")),
		DisplayName:  strings.TrimSpace(r.FormValue("display_name")),
		Emails:       strings.TrimSpace(r.FormValue("emails")),
		Organization: strings.TrimSpace(r.FormValue("organization")),
	}
}

// formFromContact fills the edit form from a stored contact.
func formFromContact(contact addressbook.Contact) contactForm {
	return contactForm{
		Path:         contact.Path,
		UID:          contact.UID,
		DisplayName:  contact.DisplayName,
		Emails:       strings.Join(contact.Emails, ", "),
		Organization: contact.Organization,
	}
}

// contactFromForm validates the form and builds a Contact. A contact must carry
// at least a name or one email address.
func contactFromForm(form contactForm) (addressbook.Contact, string, error) {
	emails, err := parseContactEmails(form.Emails)
	if err != nil {
		return addressbook.Contact{}, "contact-emails", err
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
// query.
func contactMatches(contact addressbook.Contact, lowerQuery string) bool {
	if strings.Contains(strings.ToLower(contact.DisplayName), lowerQuery) ||
		strings.Contains(strings.ToLower(contact.Organization), lowerQuery) {
		return true
	}
	for _, email := range contact.Emails {
		if strings.Contains(strings.ToLower(email), lowerQuery) {
			return true
		}
	}
	return false
}

// contactRows maps stored contacts onto the list's rows.
func contactRows(contacts []addressbook.Contact) []contactRow {
	rows := make([]contactRow, 0, len(contacts))
	for _, contact := range contacts {
		rows = append(rows, contactRow{
			Path:         contact.Path,
			DisplayName:  contactDisplayName(contact),
			EmailsLabel:  strings.Join(contact.Emails, ", "),
			Organization: contact.Organization,
			EditURL:      "/contacts/edit?path=" + url.QueryEscape(contact.Path),
		})
	}
	return rows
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
