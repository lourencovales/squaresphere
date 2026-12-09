package server_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/squaresphere/internal/server"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// testRenderer is a minimal layout plus the error fragment used by Recover.
func testRenderer(t *testing.T) *web.Renderer {
	t.Helper()
	ren, err := web.New(fstest.MapFS{
		"base.html":           {Data: []byte(`{{define "base"}}<!doctype html>{{.Pane}}{{end}}`)},
		"partials/error.html": {Data: []byte(`{{define "error"}}<p>error fragment</p>{{end}}`)},
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return ren
}

func TestRecoverRendersFullErrorPage(t *testing.T) {
	h := server.Chain(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		server.Recover(discardLogger(), testRenderer(t)),
	)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("error page is missing the layout: %q", body)
	}
	if !strings.Contains(body, "error fragment") {
		t.Errorf("error page is missing the error fragment: %q", body)
	}
}

func TestRecoverReturnsFragmentForHTMXRequest(t *testing.T) {
	h := server.Chain(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		server.Recover(discardLogger(), testRenderer(t)),
	)

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if got, want := rec.Body.String(), "<p>error fragment</p>"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestRecoverRethrowsAbortHandler(t *testing.T) {
	h := server.Chain(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
		server.Recover(discardLogger(), testRenderer(t)),
	)

	defer func() {
		if recover() == nil {
			t.Fatal("http.ErrAbortHandler did not propagate")
		}
	}()
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}

func TestLoggingAssignsDistinctRequestIDs(t *testing.T) {
	var seen string
	h := server.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = server.RequestID(r.Context())
			w.WriteHeader(http.StatusNoContent)
		}),
		server.Logging(discardLogger()),
	)

	first := httptest.NewRecorder()
	h.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/", nil))
	firstID := first.Header().Get("X-Request-Id")
	if firstID == "" {
		t.Fatal("X-Request-Id header missing")
	}
	if seen != firstID {
		t.Errorf("context id %q != header %q", seen, firstID)
	}

	second := httptest.NewRecorder()
	h.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/", nil))
	if secondID := second.Header().Get("X-Request-Id"); secondID == firstID {
		t.Errorf("request id %q reused across requests", secondID)
	}
}

func TestLoggingRecordsResponseStatus(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	h := server.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }),
		server.Logging(logger),
	)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/brew", nil))

	if !strings.Contains(buf.String(), "status=418") {
		t.Errorf("log output does not record the status: %q", buf.String())
	}
	if !strings.Contains(buf.String(), "path=/brew") {
		t.Errorf("log output does not record the path: %q", buf.String())
	}
}

func TestSecurityHeadersSetBaseline(t *testing.T) {
	h := server.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
		server.SecurityHeaders,
	)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	want := map[string]string{
		"Content-Security-Policy": "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; worker-src 'self'; manifest-src 'self'; form-action 'self'; base-uri 'none'; object-src 'none'; frame-ancestors 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	}
	for header, value := range want {
		if got := rec.Header().Get(header); got != value {
			t.Errorf("%s = %q, want %q", header, got, value)
		}
	}
}

// TestCSPNamesTheDirectivesThatDoNotInherit pins form-action, base-uri and
// object-src: none of the three falls back to default-src, so a policy that
// names only default-src leaves the browser default (forms post anywhere, a
// <base> retargets relative URLs) while looking locked down.
func TestCSPNamesTheDirectivesThatDoNotInherit(t *testing.T) {
	rec := httptest.NewRecorder()
	server.SecurityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	directives := make(map[string]string)
	for part := range strings.SplitSeq(rec.Header().Get("Content-Security-Policy"), ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(part), " ")
		if ok {
			directives[name] = value
		}
	}
	want := map[string]string{"form-action": "'self'", "base-uri": "'none'", "object-src": "'none'"}
	for name, value := range want {
		if got := directives[name]; got != value {
			t.Errorf("CSP %s = %q, want %q", name, got, value)
		}
	}
	if _, ok := directives["script-src"]; !ok {
		t.Fatal("CSP names no script-src; script-evaluating htmx attributes would fall back to default-src")
	}
}

// TestSecurityHeadersStrictSet proves the stricter headers the hardening pass
// adds are present: no framing, a long HSTS max-age, a restrictive
// Permissions-Policy, and no-referrer.
func TestSecurityHeadersStrictSet(t *testing.T) {
	h := server.Chain(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
		server.SecurityHeaders,
	)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", got)
	}
	if got := rec.Header().Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=31536000") {
		t.Errorf("Strict-Transport-Security = %q, want a one-year max-age", got)
	}
	if got := rec.Header().Get("Permissions-Policy"); got == "" {
		t.Error("Permissions-Policy header missing")
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

// TestBodyLimitRejectsOversizedBody proves the body cap turns a read past the
// limit into *http.MaxBytesError rather than buffering the whole body.
func TestBodyLimitRejectsOversizedBody(t *testing.T) {
	var readErr error
	h := server.Chain(
		http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, readErr = io.ReadAll(r.Body)
		}),
		server.BodyLimit(8),
	)

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("0123456789"))
	h.ServeHTTP(httptest.NewRecorder(), req)

	var maxErr *http.MaxBytesError
	if !errors.As(readErr, &maxErr) {
		t.Fatalf("read error = %v, want *http.MaxBytesError", readErr)
	}
}
