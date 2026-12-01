package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// surfaceChrome is one surface that renders bare: it keeps its own layout
// (a full-bleed calendar, a bounded results column, the account pages' column)
// and has no mailbox toolbar above it, so the layout owes it the app bar and the
// status footer.
type surfaceChrome struct {
	name    string
	target  string
	server  func(t *testing.T) *Server
	handler func(*Server) http.HandlerFunc
	// current is the mode the app bar must mark as the surface on screen.
	current string
}

// surfaceChromes is the list the layout's app bar is drawn for. Every one of
// these is reachable by a plain URL — the search form posts one, and browser
// Back/Forward restores one — so each is a page that used to arrive with no top
// bar and no footer, while the same surface reached through an htmx swap kept
// the mailbox's chrome and looked correct. Nothing asserted the difference until
// this test: the chrome was only ever asserted ABSENT, on one page, in the smoke
// suite's mode-navigation check.
func surfaceChromes() []surfaceChrome {
	return []surfaceChrome{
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
			name:    "help",
			target:  "/help",
			server:  func(t *testing.T) *Server { return settingsTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleHelp },
			current: "help",
		},
		{
			// The search page has no link of its own in the bar — it is reached
			// from the mailbox or a keyword — so it is the one surface whose
			// current mode no bar link carries.
			name:    "search",
			target:  "/mail/search",
			server:  func(t *testing.T) *Server { return searchTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailSearch },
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

// TestAuthenticatedSurfacesCarryTheAppBarAndFooter is the rule the app bar exists
// for: every surface that renders bare arrives by URL with the app bar above it
// and the status footer under it. It reads the rendered page, so the layout's
// conditional (internal/web) and this test cannot drift apart: a surface dropped
// from that table fails here rather than in a screenshot nobody took.
func TestAuthenticatedSurfacesCarryTheAppBarAndFooter(t *testing.T) {
	for _, surface := range surfaceChromes() {
		t.Run(surface.name, func(t *testing.T) {
			body := fullPage(t, surface)

			if got := strings.Count(body, `<header class="app-bar">`); got != 1 {
				t.Errorf("the app bar appears %d times on %s, want exactly 1:\n%s", got, surface.target, body)
			}
			if !strings.Contains(body, `<nav class="app-bar-modes" aria-label="Modes">`) {
				t.Errorf("the app bar on %s is not a labelled navigation:\n%s", surface.target, body)
			}
			if got := strings.Count(body, `<footer class="app-footer">`); got != 1 {
				t.Errorf("the status footer appears %d times on %s, want exactly 1:\n%s", got, surface.target, body)
			}
			if !strings.Contains(body, `id="connectivity"`) {
				t.Errorf("the footer on %s lost its connectivity line:\n%s", surface.target, body)
			}

			// The bar is above the page and the footer below it: the surface
			// keeps its own layout inside #main, and the chrome never lands in
			// the middle of it.
			bar, mainStart := strings.Index(body, `<header class="app-bar">`), strings.Index(body, `<main id="main"`)
			mainEnd, footer := strings.Index(body, "</main>"), strings.Index(body, `<footer class="app-footer">`)
			if bar < 0 || mainStart < 0 || bar > mainStart {
				t.Errorf("the app bar is not above <main> on %s (bar %d, main %d)", surface.target, bar, mainStart)
			}
			if mainEnd < 0 || footer < mainEnd {
				t.Errorf("the footer is not after </main> on %s (main end %d, footer %d)", surface.target, mainEnd, footer)
			}

			if surface.current != "" {
				if !strings.Contains(body, `href="/`+surface.current+`" aria-current="page"`) {
					t.Errorf("the app bar does not mark %q as the surface on screen:\n%s", surface.current, body)
				}
				if got := strings.Count(body, `aria-current="page"`); got != 1 {
					t.Errorf("the app bar marks %d destinations current on %s, want exactly 1:\n%s", got, surface.target, body)
				}
			}

			// No bare page is the mailbox, so none may name the mailbox's pane:
			// a page that carries that id besides a real shell is two elements
			// with one id.
			if strings.Contains(body, `id="mail-pane"`) {
				t.Errorf("%s carries the mailbox pane's id; the search results pane names a class, not the shell:\n%s", surface.target, body)
			}
		})
	}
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

// TestSwappedSurfaceCarriesNoChrome proves the chrome is the layout's, not the
// surface's: an htmx swap returns the fragment alone, so it lands inside the
// mailbox's shell without a second app bar and a second footer following it into
// the pane.
func TestSwappedSurfaceCarriesNoChrome(t *testing.T) {
	s := settingsTestServer(t, nil)
	req := messageRequest(t, "/help")
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleHelp(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("an htmx GET /help returned %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	for _, banned := range []string{`class="app-bar"`, `class="app-footer"`, "<main id=\"main\"", "<!doctype html>"} {
		if strings.Contains(body, banned) {
			t.Errorf("the swapped help fragment carries %q, so the shell would gain a second copy of it:\n%s", banned, body)
		}
	}
	if !strings.Contains(body, `data-mode="help"`) {
		t.Errorf("the swapped help fragment lost its own markup:\n%s", body)
	}
}
