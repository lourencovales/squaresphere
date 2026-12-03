package server_test

import (
	"slices"
	"strings"
	"testing"
)

// statusSurfaces are the surface classes that restated an ink and a weight the
// status primitives now own. They keep their names because the surface still
// needs them for layout and because tests and scripts key on them; what they no
// longer do is paint the family's ink a second time, in a second place, where it
// can drift.
var statusSurfaces = []string{
	".message-error",
	".search-error",
	".settings-error",
	".settings-field-error",
	".contacts-error",
	".filters-error",
	".calendar-error",
	".settings-saved",
	".contacts-notice",
	".filters-notice",
	".calendar-notice",
	".filters-warning",
	".calendar-warning",
}

// TestAppCSSStatusPrimitivesHoldTheFamiliesInkAndWeight proves the three
// primitives state the ink and weight each surface used to restate — the pairs
// are asserted, not assumed: an error takes the danger ink at the emphasis
// weight, a success the accent the four surfaces already shared, and a warning
// the advisory tone, which is `--text-muted` because the palette has no warning
// token and `--focus` belongs to the ring alone.
func TestAppCSSStatusPrimitivesHoldTheFamiliesInkAndWeight(t *testing.T) {
	css := servedStylesheet(t)

	if !strings.Contains(css, "/* == shared: the status line == */") {
		t.Fatal("app.css has no /* == shared: the status line == */ banner, so the primitives have no home")
	}

	base := cssRule(t, css, ".status")
	if weight := strings.TrimSuffix(cssValue(t, base, "font-weight"), ";"); weight != "600" {
		t.Errorf(".status states font-weight %q, want 600: a status is emphasised", weight)
	}

	for _, want := range []struct {
		selector string
		ink      string
		weight   string
	}{
		{selector: ".status-error", ink: "--danger", weight: "600"},
		{selector: ".status-success", ink: "--accent", weight: "normal"},
		{selector: ".status-warning", ink: "--text-muted", weight: "normal"},
	} {
		rule := cssRule(t, css, want.selector)
		if ink := tokenIn(t, rule, "color"); ink != want.ink {
			t.Errorf("%s states color %s, want %s", want.selector, ink, want.ink)
		}
		weight := strings.TrimSuffix(cssValue(t, base, "font-weight"), ";")
		if strings.Contains(rule, "font-weight:") {
			weight = strings.TrimSuffix(cssValue(t, rule, "font-weight"), ";")
		}
		if weight != want.weight {
			t.Errorf("%s computes font-weight %q, want %q", want.selector, weight, want.weight)
		}
	}
}

// TestAppCSSStatusSurfacesDoNotRestateTheFamilysInk proves the deduplication is
// real: a surface class may still lay a status line out, but the ink and the
// weight are the primitive's business, so no surface rule states a colour.
// Without this, the primitives would be a fourth copy of the same three colours
// rather than the one place they are decided.
func TestAppCSSStatusSurfacesDoNotRestateTheFamilysInk(t *testing.T) {
	css := servedStylesheet(t)
	for _, decl := range cssDeclarations(css) {
		if decl.property != "color" && decl.property != "font-weight" {
			continue
		}
		for _, surface := range statusSurfaces {
			if !slices.Contains(strings.Split(decl.selector, ","), surface) {
				continue
			}
			t.Errorf("%s still states %s: %s; the status primitives own that, so the surface rule can drift from them",
				decl.selector, decl.property, decl.value)
		}
	}
}

// TestAppCSSWarningsAreAdvisories checks the calendar's warning message the way
// a reader meets it: not the ring's ink, and legible against the surface it is
// drawn on. The palette has no warning token, so the advisory takes the metadata
// tone the sheet's other advisories use, and the measurement is asserted rather
// than trusted. The ink is asserted on the primitive because that is now where
// the warning states it; the surface rules are checked for saying so themselves
// by the test above.
func TestAppCSSWarningsAreAdvisories(t *testing.T) {
	css := servedStylesheet(t)
	warning := cssRule(t, css, ".status-warning")
	if strings.Contains(warning, "--focus") {
		t.Errorf(".status-warning paints itself with the focus ring's yellow:\n%s", warning)
	}
	ink := tokenIn(t, warning, "color")
	assertContrast(t, css, ink, "--surface", 4.5)

	// The advisories the sheet already had use the same tone, so the warning is
	// not a second language for the same kind of message.
	for _, advisory := range []string{".filters-unavailable", ".calendar-unavailable"} {
		inked := slices.ContainsFunc(cssDeclarations(css), func(decl cssDeclaration) bool {
			return strings.Contains(decl.selector, advisory) && decl.property == "color" && decl.value == "var("+ink+")"
		})
		if !inked {
			t.Errorf("%s and .status-warning do not share one advisory ink", advisory)
		}
	}
}
