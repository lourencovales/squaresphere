package web_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/web"
)

// fixtureTemplates is a minimal layout plus a few page fragments, so the render
// tests pin the fragment-vs-layout behaviour and the shell's chrome decision
// rather than the shipped markup. The fragments carry the real page names
// because which chrome a page gets is keyed by fragment name until tickets 04-08
// hand the renderer each route's own shell.
func fixtureTemplates() fs.FS {
	return fstest.MapFS{
		"base.html": {Data: []byte(`{{define "base"}}<!doctype html><html><body>` +
			`mode={{.Mode}} bar={{if .Chrome.Bar}}yes{{else}}no{{end}}` +
			` footer={{if .Chrome.Footer}}yes{{else}}no{{end}} pane={{.Pane}}` +
			`</body></html>{{end}}`)},
		"partials/pages.html": {Data: []byte(strings.Join([]string{
			`{{define "greeting"}}<p>hello {{.}}</p>{{end}}`,
			`{{define "mail"}}<p>mail</p>{{end}}`,
			`{{define "calendar"}}<p>calendar</p>{{end}}`,
			`{{define "login"}}<p>sign in</p>{{end}}`,
			`{{define "leave"}}<p>leaving</p>{{end}}`,
			`{{define "error"}}<p>broken</p>{{end}}`,
		}, ""))},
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

// realTemplates is the layout and the fragments the binary serves.
func realTemplates(t *testing.T) fs.FS {
	t.Helper()
	return squaresphere.Templates()
}

// render drives the renderer for one request and returns the body.
func render(t *testing.T, ren *web.Renderer, req *http.Request, name string, data any) string {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := ren.Render(rec, req, name, data); err != nil {
		t.Fatalf("Render: %v", err)
	}
	return rec.Body.String()
}

func TestRenderWrapsTheFragmentInTheWholeLayout(t *testing.T) {
	ren := newRenderer(t)

	body := render(t, ren, httptest.NewRequest(http.MethodGet, "/login", nil), "greeting", "world")

	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("full page is missing the layout doctype: %q", body)
	}
	if !strings.Contains(body, "pane=<p>hello world</p>") {
		t.Errorf("full page does not carry the fragment as the shell's pane: %q", body)
	}
}

func TestRenderSetsTheContentType(t *testing.T) {
	ren := newRenderer(t)
	rec := httptest.NewRecorder()
	if err := ren.Render(rec, httptest.NewRequest(http.MethodGet, "/login", nil), "greeting", "world"); err != nil {
		t.Fatalf("Render: %v", err)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", ct)
	}
}

// TestTheShellStatesTheChromeEachPageGets is the model ticket 03 put in place of
// the layout's two per-name tables: a page names a mode and says which chrome
// the layout owes it, and "no chrome" is one of those statements rather than an
// empty field the layout reads as an absence.
func TestTheShellStatesTheChromeEachPageGets(t *testing.T) {
	ren := newRenderer(t)
	for _, tc := range []struct {
		name string
		want string
	}{
		// A surface of the app: its mode, the bar that marks it current, the
		// footer that reports the mailbox behind it.
		{"mail", "mode=mail bar=yes footer=yes pane=<p>mail</p>"},
		{"calendar", "mode=calendar bar=yes footer=yes pane=<p>calendar</p>"},
		// The pages with no mailbox and no mode of their own state ChromeNone,
		// so the layout draws neither bar nor footer around them.
		{"login", "mode= bar=no footer=no pane=<p>sign in</p>"},
		{"leave", "mode= bar=no footer=no pane=<p>leaving</p>"},
		{"error", "mode= bar=no footer=no pane=<p>broken</p>"},
		// A surface's own content fragment: a mailbox behind it (the footer) but
		// no mode of its own to name in the bar, until tickets 04-08 put it in
		// the shell it belongs to.
		{"greeting", "mode= bar=no footer=yes pane=<p>hello world</p>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := render(t, ren, httptest.NewRequest(http.MethodGet, "/", nil), tc.name, "world")
			if !strings.Contains(body, tc.want) {
				t.Errorf("page %q rendered %q, want it to contain %q", tc.name, body, tc.want)
			}
		})
	}
}

