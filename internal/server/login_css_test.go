package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// servedStylesheet fetches the stylesheet the layout links, so these tests read
// the bytes a browser is served rather than the file on disk.
func servedStylesheet(t *testing.T) string {
	t.Helper()
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/app.css status = %d, want 200", rec.Code)
	}
	return rec.Body.String()
}

// cssRule returns the declaration block of the rule whose selector is exactly
// sel, so a test can assert what a rule says without depending on where in the
// sheet it sits.
func cssRule(t *testing.T, css, sel string) string {
	t.Helper()
	head := "\n" + sel + " {\n"
	start := strings.Index(css, head)
	if start < 0 {
		t.Fatalf("app.css has no %q rule", sel)
	}
	body := css[start+len(head):]
	end := strings.Index(body, "\n}")
	if end < 0 {
		t.Fatalf("app.css rule %q is not terminated", sel)
	}
	return body[:end]
}

// TestAppCSSGivesLoginAPanel proves the login surface is a panel in both
// palettes: the boundary and the surface are tokens, never a literal colour, so
// the field is not a border floating on the workspace background.
func TestAppCSSGivesLoginAPanel(t *testing.T) {
	css := servedStylesheet(t)
	if !strings.Contains(css, "/* == surface: login == */") {
		t.Fatal("app.css has no /* == surface: login == */ banner")
	}
	rule := cssRule(t, css, ".login")
	for _, want := range []string{
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
		"padding:",
		"max-width: min(26rem, 100% - 2rem)",
		"margin:",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".login rule missing %q:\n%s", want, rule)
		}
	}
}

// TestAppCSSLimitsProseMeasure proves prose is capped at a readable line length
// with an inset at phone width, and that the shortcut table keeps the row rules
// that make it legible inside the measure.
func TestAppCSSLimitsProseMeasure(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".help")
	if !strings.Contains(rule, "max-width: 72ch") {
		t.Errorf(".help rule does not cap the prose measure at 72ch:\n%s", rule)
	}
	if !strings.Contains(rule, "padding:") {
		t.Errorf(".help rule has no inset, so prose is flush against the window on a phone:\n%s", rule)
	}
	if table := cssRule(t, css, ".shortcut-table th,\n.shortcut-table td"); !strings.Contains(table, "padding:") {
		t.Errorf(".shortcut-table cell rule lost its padding:\n%s", table)
	}
}

// TestAppCSSDocumentsStackingOrder proves the z-index values carry one
// documented scale in the header comment instead of being unexplained magic
// numbers, and that adding the note changed no value.
func TestAppCSSDocumentsStackingOrder(t *testing.T) {
	css := servedStylesheet(t)
	note := strings.Index(css, "Stacking:")
	if note < 0 {
		t.Fatal("app.css has no stacking note in its header comment")
	}
	if root := strings.Index(css, ":root {"); note > root {
		t.Error("the stacking note is not in the header comment above :root")
	}
	levels := map[string]string{
		".skip-link:focus":         "z-index: 10",
		".hourgrid-day .cell-date": "z-index: 2",
		".grid-event.dragging":     "z-index: 5",
		".offline-banner":          "z-index: 100",
	}
	for sel, decl := range levels {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, decl) {
			t.Errorf("%s does not declare %q:\n%s", sel, decl, rule)
		}
	}
	if got := strings.Count(css, "z-index:"); got != len(levels) {
		t.Errorf("app.css declares %d z-index values, want the documented %d", got, len(levels))
	}
}

// shortcutRow mirrors the fields the help template reads from server.shortcut,
// so this package can render the shipped help markup without the unexported
// view model.
type shortcutRow struct {
	Keys   string
	Action string
	Group  string
}

// TestHelpPageRendersProseContainer proves the help page wraps its prose in the
// `.help` section the measure is declared on, with the shortcut table inside
// it, so the measure has one target and the table stays legible within it.
func TestHelpPageRendersProseContainer(t *testing.T) {
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/help", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	data := struct{ Shortcuts []shortcutRow }{
		Shortcuts: []shortcutRow{{Keys: "j", Action: "Select the next message in the list", Group: "Navigation"}},
	}
	if err := ren.Render(rec, req, "help", data); err != nil {
		t.Fatalf("render help: %v", err)
	}
	body := rec.Body.String()
	for _, want := range []string{`class="help"`, `aria-labelledby="help-title"`, `<table class="shortcut-table">`, "<kbd>j</kbd>"} {
		if !strings.Contains(body, want) {
			t.Errorf("help page missing %q:\n%s", want, body)
		}
	}
	section := strings.Index(body, `class="help"`)
	table := strings.Index(body, `<table class="shortcut-table">`)
	if section < 0 || table < 0 || section > table {
		t.Errorf("the shortcut table sits outside the prose container:\n%s", body)
	}
}
