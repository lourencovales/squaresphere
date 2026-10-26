package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// composeCSSSection returns the served stylesheet's compose section: from its
// surface banner up to the next banner. Bounding it keeps an assertion from
// passing on a rule that lives in a neighbouring surface.
func composeCSSSection(t *testing.T, css string) string {
	t.Helper()
	banner := strings.Index(css, "/* == surface: compose == */")
	if banner < 0 {
		t.Fatalf("app.css has no /* == surface: compose == */ banner")
	}
	section := css[banner:]
	if next := strings.Index(section[1:], "/* == "); next >= 0 {
		section = section[:next+1]
	}
	return section
}

// TestAppCSSStylesComposeSurface proves the stylesheet carries the v1.3 compose
// section: the label/field grid, the full-width subject and 40vh message box,
// the attachment control with its file-selector button, and the compact file
// list the script fills.
func TestAppCSSStylesComposeSurface(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()
	section := composeCSSSection(t, css)

	// The section belongs beside the compose rules, never appended after the
	// last surface: an end-of-file block is what parallel lanes cannot merge.
	if shell := strings.Index(css, "/* == mobile shell == */"); shell >= 0 && strings.Index(css, "/* == surface: compose == */") > shell {
		t.Errorf("compose section sits after /* == mobile shell == */; it belongs with the surface rules, not at end of file")
	}

	for _, want := range []string{
		".compose-grid",
		"grid-template-columns",
		".compose-field-wide",
		"min-height: 40vh",
		".compose-file-control",
		"::file-selector-button",
		".compose-file-list",
		".compose-file-count",
		".btn-secondary",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("compose section missing %q", want)
		}
	}

	control := composeCSSRule(t, section, ".compose-file-control {")
	for _, want := range []string{"var(--surface-muted)", "var(--border-control)", "var(--radius)"} {
		if !strings.Contains(control, want) {
			t.Errorf("attachment control rule missing %q:\n%s", want, control)
		}
	}

	// Save draft comes first in the markup so implicit submission saves rather
	// than sends, and the row lays the two out left to right without reordering
	// them: a visual override would put focus order and reading order at odds.
	actions := composeCSSRule(t, section, ".compose-actions {")
	if !strings.Contains(actions, "display: flex") {
		t.Errorf("compose actions row is not a flex row:\n%s", actions)
	}
	if !strings.Contains(actions, "gap:") {
		t.Errorf("compose actions row has no gap between the buttons:\n%s", actions)
	}
	if strings.Contains(section, ".compose-actions .btn-primary {") {
		t.Error("compose section still overrides the action order; the row should follow document order")
	}
}

// composeCSSRule returns the declarations of the first rule whose selector text
// is selector.
func composeCSSRule(t *testing.T, css, selector string) string {
	t.Helper()
	at := strings.Index(css, selector)
	if at < 0 {
		t.Fatalf("stylesheet has no %q rule", selector)
	}
	rule := css[at:]
	if end := strings.Index(rule, "}"); end >= 0 {
		rule = rule[:end]
	}
	return rule
}

// TestComposeScriptRendersChosenFileNames proves the compose script owns the
// file-list rendering: it listens for change on the attachment input, builds
// list rows from the chosen files' names, and assembles them as DOM nodes
// rather than markup strings.
func TestComposeScriptRendersChosenFileNames(t *testing.T) {
	rec := get(t, "/static/compose.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	js := rec.Body.String()

	for _, want := range []string{
		`"[data-compose-files]"`,
		`"[data-compose-file-list]"`,
		`"change"`,
		`createElement("li")`,
		`file.name`,
		`files.length > 1`,
		`replaceChildren`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("compose.js missing %q", want)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("compose.js builds the file list with innerHTML; construct DOM nodes instead")
	}
	// The form is swapped into #mail-pane after the script loads, so the handler
	// is delegated from the document rather than bound to the input.
	if !strings.Contains(js, `document.addEventListener("change"`) {
		t.Error("compose.js does not delegate the change handler from the document")
	}
}

// TestComposeScriptIsServedNotInlined proves the compose behaviour lives in the
// served script the layout loads on every page, not in an inline block the CSP
// would have to relax.
func TestComposeScriptIsServedNotInlined(t *testing.T) {
	page := get(t, "/login")
	if page.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", page.Code)
	}
	if !strings.Contains(page.Body.String(), `src="/static/compose.js"`) {
		t.Error("the layout does not load /static/compose.js")
	}
}
