package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// errorTestServer builds the real server over the shipped templates, so these
// tests pin the actual error fragments and the base layout's htmx config.
func errorTestServer(t *testing.T) *Server {
	t.Helper()
	ren, err := web.New(squaresphere.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), ren, nil)
}

// TestBaseDoesNotPinNoSwap pins ticket 04's config change: htmx 4 swaps every
// response except 204/304, and the transitional 2.x-parity noSwap override must
// not come back. A regression here would silently stop swapping error bodies.
func TestBaseDoesNotPinNoSwap(t *testing.T) {
	rec := httptest.NewRecorder()
	errorTestServer(t).Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))

	body := rec.Body.String()
	// Positive check first: an error page would also lack htmx-config, so
	// assert the real login page rendered before testing the absence.
	for _, want := range []string{"<!doctype html>", `id="login"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/login did not render the login page, missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "htmx-config") || strings.Contains(body, "noSwap") {
		t.Errorf("base layout still pins an htmx noSwap config:\n%s", body)
	}
}

// TestLoginErrorSwapsLoginFragmentForHTMX is the regression for the path htmx 4
// fixes: loginError renders the login fragment with a 4xx status. Under htmx 2
// that body was dropped; under htmx 4 swap-all it must be the fragment the
// form's hx-target (#login) swaps, not plain text.
func TestLoginErrorSwapsLoginFragmentForHTMX(t *testing.T) {
	s := errorTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.loginError(rec, req, http.StatusUnauthorized, genericLoginError, "alice@example.test")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	body := rec.Body.String()
	for _, want := range []string{`id="login"`, `id="login-error"`, genericLoginError} {
		if !strings.Contains(body, want) {
			t.Errorf("htmx login error missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "<!doctype html>") {
		t.Errorf("htmx login error is a full page, want the login fragment:\n%s", body)
	}
}

// TestLoginErrorReturnsFullPageWithoutHTMX proves the no-JS path is unchanged:
// a rejected login still returns the whole document with the error status.
func TestLoginErrorReturnsFullPageWithoutHTMX(t *testing.T) {
	s := errorTestServer(t)

	rec := httptest.NewRecorder()
	s.loginError(rec, httptest.NewRequest(http.MethodPost, "/login", nil),
		http.StatusUnauthorized, genericLoginError, "alice@example.test")

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	body := rec.Body.String()
	for _, want := range []string{"<!doctype html>", `id="login"`, genericLoginError} {
		if !strings.Contains(body, want) {
			t.Errorf("non-htmx login error missing %q:\n%s", want, body)
		}
	}
}

// TestCSRFErrorSwapsFragmentForHTMX proves a CSRF refusal no longer answers with
// plain text: htmx swaps the rendered error fragment into the pane rather than
// corrupting it with a raw http.Error body.
func TestCSRFErrorSwapsFragmentForHTMX(t *testing.T) {
	s := actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{}, &fakeMessageActions{})

	req := actionRequest(t, "/mail/message/delete?folder=INBOX&uid=2", map[string][]string{"csrf_token": {"wrong"}})
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	s.handleMailDelete(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="error"`) {
		t.Errorf("htmx CSRF response is not the error fragment:\n%s", body)
	}
	if strings.Contains(body, "invalid CSRF token") {
		t.Errorf("htmx CSRF response still carries the plain-text body:\n%s", body)
	}
	if strings.Contains(body, "<!doctype html>") {
		t.Errorf("htmx CSRF response is a full page, want a fragment:\n%s", body)
	}
}

// TestCSRFErrorReturnsFullPageWithoutHTMX proves the no-JS path still gets the
// whole layout and the 403 status.
func TestCSRFErrorReturnsFullPageWithoutHTMX(t *testing.T) {
	s := actionTestServer(t, &fakeMessageStore{}, &fakeMessageSource{}, &fakeMessageActions{})

	req := actionRequest(t, "/mail/message/delete?folder=INBOX&uid=2", map[string][]string{"csrf_token": {"wrong"}})
	rec := httptest.NewRecorder()
	s.handleMailDelete(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("non-htmx CSRF response is not the full page:\n%s", body)
	}
	if !strings.Contains(body, `class="error"`) {
		t.Errorf("non-htmx CSRF page is missing the error fragment:\n%s", body)
	}
}

// composeCSRFRequest builds an authenticated compose POST with a form body and
// the given CSRF token, as requireAuth leaves it.
func composeCSRFRequest(t *testing.T, target, token string, htmx bool) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for name, value := range map[string]string{
		"csrf_token": token,
		"to":         "bob@example.test",
		"body":       "hi",
	} {
		if err := mw.WriteField(name, value); err != nil {
			t.Fatalf("write field %s: %v", name, err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, target, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	ctx := context.WithValue(req.Context(), authUserKey{}, &AuthUser{
		ID: 1, Username: "alice@example.test", Password: "s3cret", CSRFToken: "csrf-1",
	})
	return req.WithContext(ctx)
}

// TestComposeCSRFErrorSwapsStatusRegionForHTMX proves the compose status region,
// not the whole form, receives the CSRF error: the compose page carries the error
// in #compose-status, which is the region the swap site names in hx-select, so
// replacing the form — and discarding what the user typed — cannot happen (v2.0
// ticket 07).
func TestComposeCSRFErrorSwapsStatusRegionForHTMX(t *testing.T) {
	s := errorTestServer(t)

	req := composeCSRFRequest(t, "/compose/send", "wrong", true)
	rec := httptest.NewRecorder()
	s.handleComposeSend(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="error"`) || !strings.Contains(body, sessionExpiredError) {
		t.Errorf("htmx compose CSRF response carries no status region error:\n%s", body)
	}
	if !strings.Contains(body, `id="compose-status"`) {
		t.Errorf("htmx compose CSRF response does not render #compose-status:\n%s", body)
	}
	if strings.Contains(body, "invalid CSRF token") {
		t.Errorf("htmx compose CSRF response still carries the plain-text body:\n%s", body)
	}
}

// TestComposeCSRFErrorReturnsFormWithoutHTMX proves a no-JS compose submit gets
// the full form back with the 403 status.
func TestComposeCSRFErrorReturnsFormWithoutHTMX(t *testing.T) {
	s := errorTestServer(t)

	rec := httptest.NewRecorder()
	s.handleComposeSend(rec, composeCSRFRequest(t, "/compose/send", "wrong", false))

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") || !strings.Contains(body, `id="compose"`) {
		t.Errorf("non-htmx compose CSRF response is not the full form page:\n%s", body)
	}
	if !strings.Contains(body, sessionExpiredError) {
		t.Errorf("non-htmx compose CSRF page is missing the error:\n%s", body)
	}
}
