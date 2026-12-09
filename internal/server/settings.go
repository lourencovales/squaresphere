package server

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/sanitize"
	"git.assilvestrar.club/lourenco/squaresphere/internal/storage"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/uerr"
)

// SettingsStore is the narrow persistence seam the settings handlers read and
// write through. It is additive to the Server's dependencies; a server built
// without it serves the built-in defaults and refuses saves, so the settings
// page works before Postgres is wired.
type SettingsStore interface {
	GetUserSettings(ctx context.Context, userID int64) (store.UserSettings, error)
	SaveUserSettings(ctx context.Context, st store.UserSettings) error
}

// WithSettings supplies the settings store. A server built without it uses the
// built-in defaults.
func WithSettings(s SettingsStore) Option {
	return func(srv *Server) { srv.settings = s }
}

// Bounds and allowed values for the settings form. The form is untrusted input,
// so the handler validates against these again on save.
const (
	minSettingsPageSize = 1
	maxSettingsPageSize = 500

	bodyPlain = "plain"
	bodyHTML  = "html"

	// darkMailOnValue is the settings form's "invert a light email in dark mode"
	// value; the other accepted value is "off".
	darkMailOnValue = "on"

	// remotePolicyDefault is the empty value: defer to the server-wide default.
	remotePolicyDefault = ""
	remotePolicyAsk     = string(sanitize.RemoteAsk)
	remotePolicyAllow   = string(sanitize.RemoteAllow)
	remotePolicyNever   = string(sanitize.RemoteNever)
)

// validListDensity reports whether density is one of the three accepted list
// shapes. Anything else — including the empty string — is not a preference the
// list can render.
func validListDensity(density string) bool {
	switch density {
	case store.ListDensityAuto, store.ListDensityCompact, store.ListDensityComfortable:
		return true
	}
	return false
}

// listDensity maps a stored or loaded value onto an accepted list shape: a row
// written before the column existed, or edited by hand, reads as auto rather
// than leaving the list with no shape. It is the one place the fallback lives, so
// the settings form and the list agree.
func listDensity(density string) string {
	if validListDensity(density) {
		return density
	}
	return store.ListDensityAuto
}

// validTheme reports whether theme is one of the three accepted interface
// themes. The empty value is accepted: it is the follow-the-OS default the
// sheet has always had, and the migration's column default.
func validTheme(theme string) bool {
	switch theme {
	case store.ThemeFollowOS, store.ThemeLight, store.ThemeDark:
		return true
	}
	return false
}

// themeSetting maps a stored or loaded value onto an accepted theme: a row
// written before the column existed, or edited by hand, reads as follow-the-OS
// rather than rendering a theme nobody chose. It is the one place the fallback
// lives, so the settings form and the layout agree.
func themeSetting(theme string) string {
	if validTheme(theme) {
		return theme
	}
	return store.ThemeFollowOS
}

// commonTimezones populates the settings form's datalist. It is a suggestion
// list, not a whitelist: any IANA name the host recognises is accepted.
var commonTimezones = []string{
	"UTC",
	"Europe/Lisbon",
	"Europe/London",
	"Europe/Berlin",
	"Europe/Madrid",
	"America/New_York",
	"America/Chicago",
	"America/Los_Angeles",
	"America/Sao_Paulo",
	"Asia/Tokyo",
	"Asia/Kolkata",
	"Australia/Sydney",
}

// settingsPage is the settings template's view model.
type settingsPage struct {
	CSRFToken string

	PageSize       int
	BodyPreference string
	RemotePolicy   string
	Timezone       string
	// ListDensity is the list shape the density select shows as chosen.
	ListDensity string
	// Theme is the interface theme the select shows as chosen: light, dark, or
	// the empty follow-the-OS default (ADR-0032).
	Theme string
	// DarkMail is the dark-mail setting: whether a light HTML body is inverted
	// in the message frame when the browser reports a dark colour scheme.
	DarkMail bool

	Timezones []string

	// Calendars are the user's calendars with their saved colour and visibility,
	// rendered as the Show toggles the display preferences own since v2.0.
	Calendars []calendarLegend

	// Push is the Web Push reminder state (ticket 6): whether the feature is
	// configured on this server, and the public key a subscription must carry.
	PushEnabled    bool
	VAPIDPublicKey string

	// Identities are the user's stored send-as identities, each rendered as an
	// editable row.
	Identities []identityRow
	// NewIdentity is the add-identity form's values, echoed back on a rejected
	// submission.
	NewIdentity identityForm

	// Error is a validation or persistence failure to show above the form.
	Error string
	// Saved reports that the last save succeeded.
	Saved bool
	// IdentityError and IdentitySaved report the outcome of an identity edit.
	IdentityError string
	IdentitySaved bool
}