// TestTheLayoutDrawsTheChromeTheShellStates proves the layout itself, parsed
// from the templates the binary serves: the bar and the footer exist because the
// shell asked for them, in the place the composition invariant fixes them.
func TestTheLayoutDrawsTheChromeTheShellStates(t *testing.T) {
	templates, err := web.ParseTemplates(realTemplates(t))
	if err != nil {
		t.Fatalf("ParseTemplates: %v", err)
	}
	for _, tc := range []struct {
		name       string
		chrome     web.Chrome
		mode       web.Mode
		wantBar    bool
		wantFooter bool
	}{
		{"full", web.ChromeFull, web.ModeMail, true, true},
		{"footer only", web.ChromeFooter, "", false, true},
		{"none", web.ChromeNone, "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out strings.Builder
			shell := web.Shell{Mode: tc.mode, Chrome: tc.chrome, Pane: "<p>pane</p>"}
			if err := templates.ExecuteTemplate(&out, "base", shell); err != nil {
				t.Fatalf("execute the layout: %v", err)
			}
			body := out.String()
			if got := strings.Contains(body, `<header class="app-bar">`); got != tc.wantBar {
				t.Errorf("app bar drawn = %t, want %t:\n%s", got, tc.wantBar, body)
			}
			if got := strings.Contains(body, `<footer class="app-footer">`); got != tc.wantFooter {
				t.Errorf("status footer drawn = %t, want %t:\n%s", got, tc.wantFooter, body)
			}
			// Whatever the chrome, it is the layout's one document.
			for _, want := range []string{"<!doctype html>", `class="skip-link"`, `id="main"`, "<p>pane</p>"} {
				if !strings.Contains(body, want) {
					t.Errorf("the page is not the layout's document (missing %q):\n%s", want, body)
				}
			}
			if tc.wantBar {
				if want := `<a href="/mail" aria-current="page">Mail</a>`; tc.mode == web.ModeMail && !strings.Contains(body, want) {
					t.Errorf("the bar does not mark the shell's mode current:\n%s", body)
				}
			}
		})
	}
}

// TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted pins the
// transition seam of one composition: a request carrying HX-Request is answered
// with the region alone, exactly as before. Tickets 04-08 convert each route to
// render the one document and add hx-select to the swap sites; deleting this
// branch first would insert a whole document inside the page.
func TestAnHTMXRequestStillGetsTheFragmentUntilTheRoutesAreConverted(t *testing.T) {
	ren := newRenderer(t)
	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.Header.Set("HX-Request", "true")

	body := render(t, ren, req, "greeting", "world")

	if want := "<p>hello world</p>"; body != want {
		t.Errorf("an htmx request got %q, want the fragment %q", body, want)
	}
	if strings.Contains(body, "<!doctype") {
		t.Errorf("an htmx request was answered with a whole document: %q", body)
	}
}

func TestRenderIgnoresNonTrueHTMXHeader(t *testing.T) {
	ren := newRenderer(t)
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Header.Set("HX-Request", "false")

	body := render(t, ren, req, "greeting", "world")

	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("HX-Request: false did not get the full layout: %q", body)
	}
	if !strings.Contains(body, "pane=<p>hello world</p>") {
		t.Errorf("full page does not carry the fragment: %q", body)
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

// TestIsHTMXKeysOnTheHTMXHeaderAlone pins the deleted special case: the restore
// header changes nothing, because a restore is not a fragment request.
func TestIsHTMXKeysOnTheHTMXHeaderAlone(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/mail", nil)
	r.Header.Set("HX-Request", "true")
	r.Header.Set("HX-History-Restore-Request", "true")
	if !web.IsHTMX(r) {
		t.Error("IsHTMX(HX-Request: true) = false, want true: the restore header is not consulted")
	}
}

// TestAHistoryRestoreIsAnsweredWithTheWholePage pins what a browser's own
// restore receives. htmx replaces the document body with the response, so the
// response must be a page; and because a measured restore sends
// Hx-History-Restore-Request with no HX-Request (v2.0 ticket 02), a plain GET's
// rule answers it — no special case is needed to keep this true.
func TestAHistoryRestoreIsAnsweredWithTheWholePage(t *testing.T) {
	ren := newRenderer(t)
	req := httptest.NewRequest(http.MethodGet, "/mail", nil)
	req.Header.Set("HX-History-Restore-Request", "true")

	body := render(t, ren, req, "greeting", "world")

	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("history restore did not get the full layout: %q", body)
	}
	if !strings.Contains(body, "pane=<p>hello world</p>") {
		t.Errorf("full page does not carry the fragment: %q", body)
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
