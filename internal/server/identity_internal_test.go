package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"

	"github.com/jackc/pgx/v5/pgconn"
)

// fakeIdentityStore is the IdentityStore seam stand-in: it keeps an in-memory
// list, records writes, and can be made to fail, so the handlers can be tested
// without Postgres.
// fakeIdentityStore is the IdentityStore seam stand-in: it keeps an in-memory
// list, records writes, and can be made to fail, so the handlers can be tested
// without Postgres.
type fakeIdentityStore struct {
	rows      []store.Identity
	listErr   error
	saveErr   error
	deleteErr error

	saves   []store.Identity
	deletes []identityDelete
	nextID  int64
}

// identityDelete records one DeleteIdentity call's arguments.
type identityDelete struct {
	userID int64
	id     int64
}

func (f *fakeIdentityStore) ListIdentities(_ context.Context, userID int64) ([]store.Identity, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []store.Identity
	for _, id := range f.rows {
		if id.UserID == userID {
			out = append(out, id)
		}
	}
	return out, nil
}

func (f *fakeIdentityStore) SaveIdentity(_ context.Context, id store.Identity) (store.Identity, error) {
	f.saves = append(f.saves, id)
	if f.saveErr != nil {
		return store.Identity{}, f.saveErr
	}
	if id.ID == 0 {
		f.nextID++
		id.ID = f.nextID
		f.rows = append(f.rows, id)
		return id, nil
	}
	for i, row := range f.rows {
		if row.ID == id.ID && row.UserID == id.UserID {
			f.rows[i] = id
		}
	}
	return id, nil
}

func (f *fakeIdentityStore) DeleteIdentity(_ context.Context, userID, id int64) error {
	f.deletes = append(f.deletes, identityDelete{userID: userID, id: id})
	if f.deleteErr != nil {
		return f.deleteErr
	}
	kept := f.rows[:0]
	for _, row := range f.rows {
		if row.UserID == userID && row.ID == id {
			continue
		}
		kept = append(kept, row)
	}
	f.rows = kept
	return nil
}

// identityTestServer builds the real templates over the identity seam.
func identityTestServer(t *testing.T, ids IdentityStore) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if ids == nil {
		return New(logger, ren, nil)
	}
	return New(logger, ren, nil, WithIdentities(ids))
}

// TestIdentityOptionsAccountFirstAndDeduped pins the compose From list: the
// account address always leads, stored identities follow, and an identity that
// repeats the account address is not offered twice.
func TestIdentityOptionsAccountFirstAndDeduped(t *testing.T) {
	stored := []store.Identity{
		{ID: 1, Address: "alice@example.org", DisplayName: "Alice Again"},
		{ID: 2, Address: "alias@example.org", DisplayName: "Alice Alias"},
	}
	got := identityOptions("alice@example.org", stored, "ALIAS@example.org")

	if len(got) != 2 {
		t.Fatalf("options = %+v, want 2 (account + one alias)", got)
	}
	if got[0].Address != "alice@example.org" {
		t.Errorf("first option = %q, want the account address", got[0].Address)
	}
	if got[1].Address != "alias@example.org" {
		t.Errorf("second option = %q, want the alias", got[1].Address)
	}
	if got[1].Label != "Alice Alias <alias@example.org>" {
		t.Errorf("alias label = %q, want the display name and address", got[1].Label)
	}
	if !got[1].Selected {
		t.Errorf("alias option not marked selected: %+v", got[1])
	}
	if got[0].Selected {
		t.Errorf("account option marked selected: %+v", got[0])
	}
}

// TestIdentityOptionsSelectedByAddressIsCaseInsensitive keeps a differently
// cased stored address selectable.
func TestIdentityOptionsSelectedByAddressIsCaseInsensitive(t *testing.T) {
	stored := []store.Identity{{ID: 1, Address: "Alias@Example.org"}}
	got := identityOptions("alice@example.org", stored, "alias@example.org")
	if len(got) != 2 || !got[1].Selected {
		t.Fatalf("options = %+v, want the alias selected case-insensitively", got)
	}
}

