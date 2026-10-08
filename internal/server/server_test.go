package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/server"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// newHandler builds the real server over the embedded templates and assets, so
// these tests exercise the shipped markup and the vendored htmx file.
func newHandler(t *testing.T) http.Handler {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("parse embedded templates: %v", err)
	}
	return server.New(discardLogger(), ren, webmail.Static()).Handler()
}

func TestLoginRendersFullLayout(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	for _, want := range []string{"<!doctype html>", "Sign in to Webmail", "/static/htmx.min.js"} {
		if !strings.Contains(body, want) {
			t.Errorf("login page missing %q:\n%s", want, body)
		}
	}
}

func TestLoginReturnsFragmentForHTMXRequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	body := rec.Body.String()
	if strings.Contains(body, "<!doctype html>") {
		t.Errorf("htmx response is a full page, want a fragment:\n%s", body)
	}
	if !strings.Contains(body, "Sign in to Webmail") {
		t.Errorf("htmx fragment missing page content:\n%s", body)
	}
}

func TestRootRedirectsToLogin(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusSeeOther)
	}
	if got := rec.Header().Get("Location"); got != "/login" {
		t.Errorf("Location = %q, want /login", got)
	}
}

func TestStaticServesVendoredHTMX(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/static/htmx.min.js", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Content-Type = %q, want a javascript type", ct)
	}
	if body := rec.Body.String(); !strings.HasPrefix(body, "var htmx") {
		t.Errorf("served htmx does not start with %q: %.40q", "var htmx", body)
	}
}

func TestPageCarriesSecurityHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	newHandler(t).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))

	for _, header := range []string{
		"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options",
		"Referrer-Policy", "Permissions-Policy", "Strict-Transport-Security",
	} {
		if rec.Header().Get(header) == "" {
			t.Errorf("%s header missing on page response", header)
		}
	}
	if rec.Header().Get("X-Request-Id") == "" {
		t.Error("X-Request-Id header missing on page response")
	}
}
