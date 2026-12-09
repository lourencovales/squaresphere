package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// leaveGet drives handleLeave with an authenticated request, the way the route
// does after requireAuth. target is the redirector's destination parameter.
func leaveGet(t *testing.T, s *Server, target, back string) *httptest.ResponseRecorder {
	t.Helper()
	query := url.Values{"url": {target}}
	if back != "" {
		query.Set("back", back)
	}
	req := authedRequest(t, http.MethodGet, "/leave?"+query.Encode(), "", settingsUser())
	rec := httptest.NewRecorder()
	s.handleLeave(rec, req)
	return rec
}

// TestLeaveTargetValidation is the redirector's whole security boundary: the
// destination is accepted only as an absolute http or https URL with a host and
// no credentials. Everything else is refused, so the warning page can never be
// turned into an open redirect for javascript:, data:, file:, a scheme-relative
// //host, a same-origin relative path, or an address whose userinfo would make
// the visible host differ from the one the browser navigates to.
func TestLeaveTargetValidation(t *testing.T) {
	accepted := []struct{ in, host, want string }{
		{"https://evil.example/x?y=1", "evil.example", "https://evil.example/x?y=1"},
		{"http://tracker.example/", "tracker.example", "http://tracker.example/"},
		{"HTTPS://Example.Test/Path", "Example.Test", "https://Example.Test/Path"},
		{"https://example.test:8443/a", "example.test", "https://example.test:8443/a"},
	}
	for _, tt := range accepted {
		t.Run("accept "+tt.in, func(t *testing.T) {
			got, ok := leaveTarget(tt.in)
			if !ok {
				t.Fatalf("leaveTarget(%q) refused an acceptable URL", tt.in)
			}
			if got.Hostname() != tt.host {
				t.Errorf("leaveTarget(%q) host = %q, want %q", tt.in, got.Hostname(), tt.host)
			}
			if got.String() != tt.want {
				t.Errorf("leaveTarget(%q) = %q, want %q", tt.in, got.String(), tt.want)
			}
		})
	}

	refused := []string{
		"",
		"javascript:alert(1)",
		"JaVaScRiPt:alert(1)",
		"java\tscript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"file:///etc/passwd",
		"mailto:a@example.test",
		"ftp://example.test/x",
		"//evil.example/x",
		"/mail",
		"relative/path",
		"https://",
		"https:///path",
		"https:evil.example",
		"https://user:secret@evil.example/",
		"https://user@evil.example/",
		`https://evil.example\@good.example/`,
		"https://evil.example/\x00",
		"https://evil.example/\r\nSet-Cookie: x=1",
	}
	for _, in := range refused {
		t.Run("refuse "+in, func(t *testing.T) {
			if got, ok := leaveTarget(in); ok {
				t.Errorf("leaveTarget(%q) accepted it as %q", in, got)
			}
		})
	}
}

// TestLeaveBackValidation proves the way back is confined to this app: only a
// root-relative path is kept, and anything a browser could read as a foreign
// destination falls back to the mailbox. The back value is only ever rendered as
// an href, so an unchecked one would be a second open redirect next to the
// destination the page warns about.
func TestLeaveBackValidation(t *testing.T) {
	accepted := []string{
		"/mail/message?folder=INBOX&uid=7",
		"/mail",
		"/mail?folder=Archive&page=2",
	}
	for _, in := range accepted {
		if got := leaveBack(in); got != in {
			t.Errorf("leaveBack(%q) = %q, want it unchanged", in, got)
		}
	}

	refused := []string{
		"",
		"//evil.example/x",
		"/\\evil.example",
		`/\evil.example`,
		"https://evil.example/x",
		"javascript:alert(1)",
		"mail",
		"/mail\nSet-Cookie: x=1",
	}
	for _, in := range refused {
		if got := leaveBack(in); got != leaveBackFallback {
			t.Errorf("leaveBack(%q) = %q, want the %q fallback", in, got, leaveBackFallback)
		}
	}
}