// TestSelectedIdentity proves the compose From submission resolves against the
// user's identities, falling back to the account for an empty or unknown
// choice.
func TestSelectedIdentity(t *testing.T) {
	stored := []store.Identity{
		{ID: 1, Address: "alias@example.org", DisplayName: "Alias"},
		{ID: 2, Address: "second@example.org"},
	}
	tests := []struct {
		name   string
		chosen string
		want   string
	}{
		{"match", "alias@example.org", "alias@example.org"},
		{"case-insensitive match", "ALIAS@example.org", "alias@example.org"},
		{"second match", "second@example.org", "second@example.org"},
		{"unknown falls back", "attacker@example.net", "alice@example.org"},
		{"empty falls back", "", "alice@example.org"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := selectedIdentity("alice@example.org", stored, tc.chosen)
			if got.Address != tc.want {
				t.Errorf("selectedIdentity(%q) = %q, want %q", tc.chosen, got.Address, tc.want)
			}
		})
	}
}

// TestReceivedIdentityMatchesAlias proves reply/reply-all selection: the
// identity whose address the original was addressed to wins, whether it
// appeared on To or Cc, and an unrelated recipient falls back to the account.
func TestReceivedIdentityMatchesAlias(t *testing.T) {
	stored := []store.Identity{
		{ID: 1, Address: "alias@example.org", DisplayName: "Alias"},
		{ID: 2, Address: "second@example.org"},
	}
	tests := []struct {
		name     string
		received []string
		want     string
	}{
		{"alias on to", []string{"alias@example.org", "bob@example.com"}, "alias@example.org"},
		{"alias on cc", []string{"bob@example.com", "second@example.org"}, "second@example.org"},
		{"case-insensitive", []string{"ALIAS@example.org"}, "alias@example.org"},
		{"none matches", []string{"bob@example.com"}, "alice@example.org"},
		{"empty", nil, "alice@example.org"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := receivedIdentity("alice@example.org", stored, tc.received)
			if got.Address != tc.want {
				t.Errorf("receivedIdentity(%v) = %q, want %q", tc.received, got.Address, tc.want)
			}
		})
	}
}

// TestReceivedAddressesCollectsToAndCc pins that both address groups feed
// selection, dropping blanks.
func TestReceivedAddressesCollectsToAndCc(t *testing.T) {
	to := []*mail.Address{{Address: "alias@example.org"}, {Address: ""}, nil}
	cc := []*mail.Address{{Address: "cc@example.org"}}
	got := receivedAddresses(to, cc)
	want := []string{"alias@example.org", "cc@example.org"}
	if len(got) != len(want) {
		t.Fatalf("receivedAddresses = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("receivedAddresses[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// identitySavedForm is the happy-path identity submission.
func identitySavedForm(id string) url.Values {
	return url.Values{
		"csrf_token":   {"csrf-1"},
		"identity_id":  {id},
		"display_name": {"Alice Alias"},
		"address":      {"alias@example.org"},
		"reply_to":     {"replies@example.org"},
	}
}

// identitySettingsPost drives an identity handler with an authenticated context.
func identitySettingsPost(t *testing.T, s *Server, user *AuthUser, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, user))
	rec := httptest.NewRecorder()
	if strings.HasSuffix(path, "/delete") {
		s.handleIdentityDelete(rec, req)
	} else {
		s.handleIdentitySave(rec, req)
	}
	return rec
}

// TestIdentitySettingsSaveAddsIdentity proves a valid submission reaches the
// store scoped to the user and the page confirms it.
func TestIdentitySettingsSaveAddsIdentity(t *testing.T) {
	ids := &fakeIdentityStore{}
	s := identityTestServer(t, ids)

	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", identitySavedForm("0"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if len(ids.saves) != 1 {
		t.Fatalf("SaveIdentity calls = %d, want 1", len(ids.saves))
	}
	want := store.Identity{UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org", ReplyTo: "replies@example.org"}
	if ids.saves[0] != want {
		t.Errorf("saved = %+v, want %+v", ids.saves[0], want)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Identity saved.") || !strings.Contains(body, "alias@example.org") {
		t.Errorf("saved page missing confirmation or the new address:\n%s", body)
	}
}

// TestIdentitySettingsSaveValidates proves an invalid address is rejected
// before the store is touched and the user's typed values survive.
func TestIdentitySettingsSaveValidates(t *testing.T) {
	ids := &fakeIdentityStore{}
	s := identityTestServer(t, ids)

	form := identitySavedForm("0")
	form.Set("address", "not-an-address")
	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", form)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(ids.saves) != 0 {
		t.Errorf("SaveIdentity calls = %d, want 0 on invalid input", len(ids.saves))
	}
	body := rec.Body.String()
	if !strings.Contains(body, "not a valid email address") {
		t.Errorf("body missing the address error:\n%s", body)
	}
	if !strings.Contains(body, `value="not-an-address"`) {
		t.Errorf("rejected address was not echoed back:\n%s", body)
	}
}

// TestIdentitySettingsSaveRejectsLineBreaksInDisplayName proves a display name
// cannot smuggle a line break toward an iCalendar CN parameter.
func TestIdentitySettingsSaveRejectsLineBreaksInDisplayName(t *testing.T) {
	ids := &fakeIdentityStore{}
	s := identityTestServer(t, ids)

	form := identitySavedForm("0")
	form.Set("display_name", "Alice\r\nBcc: attacker@example.org")
	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", form)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(ids.saves) != 0 {
		t.Errorf("SaveIdentity calls = %d, want 0 on a line break", len(ids.saves))
	}
	if body := rec.Body.String(); !strings.Contains(body, "cannot contain line breaks") {
		t.Errorf("body missing the display-name error:\n%s", body)
	}
}

