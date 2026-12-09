package sanitize

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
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
	doc := MessageDocument(body, MessageScopeCSP("https://mail.example.test", false), FrameOptions{})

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
		// The manual theme's override blocks (ADR-0032) follow the media query and
		// restate both palettes; the light override's values would win the
		// last-match-wins scan below. Cutting before them loses nothing: the sync
		// test proves each override equals the block it copies.
		if at := strings.Index(rest, ":root[data-theme="); at >= 0 {
			rest = rest[:at]
		}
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

// TestFrameDarkSurfaceLandsOnTheDarkBackground pins the two ends of a derived
// literal (ticket 27). The frame's dark rule cannot read app.css's tokens across
// the opaque-origin srcdoc boundary, so its background-color is a literal — but
// it is not a free one: it is the colour that, run through the rule's own
// filter, must come out as the dark palette's `--bg`. Inverting the light `--bg`
// instead trades a black seam for an olive one (measured, ticket 27: #f4f0d9 →
// #151100 against #232a2e), so the check recomputes the filter rather than
// comparing against a second hardcoded colour. A palette change on either side,
// or a change to the filter parameters, fails here and asks for both ends to be
// recomputed together — the same discipline as TestFrameQuoteRampMatchesAppCSS,
// applied to a value app.css never restates.
func TestFrameDarkSurfaceLandsOnTheDarkBackground(t *testing.T) {
	appCSS, err := os.ReadFile("../../static/app.css")
	if err != nil {
		t.Fatalf("read static/app.css: %v", err)
	}

	frameDark := dedent(cssMediaBlock(t, messageFrameCSS, "(prefers-color-scheme: dark)"))
	frameSurface := cssHexDeclaration(t, cssRuleBody(t, frameDark, "html[data-dark-mail]"), "background-color")

	appDark := dedent(cssMediaBlock(t, string(appCSS), "(prefers-color-scheme: dark)"))
	wantBG := cssHexDeclaration(t, cssRuleBody(t, appDark, ":root"), "--bg")

	got := invertThenHueRotate180(t, frameSurface)
	if got != wantBG {
		t.Errorf("the frame's dark surface %s filters to %s, not the dark palette's --bg %s: "+
			"recompute the pair — set html[data-dark-mail] background-color so that "+
			"invert(1) hue-rotate(180deg) of it equals app.css's dark --bg",
			frameSurface, got, wantBG)
	}
}

// cssHexDeclaration returns the #rrggbb literal body sets for one property,
// expanding a #rgb shorthand so both spellings of a colour name the same value.
// The property is matched at the start of a declaration, so `--bg` never answers
// for `--bg-hover` and `background-color` never answers for `background`.
func cssHexDeclaration(t *testing.T, body, property string) string {
	t.Helper()

	decl := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(property) + `:\s*#([0-9a-fA-F]{6}|[0-9a-fA-F]{3});`)
	m := decl.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no %s hex literal in:\n%s", property, body)
	}
	hex := strings.ToLower(m[1])
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	return "#" + hex
}

