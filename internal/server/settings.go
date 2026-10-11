package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"git.assilvestrar.club/lourenco/webmail/internal/sanitize"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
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

	// remotePolicyDefault is the empty value: defer to the server-wide default.
	remotePolicyDefault = ""
	remotePolicyAsk     = string(sanitize.RemoteAsk)
	remotePolicyAllow   = string(sanitize.RemoteAllow)
	remotePolicyNever   = string(sanitize.RemoteNever)
)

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

	Timezones []string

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

// identityRow is one editable identity in the settings list: the stored values,
// or the submitted values when that row was just rejected.
type identityRow struct {
	ID          int64
	DisplayName string
	Address     string
	ReplyTo     string
}

// identityForm is the add-identity form's values, echoed back on rejection.
type identityForm struct {
	DisplayName string
	Address     string
	ReplyTo     string
}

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
		PageSize:       pageSize,
		BodyPreference: body,
		RemotePolicy:   string(user.RemotePolicy),
		Timezone:       locationName(user.Location),
		Timezones:      commonTimezones,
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
	return view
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
		submitted.Error = err.Error()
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

	draft, err := parseIdentitySubmission(r, user.ID)
	if err != nil {
		s.renderIdentityError(w, r, user, draft, err.Error())
		return
	}
	if s.identities == nil {
		s.renderIdentityError(w, r, user, draft, "Saving identities is unavailable.")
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
		if isUniqueViolation(err) {
			s.renderIdentityError(w, r, user, draft, "You already have an identity for that address.")
			return
		}
		s.renderIdentityError(w, r, user, draft, "Your identity could not be saved. Please try again.")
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
		s.renderIdentityError(w, r, user, identitySubmission{}, "That identity could not be identified. Please reload the page and try again.")
		return
	}
	if s.identities == nil {
		s.renderIdentityError(w, r, user, identitySubmission{}, "Saving identities is unavailable.")
		return
	}
	if err := s.identities.DeleteIdentity(r.Context(), user.ID, id); err != nil {
		s.logger.ErrorContext(r.Context(), "delete identity",
			"request_id", RequestID(r.Context()), "user", user.Username, "error", err)
		s.renderIdentityError(w, r, user, identitySubmission{}, "Your identity could not be deleted. Please try again.")
		return
	}
	view := s.settingsView(user)
	view = s.completeSettingsView(r.Context(), user, view)
	view.IdentitySaved = true
	s.renderSettings(w, r, view, http.StatusOK)
}

// renderIdentityError re-renders the settings page with the rejected identity
// submission echoed back and the error shown.
func (s *Server) renderIdentityError(w http.ResponseWriter, r *http.Request, user *AuthUser, draft identitySubmission, message string) {
	view := s.settingsView(user)
	applyIdentityDraft(&view, s.identityStoreRows(r.Context(), user), draft)
	view.IdentityError = message
	s.renderSettings(w, r, view, http.StatusOK)
}

// isUniqueViolation reports whether err is a Postgres unique-constraint
// violation (SQLSTATE 23505), so a duplicate identity address can be reported
// as such instead of a generic save failure.
func isUniqueViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23505"
}

// parseIdentitySubmission validates one identity form post. The address is
// required and both addresses are parsed to bare addr-specs, so a display name
// has its own field and cannot be smuggled into the address.
func parseIdentitySubmission(r *http.Request, userID int64) (identitySubmission, error) {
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
		return draft, fmt.Errorf("The display name cannot contain line breaks.")
	}
	address, err := parseIdentityAddress("From address", draft.Address)
	if err != nil {
		return draft, err
	}
	draft.Address = address
	if draft.ReplyTo != "" {
		replyTo, err := parseIdentityAddress("Reply-To", draft.ReplyTo)
		if err != nil {
			return draft, err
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
		return "", fmt.Errorf("The %s is required.", field)
	}
	addr, err := mail.ParseAddress(value)
	if err != nil {
		return "", fmt.Errorf("The %s is not a valid email address.", field)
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
	}
}

// parseSettingsForm validates the submitted form and builds the settings row.
// Every failure message names the field and its accepted range so the form can
// be corrected without guessing.
func parseSettingsForm(r *http.Request, userID int64) (store.UserSettings, error) {
	pageSize, err := strconv.Atoi(strings.TrimSpace(r.FormValue("page_size")))
	if err != nil || pageSize < minSettingsPageSize || pageSize > maxSettingsPageSize {
		return store.UserSettings{}, fmt.Errorf("Page size must be a whole number between %d and %d.", minSettingsPageSize, maxSettingsPageSize)
	}
	body := strings.ToLower(strings.TrimSpace(r.FormValue("body_preference")))
	switch body {
	case bodyPlain, bodyHTML:
	default:
		return store.UserSettings{}, fmt.Errorf("Message body preference must be %s or %s.", bodyPlain, bodyHTML)
	}
	policy := strings.ToLower(strings.TrimSpace(r.FormValue("remote_policy")))
	switch policy {
	case remotePolicyDefault, remotePolicyAsk, remotePolicyAllow, remotePolicyNever:
	default:
		return store.UserSettings{}, fmt.Errorf("Remote image policy is not recognized.")
	}
	tz := strings.TrimSpace(r.FormValue("timezone"))
	if tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return store.UserSettings{}, fmt.Errorf("Timezone %q is not a known IANA location.", tz)
		}
	}
	return store.UserSettings{
		UserID:         userID,
		PageSize:       pageSize,
		BodyPreference: body,
		RemotePolicy:   policy,
		Timezone:       tz,
	}, nil
}