// identityDeleteConfirmView is the render model for the identity delete
// confirmation fragment: which identity would go, the POST that deletes it, and
// the link back to the settings page.
type identityDeleteConfirmView struct {
	CSRFToken   string
	ID          int64
	DisplayName string
	Address     string
	CancelURL   string
}

// identityRow is one editable identity in the settings list: the stored values,
// or the submitted values when that row was just rejected.
type identityRow struct {
	ID          int64
	DisplayName string
	Address     string
	ReplyTo     string

	// Error and ErrorField carry the validation failure for this row, so the
	// message is rendered inside the form that failed and its input can point
	// at it with aria-describedby.
	Error      string
	ErrorField string
}

// ErrorAttr is the aria-invalid/aria-describedby pair for the input named
// field, empty for the row's other inputs.
func (r identityRow) ErrorAttr(field string) template.HTMLAttr {
	return identityFieldAttr("identity-"+strconv.FormatInt(r.ID, 10), r.ErrorField, field)
}

// identityFieldAttr renders the aria attributes that tie an identity input to
// its inline error message, or nothing when another field failed.
func identityFieldAttr(prefix, failed, field string) template.HTMLAttr {
	if failed != field {
		return ""
	}
	return template.HTMLAttr(` aria-invalid="true" aria-describedby="` + prefix + `-error"`)
}

// identityForm is the add-identity form's values, echoed back on rejection.
type identityForm struct {
	DisplayName string
	Address     string
	ReplyTo     string

	// Error and ErrorField carry a validation failure for the new-identity
	// form, as identityRow does for a stored one.
	Error      string
	ErrorField string
}

// ErrorAttr is the aria-invalid/aria-describedby pair for the input named
// field, empty for the form's other inputs.
func (f identityForm) ErrorAttr(field string) template.HTMLAttr {
	return identityFieldAttr("identity-new", f.ErrorField, field)
}

// identityFieldError is a rejected identity form value together with the input
// it belongs to, so the settings template can associate the message with that
// input rather than showing it only above the whole form.
type identityFieldError struct {
	// Field is the input name: display_name, address or reply_to.
	Field   string
	Message string
}

// Error renders the validation message.
func (e *identityFieldError) Error() string { return e.Message }

// identitySubmission is one parsed identity form post, before validation is
// separated from persistence: UserID scopes the write, ID zero means insert.
type identitySubmission struct {
	ID          int64
	UserID      int64
	DisplayName string
	Address     string
	ReplyTo     string
}

// applyUserSettings loads the user's stored preferences onto the AuthUser. A
// store error is logged and the defaults are kept, so a settings outage never
// locks a user out of their mail.
func (s *Server) applyUserSettings(ctx context.Context, u *AuthUser) {
	if s.settings == nil {
		return
	}
	st, err := s.settings.GetUserSettings(ctx, u.ID)
	if err != nil {
		s.logger.ErrorContext(ctx, "load user settings",
			"request_id", RequestID(ctx), "user", u.Username, "error", err)
		return
	}
	u.PageSize = st.PageSize
	u.BodyPreference = st.BodyPreference
	u.ListDensity = listDensity(st.ListDensity)
	u.DarkMail = st.DarkMail
	u.Theme = themeSetting(st.Theme)
	if st.RemotePolicy != "" {
		// An explicit user choice overrides the server-wide default; the empty
		// value keeps deferring to it.
		u.RemotePolicy = sanitize.ParseRemotePolicy(st.RemotePolicy)
	}
	if loc, err := time.LoadLocation(st.Timezone); err == nil {
		u.Location = loc
	}
}

