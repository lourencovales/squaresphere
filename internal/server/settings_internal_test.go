package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/store"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fakeSettingsStore is the SettingsStore seam stand-in: it records saves and
// serves a canned row, so the handlers can be tested without Postgres.
type fakeSettingsStore struct {
	get    store.UserSettings
	getErr error

	saved      store.UserSettings
	savedCalls int
	saveErr    error
}

func (f *fakeSettingsStore) GetUserSettings(_ context.Context, userID int64) (store.UserSettings, error) {
	if f.getErr != nil {
		return store.UserSettings{}, f.getErr
	}
	if f.get.UserID == 0 {
		return store.DefaultUserSettings(userID), nil
	}
	return f.get, nil
}

func (f *fakeSettingsStore) SaveUserSettings(_ context.Context, st store.UserSettings) error {
	f.savedCalls++
	f.saved = st
	return f.saveErr
}

// settingsTestServer builds the real templates over the settings seam.
func settingsTestServer(t *testing.T, st SettingsStore) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if st == nil {
		return New(logger, ren, nil)
	}
	return New(logger, ren, nil, WithSettings(st))
}

// settingsUser is an authenticated user with a fixed CSRF token.
func settingsUser() *AuthUser {
	return &AuthUser{ID: 4, Username: "alice@example.org", CSRFToken: "csrf-1"}
}

// settingsPost drives handleSettingsPost with an authenticated context.
func settingsPost(t *testing.T, s *Server, user *AuthUser, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	s.handleSettingsPost(rec, req)
	return rec
}

// validSettingsForm is the happy-path submission.
func validSettingsForm() url.Values {
	return url.Values{
		"csrf_token":      {"csrf-1"},
		"page_size":       {"20"},
		"body_preference": {"html"},
		"remote_policy":   {"allow"},
		"timezone":        {"Europe/Lisbon"},
		"list_density":    {"comfortable"},
		"dark_mail":       {"on"},
	}
}

// TestSettingsRoundTrip proves a valid submission reaches the store intact and
// the re-rendered page confirms the save.
func TestSettingsRoundTrip(t *testing.T) {
	st := &fakeSettingsStore{}
	s := settingsTestServer(t, st)

	rec := settingsPost(t, s, settingsUser(), validSettingsForm())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if st.savedCalls != 1 {
		t.Fatalf("SaveUserSettings calls = %d, want 1", st.savedCalls)
	}
	want := store.UserSettings{
		UserID:         4,
		PageSize:       20,
		BodyPreference: "html",
		RemotePolicy:   "allow",
		Timezone:       "Europe/Lisbon",
		ListDensity:    store.ListDensityComfortable,
		DarkMail:       true,
	}
	if st.saved != want {
		t.Errorf("saved = %+v, want %+v", st.saved, want)
	}
	body := rec.Body.String()
	for _, wantHTML := range []string{"Settings saved.", `value="20"`, `value="Europe/Lisbon"`, `value="comfortable" selected`, `value="on" selected`} {
		if !strings.Contains(body, wantHTML) {
			t.Errorf("saved page missing %q:\n%s", wantHTML, body)
		}
	}
}

// TestSettingsRejectsInvalidInput pins that each field is validated before the
// store is touched, and that the submitted values are echoed back.
func TestSettingsRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name  string
		field string
		value string
		want  string
	}{
		{"page size too low", "page_size", "0", "Page size must be"},
		{"page size too high", "page_size", "9999", "Page size must be"},
		{"body preference", "body_preference", "rtf", "Message body preference"},
		{"remote policy", "remote_policy", "sometimes", "Remote image policy"},
		{"timezone", "timezone", "Mars/Olympus", "not a known IANA location"},
		{"list density", "list_density", "cosy", "List density must be"},
		{"empty list density", "list_density", "", "List density must be"},
		{"theme", "theme", "sepia", "Theme is not recognized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSettingsStore{}
			s := settingsTestServer(t, st)
			form := validSettingsForm()
			form.Set(tc.field, tc.value)

			rec := settingsPost(t, s, settingsUser(), form)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if st.savedCalls != 0 {
				t.Errorf("SaveUserSettings calls = %d, want 0 on invalid input", st.savedCalls)
			}
			if body := rec.Body.String(); !strings.Contains(body, tc.want) {
				t.Errorf("body missing %q:\n%s", tc.want, body)
			}
		})
	}
}

