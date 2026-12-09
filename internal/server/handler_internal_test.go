package server

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// TestHandlerRecoverLogsRequestID pins the middleware order of the real
// Handler: Logging must run outside Recover so the request id it assigns is in
// the context when Recover logs a panic. This test is in package server so it
// can register a panicking route on the otherwise closed mux.
func TestHandlerRecoverLogsRequestID(t *testing.T) {
	ren, err := web.New(fstest.MapFS{
		"base.html":           {Data: []byte(`{{define "base"}}<!doctype html>{{.Pane}}{{end}}`)},
		"partials/error.html": {Data: []byte(`{{define "error"}}<p>error fragment</p>{{end}}`)},
	})
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	s := New(logger, ren, nil)
	s.mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}

	panicLine := ""
	for line := range strings.SplitSeq(buf.String(), "\n") {
		if strings.Contains(line, "recovered panic") {
			panicLine = line
			break
		}
	}
	if panicLine == "" {
		t.Fatalf("no recovered-panic log line:\n%s", buf.String())
	}

	want := rec.Header().Get("X-Request-Id")
	if want == "" {
		t.Fatal("X-Request-Id header missing")
	}
	if !strings.Contains(panicLine, "request_id="+want) {
		t.Errorf("panic log request_id does not match %q:\n%s", want, panicLine)
	}
}