// TestIdentitySettingsSaveRejectsBadCSRF proves the identity form cannot be
// replayed without the session token.
func TestIdentitySettingsSaveRejectsBadCSRF(t *testing.T) {
	ids := &fakeIdentityStore{}
	s := identityTestServer(t, ids)

	form := identitySavedForm("0")
	form.Set("csrf_token", "wrong")
	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", form)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if len(ids.saves) != 0 {
		t.Errorf("SaveIdentity calls = %d, want 0", len(ids.saves))
	}
}

// TestIdentitySettingsDelete proves the delete form removes the identified row
// scoped to the user.
func TestIdentitySettingsDelete(t *testing.T) {
	ids := &fakeIdentityStore{nextID: 1, rows: []store.Identity{{ID: 1, UserID: 4, Address: "alias@example.org"}}}
	s := identityTestServer(t, ids)

	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities/delete", url.Values{
		"csrf_token":  {"csrf-1"},
		"identity_id": {"1"},
	})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(ids.deletes) != 1 || ids.deletes[0] != (identityDelete{userID: 4, id: 1}) {
		t.Fatalf("deletes = %+v, want one scoped to user 4 row 1", ids.deletes)
	}
	if body := rec.Body.String(); strings.Contains(body, "alias@example.org") {
		t.Errorf("deleted identity still rendered:\n%s", body)
	}
}

// TestIdentitySettingsDeleteRejectsMissingID proves a delete whose identity_id
// is absent or unparseable is rejected before the store is touched, rather than
// deleting nothing and reporting success.
func TestIdentitySettingsDeleteRejectsMissingID(t *testing.T) {
	for _, id := range []string{"", "0", "garbled"} {
		t.Run("id="+id, func(t *testing.T) {
			ids := &fakeIdentityStore{nextID: 1, rows: []store.Identity{{ID: 1, UserID: 4, Address: "alias@example.org"}}}
			s := identityTestServer(t, ids)

			rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities/delete", url.Values{
				"csrf_token":  {"csrf-1"},
				"identity_id": {id},
			})

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if len(ids.deletes) != 0 {
				t.Errorf("DeleteIdentity calls = %+v, want none for a missing id", ids.deletes)
			}
			if body := rec.Body.String(); strings.Contains(body, "Identity saved.") {
				t.Errorf("missing id reported success:\n%s", body)
			}
		})
	}
}

