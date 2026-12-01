package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSDeclaresAttentionInBothThemes proves the attention token — the
// second chroma role ADR-0018 adds for starred/flagged state, distinct from the
// action accent and from the focus ring's everforest yellow — is declared once
// per palette, so a glyph inked with it reads the same role in either theme.
// Parcel's amber (#D9A400), fitted: dark uses it as-is (5.5:1 on the surface),
// light darkens it to #A35B00 (4.8:1 on the surface, 4.5:1 on the workspace).
func TestAppCSSDeclaresAttentionInBothThemes(t *testing.T) {
	css := servedStylesheet(t)
	light := cssRule(t, css, ":root")
	dark := cssRule(t, css, "  :root")
	for sel, want := range map[string]string{
		"light": "--attention: #a35b00",
		"dark":  "--attention: #d9a400",
	} {
		rule := light
		if sel == "dark" {
			rule = dark
		}
		if !strings.Contains(rule, want) {
			t.Errorf("the %s palette does not declare the attention role; missing %q:\n%s", sel, want, rule)
		}
	}
}

// TestAppCSSDeclaresTheGlyphSlot proves the reserved glyph-slot width
// (ADR-0018) is declared once, as geometry rather than colour, so a state
// glyph's appearance never shifts the text beside it.
func TestAppCSSDeclaresTheGlyphSlot(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ":root")
	if !strings.Contains(rule, "--glyph-slot: 1.25rem") {
		t.Errorf("the root grammar does not declare the glyph slot; missing --glyph-slot:\n%s", rule)
	}
}

// TestAppCSSDeclaresQuoteDepthRampInBothThemes proves each of the three quote
// depths carries its own bar hue, theme-paired: blue, green, red — everforest
// literals in dark, the fitted light accents where a literal would fail — so
// the reader's nesting depth is told by colour before a word is read. Bars are
// meaningful graphics (WCAG 1.4.11), so every pair must clear 3:1 on its
// surface; the measured figures live in ADR-0018.
func TestAppCSSDeclaresQuoteDepthRampInBothThemes(t *testing.T) {
	css := servedStylesheet(t)
	light := cssRule(t, css, ":root")
	dark := cssRule(t, css, "  :root")
	pairs := []struct {
		name        string
		light, dark string
	}{
		{"--quote-1-bar", "#1177a6", "#7fbbb3"},
		{"--quote-2-bar", "#668c3a", "#a7c080"},
		{"--quote-3-bar", "#d22e33", "#e67e80"},
	}
	for _, p := range pairs {
		for sel, want := range map[string]string{
			"light": p.light,
			"dark":  p.dark,
		} {
			rule := light
			if sel == "dark" {
				rule = dark
			}
			if !strings.Contains(rule, p.name+": "+want) {
				t.Errorf("the %s palette's %s is not the expected hue; missing %q", sel, p.name, want)
			}
		}
	}
}