// settingsView builds the form model from the user's effective preferences.
func (s *Server) settingsView(user *AuthUser) settingsPage {
	pageSize := user.PageSize
	if pageSize < minSettingsPageSize || pageSize > maxSettingsPageSize {
		pageSize = defaultMessagePageSize
	}
	body := user.BodyPreference
	if body != bodyHTML {
		body = bodyPlain
	}
	return settingsPage{
		CSRFToken:      user.CSRFToken,
		PushEnabled:    s.pushSender != nil,
		VAPIDPublicKey: s.pushPublicKey,
		PageSize:       pageSize,
		BodyPreference: body,
		RemotePolicy:   string(user.RemotePolicy),
		Timezone:       locationName(user.Location),
		Timezones:      commonTimezones,
		ListDensity:    listDensity(user.ListDensity),
		DarkMail:       user.DarkMail,
		Theme:          themeSetting(user.Theme),
	}
}

// locationName renders a location as its IANA name, or "" for UTC.
func locationName(loc *time.Location) string {
	if loc == nil || loc == time.UTC {
		return ""
	}
	return loc.String()
}

// applyIdentityDraft maps the stored identities and a rejected submission onto
// the view. The row a rejected edit came from is rendered with the submitted
// values so the user does not retype them; a submission with no id pre-fills the
// add-identity form instead.
func applyIdentityDraft(view *settingsPage, stored []store.Identity, draft identitySubmission) {
	view.Identities = make([]identityRow, 0, len(stored))
	for _, id := range stored {
		row := identityRow{ID: id.ID, DisplayName: id.DisplayName, Address: id.Address, ReplyTo: id.ReplyTo}
		if draft.ID != 0 && draft.ID == id.ID {
			row.DisplayName, row.Address, row.ReplyTo = draft.DisplayName, draft.Address, draft.ReplyTo
		}
		view.Identities = append(view.Identities, row)
	}
	if draft.ID == 0 {
		view.NewIdentity = identityForm{DisplayName: draft.DisplayName, Address: draft.Address, ReplyTo: draft.ReplyTo}
	}
}

// identityStoreRows loads the user's identities for the settings list. A load
// failure is logged and yields an empty list, so an identity outage degrades the
// preferences page instead of blocking it.
func (s *Server) identityStoreRows(ctx context.Context, user *AuthUser) []store.Identity {
	identities, err := s.userIdentities(ctx, user)
	if err != nil {
		s.logger.ErrorContext(ctx, "load identities",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return nil
	}
	return identities
}

// completeSettingsView fills the view's identity list from the store.
func (s *Server) completeSettingsView(ctx context.Context, user *AuthUser, view settingsPage) settingsPage {
	applyIdentityDraft(&view, s.identityStoreRows(ctx, user), identitySubmission{})
	view.Calendars = s.settingsCalendars(ctx, user)
	return view
}

// settingsCalendars loads the per-calendar visibility toggles the display
// preferences render. No calendar seam, or a load failure, leaves the section out
// rather than blocking the page's other preferences.
func (s *Server) settingsCalendars(ctx context.Context, user *AuthUser) []calendarLegend {
	calStore, ok := s.calendarStore(user)
	if !ok {
		return nil
	}
	calendars, err := calStore.ListCalendars(ctx)
	if err != nil {
		s.logger.ErrorContext(ctx, "settings: list calendars",
			"request_id", RequestID(ctx), "user", user.Username, "error", err)
		return nil
	}
	legend, colours := legendFor(calendars, s.calendarPrefsByPath(ctx, user.ID))
	// The agenda paints each event with its calendar's colour; this page renders
	// only the toggles and their dots, so the per-event list goes unused.
	_ = colours
	return legend
}

// handleSettings renders the preferences form.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	view := s.completeSettingsView(r.Context(), user, s.settingsView(user))
	s.renderSettings(w, r, view, http.StatusOK)
}