// TestIdentitySettingsSaveReportsDuplicateAddress proves a Postgres unique
// violation (SQLSTATE 23505) on save is reported as a duplicate identity, not a
// generic failure.
func TestIdentitySettingsSaveReportsDuplicateAddress(t *testing.T) {
	ids := &fakeIdentityStore{saveErr: &pgconn.PgError{Code: "23505", Message: "duplicate key value"}}
	s := identityTestServer(t, ids)

	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", identitySavedForm("0"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "You already have an identity for that address.") {
		t.Errorf("body missing the duplicate-address message:\n%s", body)
	}
	if strings.Contains(body, "Your identity could not be saved.") {
		t.Errorf("duplicate address fell through to the generic error:\n%s", body)
	}
}

// TestIdentitySettingsUnavailableWithoutStore proves the page still renders and
// an identity edit reports that persistence is unwired.
func TestIdentitySettingsUnavailableWithoutStore(t *testing.T) {
	s := identityTestServer(t, nil)
	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", identitySavedForm("0"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Saving identities is unavailable.") {
		t.Errorf("body missing unavailable notice:\n%s", body)
	}
}

// TestSettingsGetRendersIdentityRows proves the settings page lists the user's
// stored identities for editing.
func TestSettingsGetRendersIdentityRows(t *testing.T) {
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 7, UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org", ReplyTo: "replies@example.org",
	}}}
	s := identityTestServer(t, ids)

	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	s.handleSettings(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`name="identity_id" value="7"`,
		`name="display_name" value="Alice Alias"`,
		`name="address" type="email" value="alias@example.org"`,
		`name="reply_to" type="email" value="replies@example.org"`,
		"Add identity",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page missing %q:\n%s", want, body)
		}
	}
}

