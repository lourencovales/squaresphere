package server

import (
	"context"
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// modeLink is one surface the mailbox toolbar's mode navigation names: the anchor
// class to find it by, the page URL it must state and push, and the data-mode the
// surface renders so the footer's keymap bar follows the URL.
type modeLink struct {
	class string
	url   string
	mode  string
}

// modeLinks are the four modes the app bar carries beside Mail. They are
// navigation and nothing else: the mailbox toolbar renders no copy of them, and
// nothing in it swaps a pane to change mode, because the bar is drawn outside
// #main and a swap would leave it describing the surface the user had left.
var modeLinks = []struct{ class, url string }{
	{class: "mail-settings", url: "/settings"},
	{class: "mail-filters", url: "/filters"},
	{class: "mail-contacts", url: "/contacts"},
	{class: "mail-calendar", url: "/calendar"},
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

	// What is mailbox-local stays: the folder title, Compose and Search. The
	// session controls used to be here too and are the layout header's now (v2.0
	// ticket 08), so the toolbar must carry no copy of them.
	for _, want := range []string{
		`<h1 id="mail-title">`,
		`hx-get="/compose" hx-select="#mail-pane" hx-target="#mail-pane" hx-swap="outerHTML"`,
		`class="mail-search-link"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the mailbox toolbar lost its mailbox-local control %s:\n%s", want, body)
		}
	}
	for _, gone := range []string{"class=\"identity\"", "class=\"signout\"", "action=\"/logout\"", "class=\"mail-menu\""} {
		if strings.Contains(body, gone) {
			t.Errorf("the mailbox toolbar still draws %s; the header's bar carries the session on every surface:\n%s", gone, body)
		}
	}

	// The header is where they are, drawn from the shell rather than from the page
	// fragment: the same bar, with the same two controls, on the mailbox and on
	// every surface beside it.
	layout := renderTemplate(t, "base", web.Shell{
		Mode:    web.ModeMail,
		Chrome:  web.ChromeFull,
		Session: web.Session{User: "test1@example.test", CSRFToken: "csrf-token"},
		Pane:    template.HTML(body), // #nosec G203 -- this test's own render.
	})
	bar, ok := appBar(layout)
	if !ok {
		t.Fatalf("the layout draws no app bar:\n%s", layout)
	}
	for _, want := range []string{
		`<span class="identity">Signed in as test1@example.test</span>`,
		`<form class="signout" method="post" action="/logout">`,
		`<input type="hidden" name="csrf_token" value="csrf-token">`,
	} {
		if !strings.Contains(bar, want) {
			t.Errorf("the layout's bar lost the session control %s:\n%s", want, bar)
		}
	}
}

// appBarDestinations is the app bar's one list, written out by name and in
// order rather than counted: a sixth destination is a deliberate edit here. The
// bar lists places, not documentation — the keyboard map is the footer's `?`
// button and key and the dialog they open on every page, so it has no
// destination and no link.
var appBarDestinations = []struct{ label, url string }{
	{label: "Mail", url: "/mail"},
	{label: "Calendar", url: "/calendar"},
	{label: "Contacts", url: "/contacts"},
	{label: "Settings", url: "/settings"},
	{label: "Filters", url: "/filters"},
}

// TestAppBarListsExactlyTheseDestinations proves the bar names those places and
// nothing else, so a destination cannot appear in the bar without being named
// here, and cannot be dropped without failing this test.
func TestAppBarListsExactlyTheseDestinations(t *testing.T) {
	body := renderMail(t, folderTestServer(t, nil), "/mail", false)
	bar, _, ok := strings.Cut(body[strings.Index(body, `<header class="app-bar">`):], "</header>")
	if !ok {
		t.Fatalf("the mail page renders no app bar:\n%s", body)
	}

	type link struct{ label, href string }
	var links []link
	for _, chunk := range strings.Split(bar, "<a ")[1:] {
		opening, rest, _ := strings.Cut(chunk, ">")
		label, _, _ := strings.Cut(rest, "</a>")
		href, _, _ := strings.Cut(strings.SplitN(opening, `href="`, 2)[1], `"`)
		links = append(links, link{label: label, href: href})
	}

	if len(links) != len(appBarDestinations) {
		t.Fatalf("the app bar lists %d destinations, want the %d named in appBarDestinations:\n%s",
			len(links), len(appBarDestinations), bar)
	}
	for i, want := range appBarDestinations {
		if got := links[i]; got.label != want.label || got.href != want.url {
			t.Errorf("app bar destination %d is %q -> %q, want %q -> %q", i, got.label, got.href, want.label, want.url)
		}
	}
	// Named separately from the list so the rule reads as a rule: the keyboard
	// map is not a place, so no link in the bar may point at it.
	for _, got := range links {
		if got.href == "/help" {
			t.Errorf("the app bar still links /help, which renders nothing the dialog the footer's ? opens does not:\n%s", bar)
		}
	}
}

// TestTheHelpSurfaceIsGone proves the deletion is whole: no embedded template
// names the help mode or draws a keymap group for it, and the router mounts no
// route for it.
func TestTheHelpSurfaceIsGone(t *testing.T) {
	err := fs.WalkDir(webmail.Templates(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, readErr := fs.ReadFile(webmail.Templates(), path)
		if readErr != nil {
			return readErr
		}
		for _, gone := range []string{`data-mode="help"`, `data-mode-group="help"`, `href="/help"`} {
			if strings.Contains(string(body), gone) {
				t.Errorf("%s still carries %s", path, gone)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded templates: %v", err)
	}

	rec := &recordingRegistrar{}
	settingsTestServer(t, nil).registerRoutes(rec, nil)
	for _, pattern := range rec.patterns {
		if strings.HasSuffix(pattern, " /help") {
			t.Errorf("the router still mounts %q", pattern)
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
var modeURLs = []string{"/mail", "/settings", "/filters", "/contacts", "/calendar"}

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