// handleSettingsPost validates and persists the preferences form, re-rendering
// the page with a notice rather than redirecting so the outcome is visible in
// the swapped fragment.
func (s *Server) handleSettingsPost(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	submitted := submittedSettings(r)
	submitted = s.completeSettingsView(r.Context(), user, submitted)
	settings, err := parseSettingsForm(r, user.ID)
	if err != nil {
		submitted.Error = uerr.PageMessage(err)
		s.renderSettings(w, r, submitted, http.StatusOK)
		return
	}
	if s.settings == nil {
		submitted.Error = "Saving settings is unavailable."
		s.renderSettings(w, r, submitted, http.StatusOK)
		return
	}
	if err := s.settings.SaveUserSettings(r.Context(), settings); err != nil {
		s.logger.ErrorContext(r.Context(), "save user settings",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		submitted.Error = "Your settings could not be saved. Please try again."
		s.renderSettings(w, r, submitted, http.StatusOK)
		return
	}
	// Reflect the stored values immediately so the re-rendered form and the
	// user's next request agree without a second store round trip.
	user.PageSize = settings.PageSize
	user.BodyPreference = settings.BodyPreference
	user.ListDensity = settings.ListDensity
	user.DarkMail = settings.DarkMail
	user.Theme = settings.Theme
	user.RemotePolicy = ""
	if settings.RemotePolicy != "" {
		user.RemotePolicy = sanitize.ParseRemotePolicy(settings.RemotePolicy)
	}
	user.Location = nil
	if loc, err := time.LoadLocation(settings.Timezone); err == nil {
		user.Location = loc
	}
	view := s.settingsView(user)
	view = s.completeSettingsView(r.Context(), user, view)
	view.Saved = true
	s.renderSettings(w, r, view, http.StatusOK)
}

// handleIdentitySave creates or updates one send-as identity from the settings
// form and re-renders the page with the outcome.
func (s *Server) handleIdentitySave(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}

	draft, fieldErr := parseIdentitySubmission(r, user.ID)
	if fieldErr != nil {
		s.renderIdentityError(w, r, user, draft, fieldErr.Field, fieldErr.Message)
		return
	}
	if s.identities == nil {
		s.renderIdentityError(w, r, user, draft, "", "Saving identities is unavailable.")
		return
	}
	if _, err := s.identities.SaveIdentity(r.Context(), store.Identity{
		ID:          draft.ID,
		UserID:      user.ID,
		DisplayName: draft.DisplayName,
		Address:     draft.Address,
		ReplyTo:     draft.ReplyTo,
	}); err != nil {
		s.logger.ErrorContext(r.Context(), "save identity",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		if storage.IsUniqueViolation(err) {
			s.renderIdentityError(w, r, user, draft, "", "You already have an identity for that address.")
			return
		}
		s.renderIdentityError(w, r, user, draft, "", "Your identity could not be saved. Please try again.")
		return
	}
	view := s.settingsView(user)
	view = s.completeSettingsView(r.Context(), user, view)
	view.IdentitySaved = true
	s.renderSettings(w, r, view, http.StatusOK)
}

// handleIdentityDelete removes one send-as identity and re-renders the page.
func (s *Server) handleIdentityDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if err := r.ParseForm(); err != nil || !validCSRF(r, user.CSRFToken) {
		s.renderError(w, r, http.StatusForbidden, sessionExpiredError)
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.FormValue("identity_id")), 10, 64)
	if err != nil || id == 0 {
		s.renderIdentityError(w, r, user, identitySubmission{}, "", "That identity could not be identified. Please reload the page and try again.")
		return
	}
	if s.identities == nil {
		s.renderIdentityError(w, r, user, identitySubmission{}, "", "Saving identities is unavailable.")
		return
	}
	if err := s.identities.DeleteIdentity(r.Context(), user.ID, id); err != nil {
		s.logger.ErrorContext(r.Context(), "delete identity",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderIdentityError(w, r, user, identitySubmission{}, "", "Your identity could not be deleted. Please try again.")
		return
	}
	view := s.settingsView(user)
	view = s.completeSettingsView(r.Context(), user, view)
	view.IdentitySaved = true
	// The settings page this response re-renders is a page the bar does not
	// name: the form was reached through the pushed confirm URL. Name the page
	// the response renders — the response-header half of the history rule, the
	// same way the calendar save's HX-Push-Url does.
	w.Header().Set("HX-Push-Url", "/settings")
	s.renderSettings(w, r, view, http.StatusOK)
}

