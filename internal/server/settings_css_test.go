package server_test

import (
	"strings"
	"testing"
)

// cssRule returns the declaration block of the exact selector, failing when the
// served stylesheet has no such rule.
func cssRule(t *testing.T, css, selector string) string {
	t.Helper()
	_, after, ok := strings.Cut(css, selector+" {")
	if !ok {
		t.Fatalf("app.css has no %q rule", selector)
	}
	block, _, ok := strings.Cut(after, "}")
	if !ok {
		t.Fatalf("the %q rule is not brace-delimited", selector)
	}
	return block
}

// TestAppCSSSettingsSectionPanels proves the settings sections are drawn as
// panels with a real legend, and that the preferences Save sticks to the bottom
// of its section so a tall form keeps one reachable action per section.
func TestAppCSSSettingsSectionPanels(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()

	banner := strings.Index(css, "/* == surface: settings == */")
	if banner < 0 {
		t.Fatal("app.css has no /* == surface: settings == */ banner")
	}
	// The rules belong beside the existing settings rules, not appended at the
	// end of the file where a later surface would swallow them.
	if mobile := strings.Index(css, "/* == mobile shell == */"); mobile >= 0 && banner > mobile {
		t.Errorf("the settings banner sits at line offset %d, after the mobile shell section at %d; insert it beside the settings rules", banner, mobile)
	}

	fieldset := cssRule(t, css, ".settings fieldset")
	for _, want := range []string{"max-width: 30rem", "1px solid var(--border)", "border-radius: var(--radius)", "padding:"} {
		if !strings.Contains(fieldset, want) {
			t.Errorf(".settings fieldset is missing %q:\n%s", want, fieldset)
		}
	}

	if legend := cssRule(t, css, ".settings legend"); !strings.Contains(legend, "font-weight:") {
		t.Errorf(".settings legend is not styled as a heading:\n%s", legend)
	}

	save := cssRule(t, css, ".settings-save")
	if !strings.Contains(save, "position: sticky") {
		t.Errorf(".settings-save is not sticky:\n%s", save)
	}
	if !strings.Contains(save, "bottom:") {
		t.Errorf(".settings-save has no sticky offset:\n%s", save)
	}
}
