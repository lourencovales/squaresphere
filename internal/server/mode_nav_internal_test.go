package server

import (
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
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

// modeLinks are the five modes the app bar carries beside Mail. They are
// navigation and nothing else: the mailbox toolbar renders no copy of them, and
// nothing in it swaps a pane to change mode, because the bar is drawn outside
// #main and a swap would leave it describing the surface the user had left.
var modeLinks = []struct{ class, url string }{
	{class: "mail-settings", url: "/settings"},
	{class: "mail-filters", url: "/filters"},
	{class: "mail-contacts", url: "/contacts"},
	{class: "mail-calendar", url: "/calendar"},
	{class: "mail-help", url: "/help"},
}

// TestModeNavigationIsTheLayoutBarOnly proves navigation has one home. The
// reported bug was that the bar a reader got depended on how they arrived: a
// toolbar click swapped #mail-pane and left the layout's bar stale or absent,
// while the same surface reached by a URL or a Back press rendered a full page
// with a bar. So the toolbar must carry no mode destination at all — the absence
// is the contract, and it is asserted rather than assumed, because a second copy
// of these links would quietly restore the bug.
func TestModeNavigationIsTheLayoutBarOnly(t *testing.T) {
	body := renderTemplate(t, "mail", mailPage{FolderName: "INBOX", Selected: "INBOX"})

	for _, view := range modeLinks {
		if anchors := anchorsWithClass(body, view.class); len(anchors) != 0 {
			t.Errorf("the mailbox toolbar still renders the %s mode link (%s); modes are the app bar's, so a click and a Back render the same bar:\n%s",
				view.class, view.url, body)
		}
	}

	// And no anchor on the mailbox page swaps a pane to move: every destination
	// in the toolbar is a plain page load the layout can draw its bar for.
	for _, tag := range strings.Split(body, "<a ")[1:] {
		opening, _, _ := strings.Cut(tag, ">")
		if strings.Contains(opening, `hx-target="#mail-pane"`) || strings.Contains(opening, `hx-target="#main"`) {
			t.Errorf("the mailbox toolbar swaps a target from an anchor (%s); navigation is a page load so the bar cannot go stale", opening)
		}
	}

	// The session controls are not navigation and stay: the folder title, Compose,
	// Search, who you are, and Sign out.
	for _, want := range []string{
		`<h1 id="mail-title">`,
		`hx-get="/compose" hx-target="#mail-pane"`,
		`class="mail-search-link"`,
		`class="identity"`,
		`class="signout"`,
		`action="/logout"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the mailbox toolbar lost its session control %s:\n%s", want, body)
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

// modeURLs are the addresses a mode is reached at. They are page loads; a
// template that requests one with an htmx attribute is swapping a mode into a
// region the layout's bar is not part of.
var modeURLs = []string{"/mail", "/settings", "/filters", "/contacts", "/calendar", "/help"}

// TestNoTemplateSwapsAModeIntoAPane is the tree-wide half of the same rule: the
// stale-bar combination — a mode navigation with an htmx target beside a bar
// drawn outside that target — must not exist anywhere, not just in the mailbox
// toolbar this ticket emptied. It reads every embedded template, so a template
// that reintroduces one fails here rather than in a screenshot of a bar nobody
// noticed was stale.
func TestNoTemplateSwapsAModeIntoAPane(t *testing.T) {
	err := fs.WalkDir(webmail.Templates(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, readErr := fs.ReadFile(webmail.Templates(), path)
		if readErr != nil {
			return readErr
		}
		for line := range strings.SplitSeq(string(body), "\n") {
			if !strings.Contains(line, "hx-get=") && !strings.Contains(line, "hx-post=") {
				continue
			}
			if !strings.Contains(line, `hx-target="#main"`) && !strings.Contains(line, `hx-target="#mail-pane"`) {
				continue
			}
			for _, url := range modeURLs {
				if strings.Contains(line, `hx-get="`+url+`"`) || strings.Contains(line, `hx-post="`+url+`"`) {
					t.Errorf("%s swaps the mode %s into a region the layout's bar is not part of: %s",
						path, url, strings.TrimSpace(line))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded templates: %v", err)
	}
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

// TestModeRoutesRenderTheirOwnFullPageOnADirectGET proves every mode URL is a
// page of its own: a refresh, a typed URL or an htmx history restore gets the
// whole document with that surface active and the layout's bar above it — never
// the mail page again. The same URL under an htmx request is the fragment a pane
// swap drops into #mail-pane, which is why it must carry neither a second
// document nor a second bar.
func TestModeRoutesRenderTheirOwnFullPageOnADirectGET(t *testing.T) {
	for _, page := range modePages(t) {
		t.Run(page.mode, func(t *testing.T) {
			full := getMode(t, page, false)
			for _, want := range []string{"<!doctype html>", `<main id="main"`, `<header class="app-bar">`, `data-mode="` + page.mode + `"`} {
				if !strings.Contains(full, want) {
					t.Errorf("GET %s did not render %s:\n%s", page.url, want, firstSection(full))
				}
			}

			fragment := getMode(t, page, true)
			for _, unwanted := range []string{"<!doctype html>", `<main id="main"`, `class="app-bar"`} {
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