// handleIdentityDeleteConfirm renders the delete confirmation for one send-as
// identity into the settings region, so Delete asks before it acts. The POST
// route it submits to is unchanged.
func (s *Server) handleIdentityDeleteConfirm(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	id, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("identity_id")), 10, 64)
	if err != nil || id == 0 {
		s.renderIdentityError(w, r, user, identitySubmission{}, "", "That identity could not be identified. Please reload the page and try again.")
		return
	}
	view := identityDeleteConfirmView{CSRFToken: user.CSRFToken, ID: id, CancelURL: "/settings"}
	identities, listErr := s.userIdentities(r.Context(), user)
	if listErr != nil {
		s.logger.ErrorContext(r.Context(), "load identities",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", listErr)
	}
	for _, identity := range identities {
		if identity.ID == id {
			view.DisplayName, view.Address = identity.DisplayName, identity.Address
			break
		}
	}
	if view.Address == "" {
		s.renderIdentityError(w, r, user, identitySubmission{}, "", "That identity could not be found. Please reload the page and try again.")
		return
	}
	if err := s.render.Render(w, r, "identity-delete-confirm", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render identity delete confirmation",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// renderIdentityError re-renders the settings page with the rejected identity
// submission echoed back and the error shown. A field names the input the
// message belongs to, so the message is rendered inside that form and the input
// can point at it with aria-describedby; an empty field is a failure about the
// form as a whole and stays above the list.
func (s *Server) renderIdentityError(w http.ResponseWriter, r *http.Request, user *AuthUser, draft identitySubmission, field, message string) {
	view := s.settingsView(user)
	applyIdentityDraft(&view, s.identityStoreRows(r.Context(), user), draft)
	if field == "" {
		view.IdentityError = message
		s.renderSettings(w, r, view, http.StatusOK)
		return
	}
	if draft.ID == 0 {
		view.NewIdentity.Error = message
		view.NewIdentity.ErrorField = field
		s.renderSettings(w, r, view, http.StatusOK)
		return
	}
	for i := range view.Identities {
		if view.Identities[i].ID == draft.ID {
			view.Identities[i].Error = message
			view.Identities[i].ErrorField = field
			s.renderSettings(w, r, view, http.StatusOK)
			return
		}
	}
	// The submitted row is not in the list any more: report the failure above
	// the form rather than dropping it.
	view.IdentityError = message
	s.renderSettings(w, r, view, http.StatusOK)
}

// parseIdentitySubmission validates one identity form post. The address is
// required and both addresses are parsed to bare addr-specs, so a display name
// has its own field and cannot be smuggled into the address.
func parseIdentitySubmission(r *http.Request, userID int64) (identitySubmission, *identityFieldError) {
	id, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("identity_id")), 10, 64)
	draft := identitySubmission{
		ID:          id,
		UserID:      userID,
		DisplayName: strings.TrimSpace(r.FormValue("display_name")),
		// Raw values are echoed back on a validation failure, so the user does
		// not retype what they entered.
		Address: strings.TrimSpace(r.FormValue("address")),
		ReplyTo: strings.TrimSpace(r.FormValue("reply_to")),
	}
	// The display name becomes an iCalendar CN parameter, and go-ical writes
	// parameter values raw, so a line break here could split a property line.
	if strings.ContainsAny(draft.DisplayName, "\r\n\x00") {
		return draft, &identityFieldError{Field: "display_name", Message: "The display name cannot contain line breaks."}
	}
	address, err := parseIdentityAddress("From address", draft.Address)
	if err != nil {
		return draft, &identityFieldError{Field: "address", Message: uerr.PageMessage(err)}
	}
	draft.Address = address
	if draft.ReplyTo != "" {
		replyTo, err := parseIdentityAddress("Reply-To", draft.ReplyTo)
		if err != nil {
			return draft, &identityFieldError{Field: "reply_to", Message: uerr.PageMessage(err)}
		}
		draft.ReplyTo = replyTo
	}
	return draft, nil
}

// parseIdentityAddress parses one required-or-optional identity address field
// to its bare addr-spec.
func parseIdentityAddress(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", &uerr.Message{Text: fmt.Sprintf("The %s is required.", field)}
	}
	addr, err := mail.ParseAddress(value)
	if err != nil {
		return "", uerr.WithMessage(err, fmt.Sprintf("The %s is not a valid email address.", field))
	}
	return addr.Address, nil
}

