package server

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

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

	// Error is a validation or persistence failure to show above the form.
	Error string
	// Saved reports that the last save succeeded.
	Saved bool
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

// handleSettings renders the preferences form.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.renderSettings(w, r, s.settingsView(user), http.StatusOK)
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
		http.Error(w, "invalid CSRF token", http.StatusForbidden)
		return
	}
	submitted := submittedSettings(r)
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
	view.Saved = true
	s.renderSettings(w, r, view, http.StatusOK)
}

// renderSettings renders the settings page, logging a template failure rather
// than emitting a half-written response.
func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, view settingsPage, status int) {
	if err := s.render.RenderStatus(w, r, status, "settings", view); err != nil {
		s.logger.ErrorContext(r.Context(), "render settings page",
			"request_id", RequestID(r.Context()), "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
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