// TestSettingsRejectsBadCSRF proves the form cannot be replayed without the
// session token.
func TestSettingsRejectsBadCSRF(t *testing.T) {
	st := &fakeSettingsStore{}
	s := settingsTestServer(t, st)
	form := validSettingsForm()
	form.Set("csrf_token", "wrong")

	rec := settingsPost(t, s, settingsUser(), form)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if st.savedCalls != 0 {
		t.Errorf("SaveUserSettings calls = %d, want 0", st.savedCalls)
	}
}

// TestSettingsUnavailableWithoutStore proves the page still renders and a save
// reports that persistence is unwired instead of panicking.
func TestSettingsUnavailableWithoutStore(t *testing.T) {
	s := settingsTestServer(t, nil)
	rec := settingsPost(t, s, settingsUser(), validSettingsForm())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Saving settings is unavailable.") {
		t.Errorf("body missing unavailable notice:\n%s", body)
	}
}

// TestSettingsGetRendersStoredValues proves the form is populated from the
// user's effective preferences.
func TestSettingsGetRendersStoredValues(t *testing.T) {
	s := settingsTestServer(t, &fakeSettingsStore{})
	user := settingsUser()
	user.PageSize = 5
	user.BodyPreference = "html"
	user.RemotePolicy = "ask"
	user.ListDensity = store.ListDensityCompact
	lisbon, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	user.Location = lisbon

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	s.handleSettings(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`value="5"`,
		`value="html" selected`,
		`value="ask" selected`,
		`value="Europe/Lisbon"`,
		`value="compact" selected`,
		`name="csrf_token" value="csrf-1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings form missing %q:\n%s", want, body)
		}
	}
}

// TestApplyUserSettingsPopulatesAuthUser pins that the stored preferences are
// copied onto the request's AuthUser, which is how they reach the handlers.
func TestApplyUserSettingsPopulatesAuthUser(t *testing.T) {
	st := &fakeSettingsStore{get: store.UserSettings{
		UserID:         4,
		PageSize:       7,
		BodyPreference: "html",
		RemotePolicy:   "never",
		Timezone:       "Europe/Lisbon",
		ListDensity:    store.ListDensityCompact,
	}}
	s := settingsTestServer(t, st)

	user := settingsUser()
	s.applyUserSettings(t.Context(), user)

	if user.PageSize != 7 {
		t.Errorf("PageSize = %d, want 7", user.PageSize)
	}
	if user.BodyPreference != "html" {
		t.Errorf("BodyPreference = %q, want html", user.BodyPreference)
	}
	if string(user.RemotePolicy) != "never" {
		t.Errorf("RemotePolicy = %q, want never", user.RemotePolicy)
	}
	if user.Location == nil || user.Location.String() != "Europe/Lisbon" {
		t.Errorf("Location = %v, want Europe/Lisbon", user.Location)
	}
	if user.ListDensity != store.ListDensityCompact {
		t.Errorf("ListDensity = %q, want %q", user.ListDensity, store.ListDensityCompact)
	}
}

// TestApplyUserSettingsDefaultsTheDensity proves a stored density the list cannot
// render — an empty column from before the migration, or a hand-edited row —
// reads as auto rather than leaving the list with no shape.
func TestApplyUserSettingsDefaultsTheDensity(t *testing.T) {
	for _, stored := range []string{"", "cosy", "COMFORTABLE"} {
		t.Run("stored "+stored, func(t *testing.T) {
			st := &fakeSettingsStore{get: store.UserSettings{UserID: 4, PageSize: 5, ListDensity: stored}}
			s := settingsTestServer(t, st)

			user := settingsUser()
			s.applyUserSettings(t.Context(), user)

			if user.ListDensity != store.ListDensityAuto {
				t.Errorf("ListDensity = %q, want %q for stored %q", user.ListDensity, store.ListDensityAuto, stored)
			}
		})
	}
}

// TestApplyUserSettingsKeepsDefaultsOnError proves a settings outage degrades to
// the built-in defaults rather than failing the request.
func TestApplyUserSettingsKeepsDefaultsOnError(t *testing.T) {
	st := &fakeSettingsStore{getErr: io.ErrUnexpectedEOF}
	s := settingsTestServer(t, st)

	user := settingsUser()
	s.applyUserSettings(t.Context(), user)

	if user.PageSize != 0 || user.BodyPreference != "" || user.Location != nil {
		t.Errorf("defaults were not kept: %+v", user)
	}
}

// TestMessagePageHonorsUserPageSize proves the stored page size drives the list
// query and the page boundary.
func TestMessagePageHonorsUserPageSize(t *testing.T) {
	rows := []MailMessage{
		{UID: 1, Subject: "one"},
		{UID: 2, Subject: "two"},
		{UID: 3, Subject: "three"},
	}
	fake := &fakeMessageStore{rows: rows}
	s := messageTestServer(t, fake)

	user := settingsUser()
	user.PageSize = 2
	page := s.messagePage(t.Context(), user, "INBOX", 1, listFilter{})

	if fake.lastQuery().PageSize != 2 {
		t.Errorf("store PageSize = %d, want 2", fake.lastQuery().PageSize)
	}
	if len(page.Messages) != 2 {
		t.Fatalf("messages = %d, want 2", len(page.Messages))
	}
	if !page.HasNext {
		t.Error("HasNext = false, want true (a third row exists)")
	}
}

// TestMessageRowsUseUserTimezone proves the stored timezone localizes rendered
// dates: the relative label only reaches a calendar day, so the day it prints is
// the user's, not UTC's.
func TestMessageRowsUseUserTimezone(t *testing.T) {
	date := time.Date(2026, 7, 2, 23, 30, 0, 0, time.UTC)
	fake := &fakeMessageStore{rows: []MailMessage{{UID: 1, Date: date}}}
	s := messageTestServer(t, fake)

	lisbon, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	user := settingsUser()
	user.Location = lisbon
	page := s.messagePage(t.Context(), user, "INBOX", 1, listFilter{})

	if len(page.Messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(page.Messages))
	}
	// 23:30 UTC on 2 July is 00:30 on 3 July in Lisbon (WEST, +01:00). The
	// reference instant is a year later so the label is a calendar day, which is
	// the only bucket the timezone can change.
	want := date.In(lisbon).Format("Jan 2, 2006")
	if got := page.Messages[0].AgeLabel(date.AddDate(1, 0, 0)); got != want {
		t.Errorf("AgeLabel = %q, want %q", got, want)
	}
}

// settingsGetBody renders the settings page for user and returns the markup.
func settingsGetBody(t *testing.T, s *Server, user *AuthUser) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	s.handleSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// settingsMarkupFrom returns the markup after marker, failing when it is absent.
func settingsMarkupFrom(t *testing.T, body, marker string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, marker)
	if !ok {
		t.Fatalf("settings page missing %q:\n%s", marker, body)
	}
	return after
}

// settingsMarkupBetween returns the markup between start and the next end
// marker, failing when either is absent.
func settingsMarkupBetween(t *testing.T, body, start, end string) string {
	t.Helper()
	section, _, ok := strings.Cut(settingsMarkupFrom(t, body, start), end)
	if !ok {
		t.Fatalf("settings page missing %q after %q:\n%s", end, start, body)
	}
	return section
}

// TestSettingsPreferencesAreOneFieldset proves the preference rows are one
// fieldset panel with a legend, that its Save names the preferences it saves,
// and that it is the page's only primary action.
func TestSettingsPreferencesAreOneFieldset(t *testing.T) {
	s := settingsTestServer(t, &fakeSettingsStore{})
	body := settingsGetBody(t, s, settingsUser())

	preferences := settingsMarkupBetween(t, body, `<form class="settings-form"`, "</form>")
	for _, want := range []string{
		`<fieldset class="panel">`,
		"<legend>Preferences</legend>",
		`<label for="settings-page-size">Messages per page</label>`,
		`<label for="settings-density">List density</label>`,
		`<select id="settings-density" name="list_density">`,
		`<datalist id="settings-timezones">`,
		`hx-post="/settings"`,
		`hx-target="closest .settings"`,
		`hx-swap="outerHTML"`,
		`class="settings-save btn-primary"`,
		">Save preferences</button>",
	} {
		if !strings.Contains(preferences, want) {
			t.Errorf("preferences section missing %q:\n%s", want, preferences)
		}
	}
	if got := strings.Count(body, "btn-primary"); got != 1 {
		t.Errorf("primary buttons = %d, want 1 (the preferences Save):\n%s", got, body)
	}
}

// TestSettingsSectionsPostOnlyTheirOwnFields proves a section's Save submits
// that section alone: preferences carries no identity input, and the identity
// section carries no preference.
func TestSettingsSectionsPostOnlyTheirOwnFields(t *testing.T) {
	ids := &fakeIdentityStore{rows: []store.Identity{{ID: 7, UserID: 4, Address: "alias@example.org"}}}
	s := identityTestServer(t, ids)
	body := settingsGetBody(t, s, settingsUser())

	preferences := settingsMarkupBetween(t, body, `<form class="settings-form"`, "</form>")
	for _, unwanted := range []string{`name="identity_id"`, "/settings/identities"} {
		if strings.Contains(preferences, unwanted) {
			t.Errorf("preferences form carries %q, so saving preferences would post identities:\n%s", unwanted, preferences)
		}
	}

	identities := settingsMarkupFrom(t, body, `<section class="settings-identities"`)
	for _, unwanted := range []string{`name="page_size"`, `name="body_preference"`, `name="remote_policy"`, `name="timezone"`, `name="list_density"`} {
		if strings.Contains(identities, unwanted) {
			t.Errorf("identity section carries %q, so saving an identity would post preferences:\n%s", unwanted, identities)
		}
	}
	for _, want := range []string{
		`<form class="identity-form" method="post" action="/settings/identities"`,
		`hx-post="/settings/identities"`,
		`hx-target="closest .settings"`,
		`hx-swap="outerHTML"`,
	} {
		if !strings.Contains(identities, want) {
			t.Errorf("identity section missing %q:\n%s", want, identities)
		}
	}
}

// TestSettingsDarkMailRoundTrips pins the dark-mail preference (ticket 18): the
// select posts two explicit values, the setting is stored as a bool, and turning
// it off is stored as off rather than as an absent column — a reader who has
// switched the transform off must not have it come back on the next save.
func TestSettingsDarkMailRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		name string
		form string // the dark_mail value; "" leaves the field out entirely
		want bool
	}{
		{name: "on", form: "on", want: true},
		{name: "off", form: "off", want: false},
		{name: "absent reads as off", form: "", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSettingsStore{}
			s := settingsTestServer(t, st)
			form := validSettingsForm()
			if tc.form == "" {
				form.Del("dark_mail")
			} else {
				form.Set("dark_mail", tc.form)
			}

			settingsPost(t, s, settingsUser(), form)

			if st.savedCalls != 1 {
				t.Fatalf("SaveUserSettings calls = %d, want 1", st.savedCalls)
			}
			if st.saved.DarkMail != tc.want {
				t.Errorf("saved DarkMail = %t, want %t", st.saved.DarkMail, tc.want)
			}
		})
	}
}

// TestSettingsViewShowsTheStoredDarkMail proves the form renders the stored
// preference rather than a fixed default: a reader whose setting is off must see
// the option that says so selected, or the next save silently turns it back on.
func TestSettingsViewShowsTheStoredDarkMail(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stored    bool
		wantLabel string
	}{
		{name: "on", stored: true, wantLabel: `value="on" selected`},
		{name: "off", stored: false, wantLabel: `value="off" selected`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSettingsStore{get: store.UserSettings{UserID: 4, PageSize: 20, BodyPreference: "plain", DarkMail: tc.stored}}
			s := settingsTestServer(t, st)

			user := settingsUser()
			s.applyUserSettings(t.Context(), user)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/settings", nil)
			req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
			s.handleSettings(rec, req)

			body := rec.Body.String()
			if !strings.Contains(body, tc.wantLabel) {
				t.Errorf("the dark-mail select does not show %q:\n%s", tc.wantLabel, body)
			}
		})
	}
}

// TestApplyUserSettingsLoadsDarkMail pins the seam between the stored row and the
// request's user: the message view reads the setting off AuthUser, so a value
// that never reaches it would silently leave the transform on for everyone.
func TestApplyUserSettingsLoadsDarkMail(t *testing.T) {
	st := &fakeSettingsStore{get: store.UserSettings{UserID: 4, PageSize: 20, DarkMail: false}}
	s := settingsTestServer(t, st)

	user := settingsUser()
	s.applyUserSettings(t.Context(), user)

	if user.DarkMail {
		t.Errorf("AuthUser.DarkMail = true, want the stored false")
	}
}

// TestSettingsThemeRoundTrips pins the theme preference end to end: the form's
// choice is stored, the re-rendered page carries it on the document root (the
// mechanism ADR-0032 names), and the unset choice renders no attribute at all,
// so a follow-the-OS account is byte-identical to one that never had a theme.
func TestSettingsThemeRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		name    string
		form    string // the theme value; "" leaves the field out entirely
		want    string // the stored value
		rootTag string // what the response's <html> must carry
	}{
		{name: "dark", form: "dark", want: store.ThemeDark, rootTag: `<html lang="en" data-theme="dark">`},
		{name: "light", form: "light", want: store.ThemeLight, rootTag: `<html lang="en" data-theme="light">`},
		{name: "follow the OS", form: "", want: store.ThemeFollowOS, rootTag: `<html lang="en">`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSettingsStore{}
			s := settingsTestServer(t, st)
			form := validSettingsForm()
			if tc.form == "" {
				form.Del("theme")
			} else {
				form.Set("theme", tc.form)
			}

			rec := settingsPost(t, s, settingsUser(), form)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if st.savedCalls != 1 {
				t.Fatalf("SaveUserSettings calls = %d, want 1", st.savedCalls)
			}
			if st.saved.Theme != tc.want {
				t.Errorf("saved Theme = %q, want %q", st.saved.Theme, tc.want)
			}
			// The re-rendered page is the whole document, so the root the layout
			// drew is the response's own <html>.
			if body := rec.Body.String(); !strings.Contains(body, tc.rootTag) {
				t.Errorf("response root missing %q:\n%.200s", tc.rootTag, body)
			}
		})
	}
}

// TestSettingsHtmxSaveRendersNoDocumentRoot pins the limit ADR-0032 records:
// the settings form saves through an htmx swap, and a swap is answered with the
// fragment alone — the <html data-theme> root exists only when the layout wraps
// a page. The saved choice therefore applies on the next full-document response
// (a reload or plain navigation), not the moment the swap's saved notice
// renders; retinting the root from a swap needs client script, which the ADR
// declines. This test keeps the limit stated rather than rediscovered.
func TestSettingsHtmxSaveRendersNoDocumentRoot(t *testing.T) {
	st := &fakeSettingsStore{}
	s := settingsTestServer(t, st)

	form := validSettingsForm()
	form.Set("theme", "dark")
	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	s.handleSettingsPost(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "<html") {
		t.Errorf("the htmx swap rendered a document root, which would retint mid-page:\n%.200s", body)
	}
}

// TestSettingsRejectedSubmissionKeepsTheTheme pins the echo contract for the
// theme select: a submission rejected for another field re-renders the form
// with what the user chose still selected, or a dark-mode user fixing a typo in
// their page size would silently save follow-the-OS on the next submit.
func TestSettingsRejectedSubmissionKeepsTheTheme(t *testing.T) {
	st := &fakeSettingsStore{}
	s := settingsTestServer(t, st)
	form := validSettingsForm()
	form.Set("theme", "dark")
	form.Set("page_size", "0")

	rec := settingsPost(t, s, settingsUser(), form)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if st.savedCalls != 0 {
		t.Fatalf("SaveUserSettings calls = %d, want 0 on invalid input", st.savedCalls)
	}
	if body := rec.Body.String(); !strings.Contains(body, `value="dark" selected`) {
		t.Errorf("the rejected submission reset the theme select:\n%.300s", body)
	}
}

// TestSettingsViewShowsTheStoredTheme proves the form renders the stored theme
// rather than a fixed default, the way the dark-mail select is pinned.
func TestSettingsViewShowsTheStoredTheme(t *testing.T) {
	for _, tc := range []struct {
		name      string
		stored    string
		wantLabel string
	}{
		{name: "dark", stored: store.ThemeDark, wantLabel: `value="dark" selected`},
		{name: "light", stored: store.ThemeLight, wantLabel: `value="light" selected`},
		{name: "follow the OS", stored: store.ThemeFollowOS, wantLabel: `value="" selected`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &fakeSettingsStore{get: store.UserSettings{UserID: 4, PageSize: 20, BodyPreference: "plain", Theme: tc.stored}}
			s := settingsTestServer(t, st)

			user := settingsUser()
			s.applyUserSettings(t.Context(), user)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/settings", nil)
			req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
			s.handleSettings(rec, req)

			body := rec.Body.String()
			if !strings.Contains(body, tc.wantLabel) {
				t.Errorf("the theme select does not show %q:\n%s", tc.wantLabel, body)
			}
			// A page GET renders the whole document, so the root carries the
			// stored choice too — and nothing when the choice is follow-the-OS.
			if tc.stored == "" {
				if strings.Contains(body, "data-theme") {
					t.Errorf("a follow-the-OS account renders a data-theme attribute:\n%.200s", body)
				}
			} else if want := `data-theme="` + tc.stored + `"`; !strings.Contains(body, want) {
				t.Errorf("the document root missing %q:\n%.200s", want, body)
			}
		})
	}
}
