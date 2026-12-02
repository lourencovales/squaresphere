package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// surfaceChrome is one authenticated page the layout owes the app bar and the
// status footer. The bar is the app's one navigation, so every such page carries
// it whatever the entry path; the mailbox is the shell the other surfaces sit
// outside, and it carries one too (it used to be the one page that did not, which
// is how a mode reached by a toolbar click and the same mode reached by Back came
// to look different).
type surfaceChrome struct {
	name    string
	target  string
	server  func(t *testing.T) *Server
	handler func(*Server) http.HandlerFunc
	// current is the mode the app bar must mark as the surface on screen.
	current string
	// shell says the page is the mailbox shell itself: it carries the mailbox's own
	// toolbar and the pane id, which the bare surfaces must not.
	shell bool
}

// surfaceChromes is every authenticated page, each reachable by a plain URL — the
// search form posts one, and browser Back/Forward restores one — so each is a page
// that a click, a typed URL and a Back press must all render identically. Nothing
// asserted the difference until this test: the chrome was only ever asserted
// ABSENT, on one page, in the smoke suite's mode-navigation check.
func surfaceChromes() []surfaceChrome {
	return []surfaceChrome{
		{
			// The mailbox is the page the operator reported: it drew the layout's
			// bar on no path, so a mode opened from its toolbar and the same mode
			// reopened by Back had different bars above them.
			name:    "mail",
			target:  "/mail",
			server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMail },
			current: "mail",
			shell:   true,
		},
		{
			name:    "calendar",
			target:  "/calendar",
			server:  func(t *testing.T) *Server { return calendarTestServer(t, nil, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleCalendar },
			current: "calendar",
		},
		{
			name:    "settings",
			target:  "/settings",
			server:  func(t *testing.T) *Server { return settingsTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleSettings },
			current: "settings",
		},
		{
			name:    "filters",
			target:  "/filters",
			server:  func(t *testing.T) *Server { return filtersTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleFilters },
			current: "filters",
		},
		{
			name:    "contacts",
			target:  "/contacts",
			server:  func(t *testing.T) *Server { return contactsTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleContacts },
			current: "contacts",
		},
		{
			// Search is reached from the mailbox or from a keyword rather than from
			// the bar, so no destination is marked current: the page is the mailbox
			// page with the results in its pane (v2.0 ticket 06).
			name:    "search",
			target:  "/mail/search",
			server:  func(t *testing.T) *Server { return searchTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailSearch },
			current: "mail",
			shell:   true,
		},
	}
}

