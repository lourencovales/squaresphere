package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSSearchMatchIsAccentInkWithoutBackground pins the colour half of
// v1.9 ticket 06: a matched stretch is the accent ink inside the row's own text
// — parcel's "matches are coloured, not highlighted" (§4.2) — not the UA's
// yellow <mark> fill. The element stays (it is the semantic one screen readers
// announce), so every piece of the UA's chrome is overridden here.
func TestAppCSSSearchMatchIsAccentInkWithoutBackground(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".search-match")
	for _, want := range []string{
		"color: var(--accent)",
		"background: none",
		"text-decoration: none",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".search-match rule missing %q:\n%s", want, rule)
		}
	}
	if strings.Contains(rule, "font-weight") {
		t.Errorf(".search-match changes the weight; a match keeps the row's weight:\n%s", rule)
	}
}
