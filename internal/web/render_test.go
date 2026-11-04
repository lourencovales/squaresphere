package web_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// fixtureTemplates is a minimal layout plus one fragment, so the render tests
// pin the fragment-vs-layout behaviour rather than the shipped markup.
func fixtureTemplates() fs.FS {
	return fstest.MapFS{
		"base.html":              {Data: []byte(`{{define "base"}}<!doctype html><html><body>{{.Body}}</body></html>{{end}}`)},
		"partials/greeting.html": {Data: []byte(`{{define "greeting"}}<p>hello {{.}}</p>{{end}}`)},
	}
}

func newRenderer(t *testing.T) *web.Renderer {
	t.Helper()
	ren, err := web.New(fixtureTemplates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	return ren
}

func TestRenderWrapsFragmentInFullLayout(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)

	if err := ren.Render(rec, req, "greeting", "world"); err != nil {
		t.Fatalf("Render: %v", err)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full page is missing the layout doctype: %q", body)
	}
	if !strings.Contains(body, "<p>hello world</p>") {
		t.Errorf("full page is missing the fragment: %q", body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
	}
}

func TestRenderReturnsFragmentForHTMXRequest(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Header.Set("HX-Request", "true")

	if err := ren.Render(rec, req, "greeting", "world"); err != nil {
		t.Fatalf("Render: %v", err)
	}

	if got, want := rec.Body.String(), "<p>hello world</p>"; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
}

func TestRenderIgnoresNonTrueHTMXHeader(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Header.Set("HX-Request", "false")

	if err := ren.Render(rec, req, "greeting", "world"); err != nil {
		t.Fatalf("Render: %v", err)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("HX-Request: false did not get the full layout: %q", body)
	}
	if !strings.Contains(body, "<p>hello world</p>") {
		t.Errorf("full page is missing the fragment: %q", body)
	}
}

func TestRenderStatusUsesGivenStatus(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/boom", nil)

	if err := ren.RenderStatus(rec, req, http.StatusInternalServerError, "greeting", "world"); err != nil {
		t.Fatalf("RenderStatus: %v", err)
	}
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestRenderUnknownTemplateReturnsError(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/login", nil)

	if err := ren.Render(rec, req, "missing", nil); err == nil {
		t.Fatal("Render of an unknown template returned a nil error")
	}
}

func TestIsHTMXDetectsHeader(t *testing.T) {
	plain := httptest.NewRequest(http.MethodGet, "/", nil)
	if web.IsHTMX(plain) {
		t.Error("IsHTMX(request without HX-Request) = true, want false")
	}

	for _, value := range []string{"false", "", "yes"} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("HX-Request", value)
		if web.IsHTMX(r) {
			t.Errorf("IsHTMX(HX-Request: %q) = true, want false", value)
		}
	}

	htmx := httptest.NewRequest(http.MethodGet, "/", nil)
	htmx.Header.Set("HX-Request", "true")
	if !web.IsHTMX(htmx) {
		t.Error("IsHTMX(request with HX-Request: true) = false, want true")
	}
}

// TestHistoryRestoreGetsTheFullPage proves an htmx history restore is answered
// with the whole page. htmx sets HX-Request on the restore request too, but it
// swaps the document body rather than a fragment target, so a fragment answer
// would replace the body with a bare partial.
func TestHistoryRestoreGetsTheFullPage(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-History-Restore-Request", "true")

	if err := ren.Render(rec, req, "greeting", "world"); err != nil {
		t.Fatalf("Render: %v", err)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("history restore did not get the full layout: %q", body)
	}
	if !strings.Contains(body, "<p>hello world</p>") {
		t.Errorf("full page is missing the fragment: %q", body)
	}
}

// TestHistoryRestoreIsNotAnHTMXSwap pins the predicate the handlers branch on:
// the restore request is not a fragment request.
func TestHistoryRestoreIsNotAnHTMXSwap(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-History-Restore-Request", "true")

	if web.IsHTMX(req) {
		t.Error("IsHTMX(history restore) = true, want false")
	}
}

// TestFragmentRendersWithoutTheLayout proves the embedding path: a shell that
// composes another surface into a pane needs that surface's markup alone, not a
// second document inside the first.
func TestFragmentRendersWithoutTheLayout(t *testing.T) {
	ren := newRenderer(t)

	got, err := ren.Fragment("greeting", "world")
	if err != nil {
		t.Fatalf("Fragment: %v", err)
	}
	if want := "<p>hello world</p>"; string(got) != want {
		t.Errorf("Fragment = %q, want %q", got, want)
	}
	if strings.Contains(string(got), "<!doctype") {
		t.Errorf("Fragment wrapped the fragment in the layout: %q", got)
	}
}

// TestFragmentUnknownTemplateReturnsError proves a typo is an error the caller
// can fall back from, not half-written markup.
func TestFragmentUnknownTemplateReturnsError(t *testing.T) {
	ren := newRenderer(t)

	got, err := ren.Fragment("no-such-template", nil)
	if err == nil {
		t.Fatalf("Fragment(unknown) returned %q, want an error", got)
	}
	if got != "" {
		t.Errorf("Fragment(unknown) returned markup alongside the error: %q", got)
	}
}