// invertThenHueRotate180 applies the frame's dark transform to one hex colour
// the way the engine does: channel-wise invert(1), then the hue-rotate(180deg)
// matrix from the filter-effects spec, both in sRGB, each channel clamped to
// the byte range.
func invertThenHueRotate180(t *testing.T, hex string) string {
	t.Helper()

	var rgb [3]float64
	for i := range rgb {
		v, err := strconv.ParseUint(hex[1+i*2:1+i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("parse %s: %v", hex, err)
		}
		rgb[i] = float64(255 - v)
	}

	// The 180° hue filter: cos(180°) = -1 and sin(180°) = 0 collapse the spec
	// matrix to these coefficients.
	matrix := [3][3]float64{
		{-0.574, 1.430, 0.144},
		{0.426, 0.430, 0.144},
		{0.426, 1.430, -0.856},
	}
	var out [3]byte
	for row := range out {
		v := matrix[row][0]*rgb[0] + matrix[row][1]*rgb[1] + matrix[row][2]*rgb[2]
		out[row] = byte(min(max(math.Round(v), 0), 255))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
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

// TestFrameStylesheetCarriesTheDarkTransform pins the dark-mail block (ticket
// 18) as the frame sheet writes it: one filter on the document's root, gated by
// the app's own prefers-color-scheme query and by the document's data-dark-mail
// marker, with the replaced elements re-inverted and print reset to the colours
// the message was sent in. The marker is the whole opt-out mechanism — a message
// that ships dark styling, a reader who turned the setting off and a per-message
// override to light all simply render a document without it — so no negated
// selector appears here.
func TestFrameStylesheetCarriesTheDarkTransform(t *testing.T) {
	dark := dedent(cssMediaBlock(t, messageFrameCSS, "(prefers-color-scheme: dark)"))

	root := cssRuleBody(t, dark, "html[data-dark-mail]")
	for _, want := range []string{
		"filter: invert(1) hue-rotate(180deg);",
		// The UA canvas and ink are what the filter turns into the dark surface,
		// so they must be the light ones; aerion asks for dark UA chrome and
		// inverts it back.
		"color-scheme: light;",
		// The derived light-side partner of the dark --bg; ticket 27 and
		// TestFrameDarkSurfaceLandsOnTheDarkBackground own the value.
		"background-color: #d0d7db;",
	} {
		if !strings.Contains(root, want) {
			t.Errorf("the dark-transform rule is missing %q:\n%s", want, root)
		}
	}

	// A full invert, not a fraction: a fractional invert is what forces aerion's
	// per-theme fudge variables, and it makes the image compensation inexact.
	if strings.Contains(root, "invert(0.") {
		t.Errorf("the transform uses a fractional invert:\n%s", root)
	}
	if regexp.MustCompile(`--dark-mail[\w-]*\s*:`).MatchString(messageFrameCSS) {
		t.Errorf("the frame sheet declares a per-theme dark-mail variable; the filter parameters are fixed")
	}

	// The replaced elements are not inverted with the page: photos, logos and
	// screenshots keep their colours. [data-no-invert] is the one authored
	// escape hatch.
	for _, selector := range []string{
		"html[data-dark-mail] img",
		"html[data-dark-mail] video",
		"html[data-dark-mail] iframe",
		"html[data-dark-mail] [data-no-invert]",
	} {
		if !strings.Contains(dark, selector+",") && !strings.Contains(dark, selector+" {") {
			t.Errorf("the dark block does not exempt %q:\n%s", selector, dark)
		}
	}
	if counter := cssRuleBody(t, dark, "html[data-dark-mail] [data-no-invert]"); !strings.Contains(counter, "filter: invert(1) hue-rotate(180deg);") {
		t.Errorf("the exempt elements are not re-inverted:\n%s", counter)
	}

	// Print resets the transform rather than tuning it, so paper gets the
	// colours the message was sent in. Its background stays white: paper is not a
	// palette, and #fff there is not the dark rule's input (ticket 27).
	paper := dedent(cssMediaBlock(t, messageFrameCSS, "print"))
	if got := cssRuleBody(t, paper, "html[data-dark-mail]"); !strings.Contains(got, "filter: none;") {
		t.Errorf("print does not reset the dark transform:\n%s", got)
	}
	if got := cssHexDeclaration(t, cssRuleBody(t, paper, "html[data-dark-mail]"), "background-color"); got != "#ffffff" {
		t.Errorf("print background is %s, want #ffffff: paper is white, not a palette tone", got)
	}
	if got := cssRuleBody(t, paper, "html[data-dark-mail] [data-no-invert]"); !strings.Contains(got, "filter: none;") {
		t.Errorf("print does not reset the example elements' counter-filter:\n%s", got)
	}

	// Light mode is untouched: every filter declaration in the sheet lives in
	// one of those two blocks, so no rule applies a filter to an unfiltered
	// document.
	if total, gated := strings.Count(messageFrameCSS, "filter:"), strings.Count(dark, "filter:")+strings.Count(paper, "filter:"); total != gated {
		t.Errorf("%d of the sheet's %d filter declarations are outside the dark and print blocks", total-gated, total)
	}
}

// cssMediaBlock returns the body of the first at-rule whose prelude is exactly
// query, matched on the prelude and its opening brace. The block ends at the
// first closing brace that starts a line — the sheet indents every nested rule's
// brace, so that is the at-rule's own close.
func cssMediaBlock(t *testing.T, css, query string) string {
	t.Helper()
	marker := "@media " + query + " {\n"
	i := strings.Index(css, marker)
	if i < 0 {
		t.Fatalf("the frame stylesheet has no @media %s block:\n%s", query, css)
	}
	body := css[i+len(marker):]
	end := strings.Index(body, "\n}\n")
	if end < 0 {
		t.Fatalf("the @media %s block is not terminated", query)
	}
	return body[:end]
}

// dedent strips the two-space indent a rule carries inside an at-rule, so
// cssRuleBody's exact-selector match works on a block as it does on the sheet.
func dedent(css string) string {
	return strings.ReplaceAll("\n"+css, "\n  ", "\n")
}