// fullPage drives a surface's handler as a plain page load and returns the
// response body.
func fullPage(t *testing.T, surface surfaceChrome) string {
	t.Helper()
	rec := httptest.NewRecorder()
	surface.handler(surface.server(t))(rec, messageRequest(t, surface.target))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s on a plain GET returned %d, want 200:\n%s", surface.target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// appBarModeHrefs is the bar's one order, as the rendered page must carry it: the
// mailbox first, then the surfaces beside it.
var appBarModeHrefs = []string{"/mail", "/calendar", "/contacts", "/settings", "/filters"}

// appBarAnchors returns the opening tag of every link inside the layout's app bar,
// and nothing outside it.
func appBarAnchors(body string) []string {
	bar, ok := appBar(body)
	if !ok {
		return nil
	}
	var anchors []string
	for _, tag := range strings.Split(bar, "<a ")[1:] {
		opening, _, _ := strings.Cut(tag, ">")
		anchors = append(anchors, opening)
	}
	return anchors
}

// appBar returns the app bar's markup, from its opening tag to the one that
// closes it.
func appBar(body string) (string, bool) {
	start := strings.Index(body, `<header class="app-bar">`)
	if start < 0 {
		return "", false
	}
	bar, _, ok := strings.Cut(body[start:], "</header>")
	return bar, ok
}

// mailBand returns the mailbox band's markup, or false on a page that has none.
// The band is the one row between the app bar and the panes (v2.0 ticket 08c):
// the folder title, Compose, Search and the list's criteria.
func mailBand(body string) (string, bool) {
	start := strings.Index(body, `<header class="mail-band panel">`)
	if start < 0 {
		return "", false
	}
	band, _, ok := strings.Cut(body[start:], "</header>")
	return band, ok
}

// TestAuthenticatedSurfacesCarryTheAppBarAndFooter is the rule the app bar exists
// for: every authenticated page carries the one bar above it and the status
// footer under it, whichever way it was reached — a click in the bar, a typed URL,
// a reload or a Back/Forward restore. It reads the rendered page, so the layout's
// table (internal/web) and this test cannot drift apart: a page dropped from that
// table fails here rather than in a screenshot nobody took.
func TestAuthenticatedSurfacesCarryTheAppBarAndFooter(t *testing.T) {
	for _, surface := range surfaceChromes() {
		t.Run(surface.name, func(t *testing.T) {
			body := fullPage(t, surface)
			checkAppBar(t, surface, body)
			checkFooter(t, surface, body)
			checkSessionChrome(t, surface, body)
		})
	}
}

// checkAppBar proves the page carries exactly one bar, above #main, that it is a
// labelled navigation, that its links are the bar's one order rendered as page
// loads, and that the surface on screen — and only it — is marked current.
func checkAppBar(t *testing.T, surface surfaceChrome, body string) {
	t.Helper()

	if got := strings.Count(body, `<header class="app-bar">`); got != 1 {
		t.Errorf("the app bar appears %d times on %s, want exactly 1:\n%s", got, surface.target, body)
	}
	if !strings.Contains(body, `<nav class="app-bar-modes" aria-label="Modes">`) {
		t.Errorf("the app bar on %s is not a labelled navigation:\n%s", surface.target, body)
	}

	// The bar is above the page: the surface keeps its own layout inside #main,
	// and the bar never lands in the middle of it.
	bar, mainStart := strings.Index(body, `<header class="app-bar">`), strings.Index(body, `<main id="main"`)
	if bar < 0 || mainStart < 0 || bar > mainStart {
		t.Errorf("the app bar is not above <main> on %s (bar %d, main %d)", surface.target, bar, mainStart)
	}

	// A bar link is a location, not a swap: it carries no htmx attribute, because
	// a swap into a region below the bar leaves the bar describing the surface the
	// user left. That combination is the bug this bar exists to remove, so it is
	// asserted gone rather than assumed.
	anchors := appBarAnchors(body)
	if len(anchors) != len(appBarModeHrefs) {
		t.Fatalf("the app bar on %s carries %d links, want %d:\n%s", surface.target, len(anchors), len(appBarModeHrefs), body)
	}
	marked := 0
	for i, anchor := range anchors {
		if strings.Contains(anchor, "hx-") {
			t.Errorf("the app bar link on %s swaps something instead of loading a page: %s", surface.target, anchor)
		}
		if !strings.Contains(anchor, `href="`+appBarModeHrefs[i]+`"`) {
			t.Errorf("the app bar on %s does not link %s in the bar's one order: %s", surface.target, appBarModeHrefs[i], anchor)
		}
		if strings.Contains(anchor, `aria-current="page"`) {
			marked++
		}
	}

	// The marking is counted inside the bar: a page marks its own content current
	// too (the selected folder on the mailbox), and that is not the bar's business.
	if surface.current == "" {
		// A surface whose mode carries no link marks nothing current.
		if marked != 0 {
			t.Errorf("the app bar marks %d destinations current on %s, whose mode carries no link:\n%s", marked, surface.target, body)
		}
		return
	}
	if !strings.Contains(body, `href="/`+surface.current+`" aria-current="page"`) {
		t.Errorf("the app bar does not mark %q as the surface on screen:\n%s", surface.current, body)
	}
	if marked != 1 {
		t.Errorf("the app bar marks %d destinations current on %s, want exactly 1:\n%s", marked, surface.target, body)
	}
}

// checkFooter proves the status footer is one, after #main and outside every htmx
// target, with the connectivity line it reports through.
func checkFooter(t *testing.T, surface surfaceChrome, body string) {
	t.Helper()

	if got := strings.Count(body, `<footer class="app-footer">`); got != 1 {
		t.Errorf("the status footer appears %d times on %s, want exactly 1:\n%s", got, surface.target, body)
	}
	if !strings.Contains(body, `id="connectivity"`) {
		t.Errorf("the footer on %s lost its connectivity line:\n%s", surface.target, body)
	}
	mainEnd, footer := strings.Index(body, "</main>"), strings.Index(body, `<footer class="app-footer">`)
	if mainEnd < 0 || footer < mainEnd {
		t.Errorf("the footer is not after </main> on %s (main end %d, footer %d)", surface.target, mainEnd, footer)
	}
}

// checkSessionChrome proves the session controls are the header's (v2.0 ticket
// 08), and that the header states them in the two shapes v2.0 ticket 08b gave it.
//
// The markup is one session: a native disclosure whose body holds who you are and
// Sign out as a plain form post — the same two controls on every authenticated
// surface, so the calendar, the account pages, the search page and a compose all
// offer the same way out of the session the mailbox does. Above the breakpoint the
// stylesheet flattens that disclosure and hides its summary, so the two controls
// sit inline on the bar's trailing edge; below it the summary is the bar's one
// compact control and they fold into its menu (the shapes themselves are CSS, and
// TestAppCSSHeaderHoldsTheSessionOnItsTrailingEdge and
// TestAppCSSPhoneBarCarriesOneSessionControl assert them).
//
// The mailbox keeps a toolbar of its own for what is mailbox-local, and it
// carries no second copy of those controls — the duplicate is what made the
// mailbox the only surface with a session at all.
func checkSessionChrome(t *testing.T, surface surfaceChrome, body string) {
	t.Helper()

	bar, ok := appBar(body)
	if !ok {
		t.Fatalf("%s draws no app bar to carry the session controls:\n%s", surface.target, body)
	}
	checkSessionMenu(t, surface, bar)
	checkBandCarriesNoSession(t, surface, body)
}

// checkSessionMenu proves the bar's session is one disclosure holding both
// controls: the control, the body its aria-controls names, and the identity and
// sign-out form inside it — once, not once per width.
func checkSessionMenu(t *testing.T, surface surfaceChrome, bar string) {
	t.Helper()

	// The control: a summary whose accessible name is a word, not the glyph it
	// draws, and which names the body it opens. It starts closed on every page
	// load, and its state is the disclosure's own `open` — the attribute is stated
	// here and kept in step by static/session-menu.js.
	for _, want := range []string{
		`<details class="app-bar-menu">`,
		`<summary aria-expanded="false" aria-controls="app-bar-menu-body">`,
		`<span class="app-bar-menu-glyph" aria-hidden="true"></span><span class="visually-hidden">Account menu</span>`,
	} {
		if !strings.Contains(bar, want) {
			t.Errorf("%s does not state the session control %s in the app bar:\n%s", surface.target, want, bar)
		}
	}

	// The menu's body is the one place the identity and the sign-out form live:
	// aria-controls must resolve to its id, and both controls must be inside it
	// rather than somewhere else in the bar.
	menuBody, ok := sessionMenuBody(bar)
	if !ok {
		t.Fatalf("%s has no element for the control's aria-controls to name:\n%s", surface.target, bar)
	}
	for _, want := range []string{
		`<span class="identity">Signed in as `,
		`class="signout"`,
		`method="post" action="/logout"`,
		`name="csrf_token"`,
	} {
		if !strings.Contains(menuBody, want) {
			t.Errorf("%s does not carry the session control %s inside the menu the bar's control opens:\n%s",
				surface.target, want, menuBody)
		}
	}

	// One session, not two: the shapes differ by width, never by copy. A second
	// identity span or a second sign-out form is the duplicate this ticket exists
	// to keep out of the bar.
	for _, one := range []string{`<span class="identity">`, `<form class="signout"`} {
		if got := strings.Count(bar, one); got != 1 {
			t.Errorf("%s states %s %d times in the app bar, want exactly 1:\n%s", surface.target, one, got, bar)
		}
	}

	// The sign-out is a form post the browser follows, not a swap: a swap would
	// leave this bar and the footer describing the signed-out page underneath.
	if strings.Contains(bar, "hx-post") {
		t.Errorf("%s signs out by swapping a region under a bar it is no longer the page for:\n%s", surface.target, bar)
	}
}

// checkBandCarriesNoSession proves the mailbox's own band keeps what is
// mailbox-local: no identity, no sign-out form, no second disclosure of them.
func checkBandCarriesNoSession(t *testing.T, surface surfaceChrome, body string) {
	t.Helper()

	band, hasBand := mailBand(body)
	if !hasBand {
		if surface.shell {
			t.Errorf("%s is the mailbox shell and lost its band:\n%s", surface.target, body)
		}
		if strings.Contains(body, `id="mail-pane"`) {
			t.Errorf("%s carries the mailbox pane's id; the search results pane names a class, not the shell:\n%s", surface.target, body)
		}
		return
	}
	if !surface.shell {
		t.Errorf("%s is not the mailbox shell but carries .mail-band:\n%s", surface.target, band)
	}
	for _, gone := range []string{`class="identity"`, `class="signout"`, `action="/logout"`, `class="mail-menu"`} {
		if strings.Contains(band, gone) {
			t.Errorf("%s keeps a second session control in the mailbox band (%s): the header draws it now:\n%s",
				surface.target, gone, band)
		}
	}
	if got := strings.Count(body, `class="mail-band panel"`); got != 1 {
		t.Errorf("the mailbox band appears %d times on %s, want exactly 1:\n%s", got, surface.target, body)
	}
	if !strings.Contains(body, `id="mail-pane"`) {
		t.Errorf("%s lost the pane id:\n%s", surface.target, body)
	}
}

// sessionMenuBody returns the element the session control's aria-controls names,
// so a test can prove the identity and the sign-out form are inside the menu
// rather than merely somewhere in the bar.
func sessionMenuBody(bar string) (string, bool) {
	const controls = `aria-controls="`
	i := strings.Index(bar, controls)
	if i < 0 {
		return "", false
	}
	rest := bar[i+len(controls):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return "", false
	}
	id := rest[:j]
	header := `<div class="app-bar-menu-body" id="` + id + `">`
	start := strings.Index(bar, header)
	if start < 0 {
		return "", false
	}
	body := bar[start+len(header):]
	if end := strings.Index(body, `</details>`); end >= 0 {
		body = body[:end]
	}
	return body, true
}

// TestLoginPageCarriesNoChrome proves the layout's bars stop where a mailbox
// stops: the sign-in page has no mode to name and no mailbox to report on, so it
// renders bare — no app bar and no status footer, rather than a footer under a
// form that has nothing to say about it.
func TestLoginPageCarriesNoChrome(t *testing.T) {
	s := settingsTestServer(t, nil)
	rec := httptest.NewRecorder()
	s.handleLogin(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("a plain GET /login returned %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	if strings.Contains(body, `class="app-bar"`) {
		t.Errorf("the sign-in page drew the app bar, which names modes it has none of:\n%s", body)
	}
	if strings.Contains(body, `class="app-footer"`) || strings.Contains(body, `id="connectivity"`) {
		t.Errorf("the sign-in page drew the status footer, which reports a mailbox it has none of:\n%s", body)
	}
	// It is still the layout's page: the skip link and the live regions are what
	// every page carries.
	for _, want := range []string{"<!doctype html>", `class="skip-link"`, `id="announce-polite"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the sign-in page is not rendered through the base layout (missing %q):\n%s", want, body)
		}
	}
}

// TestErrorPageCarriesNoAppBar proves the bar stops at a page that has no mode to
// name: the error page answers a request that did not complete, so there is no
// surface on screen for a bar to point at or mark current. It reads the page the
// real error renderer writes, not a hand-built view.
func TestErrorPageCarriesNoAppBar(t *testing.T) {
	s := settingsTestServer(t, nil)
	rec := httptest.NewRecorder()
	s.renderError(rec, httptest.NewRequest(http.MethodGet, "/mail", nil), http.StatusInternalServerError, "")
	body := rec.Body.String()
	if !strings.Contains(body, "Something went wrong") {
		t.Fatalf("the error renderer did not write the error page:\n%s", body)
	}
	for _, banned := range []string{`class="app-bar"`, `class="app-footer"`} {
		if strings.Contains(body, banned) {
			t.Errorf("the error page drew %s, which names a surface and a mailbox it has neither of:\n%s", banned, body)
		}
	}
}

// TestSwappedSurfaceCarriesNoChrome proves the chrome is the layout's, not the
// surface's: an htmx swap returns the fragment alone, so it lands inside the
// mailbox's shell without a second app bar and a second footer following it into
// the pane.
func TestSwappedSurfaceCarriesNoChrome(t *testing.T) {
	s := settingsTestServer(t, nil)
	req := messageRequest(t, "/settings")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("an htmx GET /settings returned %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	for _, banned := range []string{`class="app-bar"`, `class="app-footer"`, "<main id=\"main\"", "<!doctype html>"} {
		if strings.Contains(body, banned) {
			t.Errorf("the swapped settings fragment carries %q, so the shell would gain a second copy of it:\n%s", banned, body)
		}
	}
	if !strings.Contains(body, `data-mode="settings"`) {
		t.Errorf("the swapped settings fragment lost its own markup:\n%s", body)
	}
}
