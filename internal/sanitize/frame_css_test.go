package sanitize

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestMessageDocumentCarriesTheFrameStylesheet pins the delivery seam for the
// message frame's chrome (v1.9 ticket 04). The frame is an opaque-origin
// sandbox="" srcdoc document whose own CSP allows inline styles and nothing
// else, so static/app.css can never be linked into it: the sanitizer injects one
// inline <style> element instead, the same way it already injects the CSP meta.
// The policy meta must stay ahead of it, because a meta policy governs the
// document from the position it appears at.
func TestMessageDocumentCarriesTheFrameStylesheet(t *testing.T) {
	body := "<html><head></head><body><blockquote>quoted</blockquote><p>reply</p></body></html>"
	doc := MessageDocument(body, MessageScopeCSP("https://mail.example.test", false), "")

	styleAt := strings.Index(doc, "<style>")
	if styleAt < 0 {
		t.Fatalf("the frame document carries no <style> element:\n%s", doc)
	}
	metaAt := strings.Index(doc, `http-equiv="Content-Security-Policy"`)
	if metaAt < 0 || metaAt > styleAt {
		t.Errorf("the CSP meta is missing or follows the stylesheet (meta at %d, style at %d):\n%s", metaAt, styleAt, doc)
	}

	// The stylesheet is the package's own, unescaped CSS: a frame that received
	// entity-escaped braces would carry a dead sheet.
	for _, want := range []string{
		"<style>/* The message frame",
		"blockquote blockquote blockquote {",
		"border-left: 4px solid var(--quote-1-bar) !important;",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the frame stylesheet is missing %q:\n%s", want, doc)
		}
	}

	// The message itself is untouched: injecting chrome must not rewrite the
	// sanitized body the frame renders.
	for _, want := range []string{"<blockquote>quoted</blockquote>", "<p>reply</p>"} {
		if !strings.Contains(doc, want) {
			t.Errorf("the sanitized body lost %q:\n%s", want, doc)
		}
	}
}

// TestFrameStylesheetEncodesTheDepthRamp pins the ADR-0018 ramp as the frame
// sheet writes it: indent, a 4px bar, a 10% tint and square corners per level,
// the deepest band repeating past the third, and the ink stepping one tone per
// level. The chrome declarations carry !important so a sender's own inline
// styles on its quoted block cannot defeat the reader's structure cue; the ink
// step deliberately does not, because it is best-effort against ink the message
// controls.
func TestFrameStylesheetEncodesTheDepthRamp(t *testing.T) {
	css := messageFrameCSS

	base := cssRuleBody(t, css, "blockquote")
	for _, want := range []string{
		"border-left: 4px solid var(--quote-1-bar) !important;",
		"padding-left: 0.75rem !important;",
		"background-color: color-mix(in srgb, var(--quote-1-bar) 10%, transparent) !important;",
		"border-radius: 0 !important;",
		"color: color-mix(in srgb, currentColor 85%, transparent);",
	} {
		if !strings.Contains(base, want) {
			t.Errorf("the level-1 quote rule is missing %q:\n%s", want, base)
		}
	}

	for _, tc := range []struct{ selector, bar string }{
		{"blockquote blockquote", "--quote-2-bar"},
		{"blockquote blockquote blockquote", "--quote-3-bar"},
	} {
		rule := cssRuleBody(t, css, tc.selector)
		for _, want := range []string{
			"border-left-color: var(" + tc.bar + ") !important;",
			"background-color: color-mix(in srgb, var(" + tc.bar + ") 10%, transparent) !important;",
		} {
			if !strings.Contains(rule, want) {
				t.Errorf("%s is missing %q:\n%s", tc.selector, want, rule)
			}
		}
	}

	// Past the third level the ramp repeats the deepest band — the three rules
	// above already match every deeper blockquote — and the ink stops stepping,
	// since each step is a mix of the parent's ink and would otherwise compound.
	deepest := cssRuleBody(t, css, "blockquote blockquote blockquote blockquote")
	if !strings.Contains(deepest, "color: inherit;") {
		t.Errorf("the fourth-level rule does not repeat the deepest ink tone:\n%s", deepest)
	}
	if strings.Contains(deepest, "--quote-") {
		t.Errorf("the fourth-level rule introduces a fourth band:\n%s", deepest)
	}
}

// quoteRamp reads the three --quote-N-bar values a stylesheet declares for one
// theme. Both static/app.css and the frame stylesheet declare the light ramp on
// the top-level :root and the dark ramp inside the prefers-color-scheme block,
// so one reader serves both.
func quoteRamp(t *testing.T, sheet, theme string) map[string]string {
	t.Helper()
	rest := sheet
	if theme == "dark" {
		dark := strings.Index(sheet, "@media (prefers-color-scheme: dark)")
		if dark < 0 {
			t.Fatalf("the sheet has no dark palette block")
		}
		rest = sheet[dark:]
	} else if dark := strings.Index(sheet, "@media (prefers-color-scheme: dark)"); dark >= 0 {
		rest = sheet[:dark]
	}
	decl := regexp.MustCompile(`--(quote-\d-bar):\s*(#[0-9a-fA-F]{6})`)
	ramp := make(map[string]string)
	for _, m := range decl.FindAllStringSubmatch(rest, -1) {
		ramp[m[1]] = strings.ToLower(m[2])
	}
	if len(ramp) != 3 {
		t.Fatalf("%s ramp declares %d bands, want 3: %v", theme, len(ramp), ramp)
	}
	return ramp
}

// TestFrameQuoteRampMatchesAppCSS keeps the frame stylesheet's ramp from
// drifting: the two scopes are separate stylesheets by necessity (ADR-0005), and
// the frame is the one place a copy of a token can go unnoticed. A palette change
// in static/app.css must reach the frame sheet too.
func TestFrameQuoteRampMatchesAppCSS(t *testing.T) {
	appCSS, err := os.ReadFile("../../static/app.css")
	if err != nil {
		t.Fatalf("read static/app.css: %v", err)
	}
	for _, theme := range []string{"light", "dark"} {
		want := quoteRamp(t, string(appCSS), theme)
		got := quoteRamp(t, messageFrameCSS, theme)
		for _, band := range slices.Sorted(slices.Values([]string{"quote-1-bar", "quote-2-bar", "quote-3-bar"})) {
			if got[band] != want[band] {
				t.Errorf("%s %s = %s in the frame sheet, %s in app.css", theme, band, got[band], want[band])
			}
		}
	}
}

// cssRuleBody returns the declarations of the first rule whose selector is
// exactly selector, matched on the selector plus its opening brace so a more
// specific selector never answers for a less specific one.
func cssRuleBody(t *testing.T, css, selector string) string {
	t.Helper()
	marker := "\n" + selector + " {\n"
	i := strings.Index(css, marker)
	if i < 0 {
		t.Fatalf("the frame stylesheet has no %q rule:\n%s", selector, css)
	}
	body := css[i+len(marker):]
	end := strings.Index(body, "\n}")
	if end < 0 {
		t.Fatalf("the %q rule is not terminated", selector)
	}
	return body[:end]
}
