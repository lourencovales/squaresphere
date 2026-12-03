package server_test

import (
	"strconv"
	"strings"
	"testing"
)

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

	// The fieldset names the shared .panel class for its paint; what is left on
	// the surface rule is the one measure and the inset its legend needs. The
	// measure is asserted as the token's name, not its value: the value is pinned
	// once on :root by TestAppCSSRootDeclarationsAreInventoried, so restating
	// `30rem` here would test the spelling rather than the coupling: what must
	// hold is that the section's width is the form measure its fields use, so the
	// two cannot drift apart when the measure moves.
	fieldset := cssRule(t, css, ".settings fieldset")
	for _, want := range []string{"max-width: var(--measure-form)", "padding:"} {
		if !strings.Contains(fieldset, want) {
			t.Errorf(".settings fieldset is missing %q:\n%s", want, fieldset)
		}
	}
	for _, banned := range []string{"background:", "border:", "border-radius:"} {
		if strings.Contains(fieldset, banned) {
			t.Errorf(".settings fieldset restates the %q the shared .panel rule owns:\n%s", banned, fieldset)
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

	// The docked Save sits above the viewport's bottom edge, which is where a
	// focus scroll would otherwise leave a field. Every settings field carries
	// more than the dock's height as scroll margin, so it comes to rest clear of
	// it. The rule is scoped to .settings so the login panel, which uses the same
	// .field row, keeps the default scroll behaviour.
	fields := cssRule(t, css, ".settings .field")
	if !strings.Contains(fields, "scroll-margin-bottom:") {
		t.Errorf(".settings .field has no scroll-margin-bottom, so a focused field can rest under the sticky Save:\n%s", fields)
	}
	margin, ok := cssPropertyLength(t, css, fields, "scroll-margin-bottom:")
	if !ok {
		t.Errorf(".settings .field has no rem scroll-margin-bottom to compare with the dock:\n%s", fields)
	}
	offset, ok := cssPropertyLength(t, css, save, "bottom:")
	if !ok {
		t.Errorf(".settings-save has no rem sticky offset to compare with the field's scroll margin:\n%s", save)
	}
	if margin <= offset {
		t.Errorf(".settings .field scroll-margin-bottom %grem does not clear the Save's sticky offset %grem; the field can still rest under the dock", margin, offset)
	}
}

// cssPropertyLength returns the rem value a rule states for prop, resolving a
// spacing-ladder token to the rung :root declares. After the spacing pass a rule
// may name `var(--space-2)` where it used to restate `0.5rem`, and the
// comparison below is about the two numbers rather than their spelling — so a
// rung is read through to its value instead of being treated as unparseable.
func cssPropertyLength(t *testing.T, css, block, prop string) (float64, bool) {
	t.Helper()
	token, ok := cssVarAfter(block, prop)
	if !ok {
		return cssLengthAfter(t, block, prop)
	}
	i := strings.Index(css, token+":")
	if i < 0 {
		return 0, false
	}
	rest, _, _ := strings.Cut(css[i+len(token)+1:], ";")
	length, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(rest), "rem"), 64)
	if err != nil {
		return 0, false
	}
	return length, true
}

// cssVarAfter returns the custom property a declaration refers to — "--space-2"
// for `bottom: var(--space-2);` — so a caller can resolve it.
func cssVarAfter(block, prop string) (string, bool) {
	i := strings.Index(block, prop)
	if i < 0 {
		return "", false
	}
	value := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(block[i+len(prop):]), ";"))
	token, opened := strings.CutPrefix(value, "var(")
	token, closed := strings.CutSuffix(token, ")")
	if !opened || !closed {
		return "", false
	}
	return token, true
}

// cssLengthAfter returns the rem length declared for prop in a rule block, so a
// test can compare two offsets without pinning an exact value. A missing or
// non-rem declaration is a failure: the comparison silently passing because a
// value stopped parsing would hide exactly the regression this guards.
func cssLengthAfter(t *testing.T, block, prop string) (float64, bool) {
	t.Helper()
	i := strings.Index(block, prop)
	if i < 0 {
		return 0, false
	}
	value := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(block[i+len(prop):]), ";"))
	if !strings.HasSuffix(value, "rem") {
		return 0, false
	}
	length, err := strconv.ParseFloat(strings.TrimSuffix(value, "rem"), 64)
	if err != nil {
		return 0, false
	}
	return length, true
}