// TestLeaveWarningPage names the destination and offers both ways out, keyboard
// included: the page is a page, not a dialog, so it has a single labelled
// heading, two plain links in the document's tab order, and no script of its own.
func TestLeaveWarningPage(t *testing.T) {
	s := settingsTestServer(t, nil)
	const target = "https://evil.example/phish?a=1&b=2"
	const back = "/mail/message?folder=INBOX&uid=7"

	rec := leaveGet(t, s, target, back)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()

	for _, want := range []string{
		`<h1 id="leave-title">You are about to leave Squaresphere</h1>`,
		`aria-labelledby="leave-title"`,
		`evil.example`,
		// The full URL is visible text, html/template-escaped.
		`https://evil.example/phish?a=1&amp;b=2`,
		// Continue is a plain link to the validated URL, opening a new tab that
		// gets no handle back and no referrer.
		`<a class="btn-primary" href="https://evil.example/phish?a=1&amp;b=2" target="_blank" rel="noopener noreferrer">Continue to evil.example</a>`,
		// Go back returns to the message view the link was in.
		`<a class="btn-secondary" href="/mail/message?folder=INBOX&amp;uid=7">Go back</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("leave page is missing %q:\n%s", want, body)
		}
	}
	if section := leaveSection(t, body); strings.Contains(section, "<script") {
		t.Errorf("leave section renders a script:\n%s", section)
	}
	// The page is rendered through the base layout, and that is all it gets: the
	// leave warning has no mailbox behind it, so it asks for no app bar and no
	// status footer.
	for _, want := range []string{"<!doctype html>", `class="skip-link"`} {
		if !strings.Contains(body, want) {
			t.Errorf("leave page is not rendered through the base layout (missing %q):\n%s", want, body)
		}
	}
	for _, banned := range []string{`class="app-bar"`, `class="app-footer"`} {
		if strings.Contains(body, banned) {
			t.Errorf("the leave warning drew chrome it has no mailbox for (%q):\n%s", banned, body)
		}
	}
}

// TestLeaveWarningPageEscapesAHostileDestination proves the destination is only
// ever emitted through the template's escaping: a URL carrying markup renders as
// text, and no part of it becomes an element.
func TestLeaveWarningPageEscapesAHostileDestination(t *testing.T) {
	s := settingsTestServer(t, nil)
	// The query is the part net/url does not re-encode, so markup in it reaches
	// the template intact and only the template's escaping can neutralise it.
	rec := leaveGet(t, s, `https://evil.example/?x="><script>alert(1)</script>`, "")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	section := leaveSection(t, rec.Body.String())
	if strings.Contains(section, "<script") {
		t.Errorf("hostile destination became markup:\n%s", section)
	}
	if !strings.Contains(section, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Errorf("hostile destination is not rendered as escaped text:\n%s", section)
	}
	// The fallback way back is the mailbox, because no message view was named.
	if !strings.Contains(section, `href="`+leaveBackFallback+`">Go back</a>`) {
		t.Errorf("leave page has no mailbox fallback for Go back:\n%s", section)
	}
}

// TestLeaveRefusesAnInvalidDestination proves a rejected destination is a 400
// with the app's error page: never a redirect, and never a page that echoes the
// rejected value as markup.
func TestLeaveRefusesAnInvalidDestination(t *testing.T) {
	s := settingsTestServer(t, nil)
	for _, target := range []string{"", "javascript:alert(1)", "//evil.example/x", "data:text/html,x", "/mail"} {
		rec := leaveGet(t, s, target, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET /leave?url=%q status = %d, want 400", target, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "" {
			t.Errorf("GET /leave?url=%q redirects to %q", target, loc)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "Something went wrong") {
			t.Errorf("GET /leave?url=%q did not render the error page:\n%s", target, body)
		}
		if section := leaveSection(t, body); section != "" {
			t.Errorf("GET /leave?url=%q rendered a warning page for a refused link:\n%s", target, section)
		}
		if strings.Contains(body, "<script>alert") {
			t.Errorf("GET /leave?url=%q echoed the rejected value as markup:\n%s", target, body)
		}
	}
}

// TestLeaveRouteRequiresAuth pins the route itself: GET, behind requireAuth, and
// registered in the server's mux beside the other pages rather than only as a
// reachable handler.
func TestLeaveRouteRequiresAuth(t *testing.T) {
	s := settingsTestServer(t, nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/leave?url=https%3A%2F%2Fevil.example%2F", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("unauthenticated GET /leave status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if loc := rec.Header().Get("Location"); loc != "/login" {
		t.Errorf("unauthenticated GET /leave redirected to %q, want /login", loc)
	}
}

// leaveSection returns the warning section of a rendered page, or "" when the
// page carries none — which is how a refused destination is told apart from an
// accepted one.
func leaveSection(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, `<section class="leave`)
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</section>")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end]
}