// TestIdentityDeleteConfirmNamesTheIdentity proves the identity delete
// confirmation fragment names the send-as identity that would go, submits to
// the unchanged POST route, and links back to the settings page.
func TestIdentityDeleteConfirmNamesTheIdentity(t *testing.T) {
	ids := &fakeIdentityStore{nextID: 2, rows: []store.Identity{
		{ID: 1, UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org"},
	}}
	s := identityTestServer(t, ids)

	req := httptest.NewRequest(http.MethodGet, "/settings/identities/delete/confirm?identity_id=1", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	s.handleIdentityDeleteConfirm(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(ids.deletes) != 0 {
		t.Fatalf("delete confirmation deleted %+v, want nothing deleted yet", ids.deletes)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"data-focus-after-swap",
		"Delete this identity?",
		"Alice Alias",
		"alias@example.org",
		`action="/settings/identities/delete"`,
		`hx-post="/settings/identities/delete"`,
		`name="identity_id" value="1"`,
		`href="/settings"`,
		`name="csrf_token"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("delete confirmation missing %q:\n%s", want, body)
		}
	}
}

// TestIdentityDeleteConfirmReportsAnUnknownID proves a confirmation for an
// identity the store does not list renders the settings page with an error
// rather than a delete button for nothing.
func TestIdentityDeleteConfirmReportsAnUnknownID(t *testing.T) {
	ids := &fakeIdentityStore{nextID: 2}
	s := identityTestServer(t, ids)

	req := httptest.NewRequest(http.MethodGet, "/settings/identities/delete/confirm?identity_id=9", nil)
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, settingsUser()))
	rec := httptest.NewRecorder()
	s.handleIdentityDeleteConfirm(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "That identity could not be found.") {
		t.Errorf("unknown identity did not surface an error:\n%s", body)
	}
	if strings.Contains(body, "Delete this identity?") {
		t.Errorf("unknown identity still rendered a confirmation:\n%s", body)
	}
}

// TestIdentitySectionsAreFieldsets proves each identity form is a fieldset
// panel whose legend names the address it sends as, keeps its hidden id, its
// delete confirmation link and a secondary Save.
func TestIdentitySectionsAreFieldsets(t *testing.T) {
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 7, UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org",
	}}}
	s := identityTestServer(t, ids)
	body := settingsGetBody(t, s, settingsUser())

	row := settingsMarkupBetween(t, body, `<fieldset class="settings-identity">`, "</fieldset>")
	for _, want := range []string{
		"<legend>alias@example.org</legend>",
		`<form class="identity-form" method="post" action="/settings/identities"`,
		`hx-post="/settings/identities"`,
		`hx-target="closest .settings"`,
		`hx-swap="outerHTML"`,
		`<input type="hidden" name="identity_id" value="7">`,
		`<label for="identity-7-display-name">Display name</label>`,
		`<input id="identity-7-display-name" name="display_name"`,
		`href="/settings/identities/delete/confirm?identity_id=7"`,
		">Save identity</button>",
	} {
		if !strings.Contains(row, want) {
			t.Errorf("identity fieldset missing %q:\n%s", want, row)
		}
	}
	if strings.Contains(row, "btn-primary") {
		t.Errorf("identity Save is a primary action; only the preferences Save is:\n%s", row)
	}

	newIdentity := settingsMarkupBetween(t, body, "<legend>Add a send-as identity</legend>", "</fieldset>")
	for _, want := range []string{
		`<form class="identity-form identity-new" method="post" action="/settings/identities"`,
		`<input type="hidden" name="identity_id" value="0">`,
		`id="identity-new-address"`,
		">Add identity</button>",
	} {
		if !strings.Contains(newIdentity, want) {
			t.Errorf("add-identity fieldset missing %q:\n%s", want, newIdentity)
		}
	}
}

// TestIdentityFieldsetNamesAnAddresslessIdentity proves the legend falls back to
// a generic name while the identity has no address, instead of rendering an
// empty one.
func TestIdentityFieldsetNamesAnAddresslessIdentity(t *testing.T) {
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	rec := httptest.NewRecorder()
	page := settingsPage{Identities: []identityRow{{ID: 9, DisplayName: "Draft alias"}}}
	if err := ren.Render(rec, httptest.NewRequest(http.MethodGet, "/settings", nil), "settings", page); err != nil {
		t.Fatalf("render settings: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<legend>Send-as identity</legend>") {
		t.Errorf("addressless identity has no fallback legend:\n%s", body)
	}
	if strings.Contains(body, "<legend></legend>") {
		t.Errorf("addressless identity rendered an empty legend:\n%s", body)
	}
}

// TestIdentityFieldsetKeepsErrorAssociation proves a rejected identity input
// still names the error node describing it with aria-describedby, and the
// delete link still reaches the confirmation fragment, inside the fieldset.
func TestIdentityFieldsetKeepsErrorAssociation(t *testing.T) {
	ids := &fakeIdentityStore{nextID: 1, rows: []store.Identity{
		{ID: 1, UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org"},
	}}
	s := identityTestServer(t, ids)
	form := identitySavedForm("1")
	form.Set("address", "not-an-address")
	rec := identitySettingsPost(t, s, settingsUser(), "/settings/identities", form)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	row := settingsMarkupBetween(t, body, `<fieldset class="settings-identity">`, "</fieldset>")
	for _, want := range []string{
		`aria-invalid="true" aria-describedby="identity-1-error"`,
		`id="identity-1-error"`,
		`role="alert"`,
		`<label for="identity-1-address">From address</label>`,
		`href="/settings/identities/delete/confirm?identity_id=1"`,
	} {
		if !strings.Contains(row, want) {
			t.Errorf("rejected identity fieldset missing %q:\n%s", want, row)
		}
	}
}

// TestSettingsSaveButtonsNameTheirSectionInOrder proves each section's Save
// says what it saves, and the preferences Save leads the identity ones down the
// page.
func TestSettingsSaveButtonsNameTheirSectionInOrder(t *testing.T) {
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 7, UserID: 4, DisplayName: "Alice Alias", Address: "alias@example.org",
	}}}
	s := identityTestServer(t, ids)
	body := settingsGetBody(t, s, settingsUser())

	previous := -1
	for _, label := range []string{"Save preferences", "Save identity", "Add identity"} {
		at := strings.Index(body, ">"+label+"</button>")
		if at < 0 {
			t.Fatalf("settings page has no %q button:\n%s", label, body)
		}
		if at < previous {
			t.Errorf("%q is out of document order", label)
		}
		previous = at
	}
}
