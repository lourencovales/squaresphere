package server_test

import (
	"net/http"
	"strings"
	"testing"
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

// TestAppCSSKeepsTheShortcutTableLegible proves the shortcut table — which the
// help dialog renders on every page — keeps the cell rules that separate its
// rows, so the map is readable inside the dialog panel rather than a run of
// flush text.
func TestAppCSSKeepsTheShortcutTableLegible(t *testing.T) {
	css := servedStylesheet(t)
	if table := cssRule(t, css, ".shortcut-table th,\n.shortcut-table td"); !strings.Contains(table, "padding:") {
		t.Errorf(".shortcut-table cell rule lost its padding:\n%s", table)
	}
	if group := cssRule(t, css, ".shortcut-group th"); !strings.Contains(group, "font-weight:") {
		t.Errorf(".shortcut-group heading rule lost its weight:\n%s", group)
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
		".offline-banner":          "z-index: 100",
		// The message view's open action panel hangs over the body it covers,
		// so it takes the rung between the calendar grid's own 2 and the skip
		// link's 10: no dialog or the offline banner sits under it.
		".message-actions-more[open] > .message-actions-more-body": "z-index: 3",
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
