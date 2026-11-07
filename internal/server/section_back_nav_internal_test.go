package server

import (
	"net/http"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
)

// sectionBackLink is the one way back to the mailbox that every surface outside
// it carries. The href is a plain navigation to /mail, so the link still works
// with scripting off or when the surface is a document of its own; the htmx
// request replaces the whole mailbox shell in #main rather than the pane, since
// a section swapped into #mail-pane lives inside that shell — swapping a shell
// into one of its own panes would nest it.
const sectionBackLink = `<a class="section-back" href="/mail" hx-get="/mail" hx-target="#main" hx-swap="innerHTML" hx-push-url="true">Back to mail</a>`

// sectionBackSurfaces renders each of the four section pages that sit outside
// the mailbox, paired with the id of the heading that follows its back link.
func sectionBackSurfaces(t *testing.T) map[string]struct{ body, heading string } {
	t.Helper()

	settingsServer := identityTestServer(t, &fakeIdentityStore{rows: nil})
	contactsServer := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	filtersServer := filtersTestServer(t, testFilterStore())

	cal := newFakeCalendar()
	cal.calendars = []calendar.Calendar{workCalendar()}
	calendarServer := calendarTestServer(t, &fakeCalendarFactory{store: cal}, nil)

	return map[string]struct{ body, heading string }{
		"calendar": {
			body:    calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), calendarServer.handleCalendar).Body.String(),
			heading: `id="calendar-title"`,
		},
		"settings": {
			body:    getContacts(t, settingsServer, settingsUser(), "/settings", settingsServer.handleSettings).Body.String(),
			heading: `id="settings-title"`,
		},
		"contacts": {
			body:    getContacts(t, contactsServer, contactsUser(), "/contacts", contactsServer.handleContacts).Body.String(),
			heading: `id="contacts-title"`,
		},
		"filters": {
			body:    filtersRequest(t, filtersServer, http.MethodGet, "/filters", nil, filtersServer.handleFilters).Body.String(),
			heading: `id="filters-title"`,
		},
	}
}

// TestSectionPagesCarryOneWayBackToMail proves each of the four section pages
// renders the shared back link exactly once, before its own heading — so it is
// the first stop in the surface's tab order and the surface always offers a way
// back to /mail, whether it was opened directly or swapped into #mail-pane.
func TestSectionPagesCarryOneWayBackToMail(t *testing.T) {
	for name, surface := range sectionBackSurfaces(t) {
		t.Run(name, func(t *testing.T) {
			got := strings.Count(surface.body, sectionBackLink)
			if got != 1 {
				t.Fatalf("%s renders %d back links, want 1:\n%s", name, got, firstSection(surface.body))
			}

			back := strings.Index(surface.body, sectionBackLink)
			heading := strings.Index(surface.body, surface.heading)
			if heading < 0 {
				t.Fatalf("%s does not render its heading %s", name, surface.heading)
			}
			if back > heading {
				t.Errorf("%s places the back link after its heading", name)
			}
		})
	}
}
