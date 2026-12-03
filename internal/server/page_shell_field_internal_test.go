package server

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// formSurfaceRow is one rendered form field row: the markup the page renders,
// the controls whose row it is, and which of them take the primitive's one
// variant. The markers are the control attributes, so an assertion names a row
// by the field it holds rather than by where it sits in the file.
type formSurfaceRow struct {
	name string
	body string
	rows []string
	wide []string
}

// formSurfaceRows renders one page per form surface and names the field rows it
// carries. A surface appears here only once its page renders the row, so the
// seam is proved on the markup a browser receives.
func formSurfaceRows(t *testing.T) []formSurfaceRow {
	t.Helper()

	login := httptest.NewRecorder()
	errorTestServer(t).Handler().ServeHTTP(login, httptest.NewRequest(http.MethodGet, "/login", nil))
	if login.Code != http.StatusOK {
		t.Fatalf("GET /login status = %d, want 200", login.Code)
	}

	identities := &fakeIdentityStore{rows: nil}
	settings := identityTestServer(t, identities)
	contacts := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	filters := filtersTestServer(t, testFilterStore())
	calendar := calendarViewServer(t, "")

	return []formSurfaceRow{
		{
			name: "login",
			body: login.Body.String(),
			rows: []string{`for="username"`, `for="password"`},
		},
		{
			name: "compose",
			body: composeFragment(t),
			// Compose states no wide row: every field takes the form's one measure
			// (design triage 2026-12-02, decision 6), so the variant this list used
			// to carry on the subject, message and attachment rows is gone.
			rows: []string{`id="compose-to"`, `id="compose-cc"`, `id="compose-bcc"`, `id="compose-subject"`, `id="compose-body"`, `id="compose-attachments"`},
		},
		{
			name: "settings",
			body: getContacts(t, settings, settingsUser(), "/settings", settings.handleSettings).Body.String(),
			rows: []string{`for="settings-page-size"`, `for="settings-body"`, `for="identity-new-display-name"`, `for="identity-new-address"`},
		},
		{
			name: "contacts",
			body: getContacts(t, contacts, contactsUser(), "/contacts", contacts.handleContacts).Body.String(),
			rows: []string{`for="contact-name"`, `for="contact-emails"`, `for="contact-org"`},
		},
		{
			name: "filters",
			body: filtersRequest(t, filters, http.MethodGet, "/filters", nil, filters.handleFilters).Body.String(),
			rows: []string{`for="filters-name"`},
		},
		{
			name: "calendar",
			body: calendarRequest(t, http.MethodGet, "/calendar/new?date=2026-03-15&view=month", nil, calendarUser(), calendar.handleCalendarNew).Body.String(),
			rows: []string{`for="event-title"`, `for="event-from"`, `for="event-notes"`},
			wide: []string{`for="event-notes"`},
		},
		{
			name: "search",
			body: renderSearch(t, searchTestServer(t, &fakeSearchStore{}), "/mail/search"),
			rows: []string{`for="search-subject"`, `for="search-from"`, `for="search-before"`},
		},
	}
}

// TestEveryFormSurfaceRendersTheSharedFieldRow proves each surface's field rows
// carry the primitive's class — and the one variant where the control takes the
// panel — so the row the stylesheet declares is the row the page uses. The
// marker's own row is read, not the page: a label that drifted onto a grid row
// of its own would fail here instead of passing on the class appearing anywhere.
func TestEveryFormSurfaceRendersTheSharedFieldRow(t *testing.T) {
	for _, surface := range formSurfaceRows(t) {
		for _, marker := range surface.rows {
			tag := fieldRowTag(t, surface.body, marker)
			tokens := classTokens(tag)
			if !slices.Contains(tokens, "field") {
				t.Errorf("%s: the row holding %s is not a .field row: %s", surface.name, marker, tag)
			}
			wantWide := slices.Contains(surface.wide, marker)
			if got := slices.Contains(tokens, "field--wide"); got != wantWide {
				t.Errorf("%s: the row holding %s has field--wide=%t, want %t: %s", surface.name, marker, got, wantWide, tag)
			}
			for _, token := range tokens {
				if token != "field" && token != "field--wide" {
					t.Errorf("%s: the row holding %s carries a second field-layout class .%s: %s", surface.name, marker, token, tag)
				}
			}
		}
	}
}

// TestNoFormSurfaceRendersARetiredFieldClass proves the seven per-surface field
// classes are gone from every rendered page. The comparison is by whole class
// token, so `settings-field-error` — a different node, kept, and asserted below
// — is not reported as a `.settings-field` hit.
func TestNoFormSurfaceRendersARetiredFieldClass(t *testing.T) {
	retired := map[string]bool{
		"login-field": true, "settings-field": true, "contact-field": true,
		"filters-field": true, "compose-field": true, "calendar-field": true,
		"search-field": true,
	}

	for _, surface := range formSurfaceRows(t) {
		for _, token := range renderedClassTokens(surface.body) {
			if retired[token] {
				t.Errorf("%s still renders the retired .%s class", surface.name, token)
			}
		}
	}

	// The error-message node that shares a prefix with one retired name is kept,
	// not renamed: the gate's exception is only sound if the node still exists.
	partial, err := fs.ReadFile(webmail.Templates(), "partials/settings.html")
	if err != nil {
		t.Fatalf("read partials/settings.html: %v", err)
	}
	// Matched as a class token, not as the whole attribute: the node now also
	// carries the status primitive and may carry another shared class later, and
	// the gate is about the node existing, not about how its class list is spelled.
	fieldErrorNode := regexp.MustCompile(`class="[^"]*\bsettings-field-error\b`)
	if got := len(fieldErrorNode.FindAllString(string(partial), -1)); got != 2 {
		t.Errorf("partials/settings.html carries %d .settings-field-error nodes, want the 2 the settings form renders", got)
	}
}

// fieldRowTag returns the opening tag of the block that wraps the control
// carrying marker, so an assertion names the row a field sits in.
func fieldRowTag(t *testing.T, body, marker string) string {
	t.Helper()
	at := strings.Index(body, marker)
	if at < 0 {
		t.Fatalf("no rendered control carries %q:\n%s", marker, firstSection(body))
	}
	start := strings.LastIndex(body[:at], "<p ")
	if div := strings.LastIndex(body[:at], "<div "); div > start {
		start = div
	}
	if start < 0 {
		t.Fatalf("the control carrying %q has no <p> or <div> row wrapper:\n%s", marker, body[:min(at, 400)])
	}
	return body[start : start+strings.Index(body[start:], ">")+1]
}

// classTokens returns the class list of an opening tag, empty when it has none.
func classTokens(tag string) []string {
	at := strings.Index(tag, `class="`)
	if at < 0 {
		return nil
	}
	value, _, ok := strings.Cut(tag[at+len(`class="`):], `"`)
	if !ok {
		return nil
	}
	return strings.Fields(value)
}

// renderedClassTokens returns every class token a rendered body carries, so a
// retired class name is matched whole instead of as a substring of its
// neighbours.
func renderedClassTokens(body string) []string {
	var tokens []string
	for rest := body; ; {
		at := strings.Index(rest, `class="`)
		if at < 0 {
			return tokens
		}
		value, after, ok := strings.Cut(rest[at+len(`class="`):], `"`)
		if !ok {
			return tokens
		}
		tokens = append(tokens, strings.Fields(value)...)
		rest = after
	}
}