// renderSettings renders the settings page, logging a template failure rather
// than emitting a half-written response.
func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, view settingsPage, status int) {
	if err := s.render.RenderStatus(w, r, status, "settings", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render settings page",
			"request_id", RequestID(r.Context()), "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "")
	}
}

// submittedSettings echoes the raw form values for re-rendering after a
// validation failure, so the user does not lose what they typed.
func submittedSettings(r *http.Request) settingsPage {
	pageSize, _ := strconv.Atoi(strings.TrimSpace(r.FormValue("page_size")))
	return settingsPage{
		CSRFToken:      r.FormValue(csrfFormField),
		PageSize:       pageSize,
		BodyPreference: strings.TrimSpace(r.FormValue("body_preference")),
		RemotePolicy:   strings.TrimSpace(r.FormValue("remote_policy")),
		Timezone:       strings.TrimSpace(r.FormValue("timezone")),
		Timezones:      commonTimezones,
		ListDensity:    strings.TrimSpace(r.FormValue("list_density")),
		DarkMail:       formDarkMail(r),
		Theme:          themeSetting(strings.ToLower(strings.TrimSpace(r.FormValue("theme")))),
	}
}

// parseSettingsForm validates the submitted form and builds the settings row.
// Every failure message names the field and its accepted range so the form can
// be corrected without guessing.
func parseSettingsForm(r *http.Request, userID int64) (store.UserSettings, error) {
	pageSize, err := strconv.Atoi(strings.TrimSpace(r.FormValue("page_size")))
	if err != nil || pageSize < minSettingsPageSize || pageSize > maxSettingsPageSize {
		return store.UserSettings{}, &uerr.Message{Text: fmt.Sprintf("Page size must be a whole number between %d and %d.", minSettingsPageSize, maxSettingsPageSize)}
	}
	body := strings.ToLower(strings.TrimSpace(r.FormValue("body_preference")))
	switch body {
	case bodyPlain, bodyHTML:
	default:
		return store.UserSettings{}, &uerr.Message{Text: fmt.Sprintf("Message body preference must be %s or %s.", bodyPlain, bodyHTML)}
	}
	policy := strings.ToLower(strings.TrimSpace(r.FormValue("remote_policy")))
	switch policy {
	case remotePolicyDefault, remotePolicyAsk, remotePolicyAllow, remotePolicyNever:
	default:
		return store.UserSettings{}, &uerr.Message{Text: "Remote image policy is not recognized."}
	}
	tz := strings.TrimSpace(r.FormValue("timezone"))
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return store.UserSettings{}, uerr.WithMessage(err, fmt.Sprintf("Timezone %q is not a known IANA location.", tz))
		}
	}
	density := strings.ToLower(strings.TrimSpace(r.FormValue("list_density")))
	if !validListDensity(density) {
		return store.UserSettings{}, &uerr.Message{Text: fmt.Sprintf("List density must be %s, %s, or %s.",
			store.ListDensityAuto, store.ListDensityCompact, store.ListDensityComfortable)}
	}
	theme := strings.ToLower(strings.TrimSpace(r.FormValue("theme")))
	if !validTheme(theme) {
		return store.UserSettings{}, &uerr.Message{Text: "Theme is not recognized."}
	}
	return store.UserSettings{
		UserID:         userID,
		PageSize:       pageSize,
		BodyPreference: body,
		RemotePolicy:   policy,
		Timezone:       tz,
		ListDensity:    density,
		DarkMail:       formDarkMail(r),
		Theme:          theme,
	}, nil
}

// formDarkMail reads the dark-mail select. The form posts "on" or "off" —
// two explicit values rather than a checkbox, so an absent field is a malformed
// submission and not a silently-disabled preference. Anything unrecognised
// reads as off: a preference this reader has to switch on is the safe answer for
// an unparseable one.
func formDarkMail(r *http.Request) bool {
	return strings.ToLower(strings.TrimSpace(r.FormValue("dark_mail"))) == darkMailOnValue
}
