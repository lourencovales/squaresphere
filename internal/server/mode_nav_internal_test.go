package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
)

// modeLink is one surface the mailbox toolbar's mode navigation names: the anchor
// class to find it by, the page URL it must state and push, and the data-mode the
// surface renders so the footer's keymap bar follows the URL.
type modeLink struct {
	class string
	url   string
	mode  string
}

// modeLinks are the five modes the toolbar switches between. The reported bug
// was that switching mode left the address bar on the mail page, so a refresh
// re-opened the inbox (or the message that was open) instead of the view on
// screen.
var modeLinks = []modeLink{
	{class: "mail-settings", url: "/settings", mode: "settings"},
	{class: "mail-filters", url: "/filters", mode: "filters"},
	{class: "mail-contacts", url: "/contacts", mode: "contacts"},
	{class: "mail-calendar", url: "/calendar", mode: "calendar"},
	{class: "mail-help", url: "/help", mode: "help"},
}

// TestModeNavigationLinksStateAndPushTheirURL pins the nav contract for every
// mode: the anchor's href is the surface's own page (the no-JS path), its htmx
// request swaps the pane the surface has a home in, and its history entry is that
// page URL rather than the one the user is leaving.
func TestModeNavigationLinksStateAndPushTheirURL(t *testing.T) {
	body := renderTemplate(t, "mail", mailPage{FolderName: "INBOX", Selected: "INBOX"})

	for _, view := range modeLinks {
		// The toolbar row is visible wide and the <details> menu on a phone; both
		// are the same navigation, so both have to address.
		anchors := anchorsWithClass(body, view.class)
		if len(anchors) != 2 {
			t.Fatalf("%s renders %d links, want 2 (toolbar + menu):\n%s", view.class, len(anchors), body)
		}
		for _, anchor := range anchors {
			for _, want := range []string{
				`href="` + view.url + `"`,
				`hx-get="` + view.url + `"`,
				`hx-target="#mail-pane"`,
				`hx-push-url="true"`,
			} {
				if !strings.Contains(anchor, want) {
					t.Errorf("%s link is missing %s: %s", view.class, want, anchor)
				}
			}
		}
	}
}

// anchorsWithClass returns the opening tag of every <a> in body whose class
// attribute equals class exactly.
func anchorsWithClass(body, class string) []string {
	var found []string
	for _, tag := range strings.Split(body, "<a ")[1:] {
		opening, _, _ := strings.Cut(tag, ">")
		if strings.Contains(opening, `class="`+class+`"`) {
			found = append(found, opening)
		}
	}
	return found
}

// modePage is one mode route as a test can drive it: the handler that serves the
// URL and the identity requireAuth would have put in the context.
type modePage struct {
	mode   string
	url    string
	user   *AuthUser
	handle http.HandlerFunc
}

// modePages builds the servers each mode route needs and pairs them with the
// handlers that serve it, in the order the toolbar lists them, plus /mail as the
// page the modes are switched from.
func modePages(t *testing.T) []modePage {
	t.Helper()

	cal := newFakeCalendar()
	cal.calendars = []calendar.Calendar{workCalendar()}
	calendarServer := calendarTestServer(t, &fakeCalendarFactory{store: cal}, nil)
	contactsServer := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	filtersServer := filtersTestServer(t, testFilterStore())
	settingsServer := settingsTestServer(t, nil)
	mailServer := messageTestServer(t, &fakeMessageStore{})

	return []modePage{
		{mode: "settings", url: "/settings", user: settingsUser(), handle: settingsServer.handleSettings},
		{mode: "filters", url: "/filters", user: filtersUser(), handle: filtersServer.handleFilters},
		{mode: "contacts", url: "/contacts", user: contactsUser(), handle: contactsServer.handleContacts},
		{mode: "calendar", url: "/calendar", user: calendarUser(), handle: calendarServer.handleCalendar},
		{mode: "help", url: "/help", user: settingsUser(), handle: settingsServer.handleHelp},
		{mode: "mail", url: "/mail", user: settingsUser(), handle: mailServer.handleMail},
	}
}

// TestModeRoutesRenderTheirOwnFullPageOnADirectGET proves the URL each mode link
// pushes is a page of its own: a refresh, a typed URL or an htmx history restore
// gets the whole document with that surface active — never the mail page again.
// The same URL under an htmx request is the fragment the mode swap drops into the
// pane, which is why it must not carry a second document.
func TestModeRoutesRenderTheirOwnFullPageOnADirectGET(t *testing.T) {
	for _, page := range modePages(t) {
		t.Run(page.mode, func(t *testing.T) {
			full := getMode(t, page, false)
			for _, want := range []string{"<!doctype html>", `<main id="main"`, `data-mode="` + page.mode + `"`} {
				if !strings.Contains(full, want) {
					t.Errorf("GET %s did not render %s:\n%s", page.url, want, firstSection(full))
				}
			}

			fragment := getMode(t, page, true)
			for _, unwanted := range []string{"<!doctype html>", `<main id="main"`} {
				if strings.Contains(fragment, unwanted) {
					t.Errorf("hx GET %s rendered a whole document (%s):\n%s", page.url, unwanted, firstSection(fragment))
				}
			}
			if !strings.Contains(fragment, `data-mode="`+page.mode+`"`) {
				t.Errorf("hx GET %s does not name its mode, so the mode bar cannot follow it:\n%s",
					page.url, firstSection(fragment))
			}
		})
	}
}

// getMode drives one mode handler, as an htmx pane swap or as an ordinary page
// request, and returns the body.
func getMode(t *testing.T, page modePage, htmx bool) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, page.url, nil)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	req = req.WithContext(context.WithValue(t.Context(), authUserKey{}, page.user))
	rec := httptest.NewRecorder()
	page.handle(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", page.url, rec.Code)
	}
	return rec.Body.String()
}
