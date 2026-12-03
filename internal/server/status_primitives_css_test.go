package server_test

import (
	"math"
	"slices"
	"strconv"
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
// its own `--warning` token, because an advisory painted in `--text-muted` reads
// as secondary prose and stops being a warning at all (see
// TestAppCSSWarningsAreAdvisories for the measurement that keeps it honest).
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
		{selector: ".status-warning", ink: "--warning", weight: "normal"},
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

// TestAppCSSWarningsAreAdvisories checks the warning the way a reader meets it:
// the ink is a token of its own, it is not the ring's yellow and not the error
// red, it is legible against the surface it is drawn on in both themes, and it is
// far enough from the muted metadata tone that a warning cannot be mistaken for
// prose. Every number is computed from the sheet's own token values, so a palette
// edit that spoils the argument fails here rather than on screen.
//
// The previous shape of this test pinned the ink to `--text-muted` and required
// the sheet's unavailable notices to share it. That pin recorded a deferral — the
// palette had no warning token — not a design decision, and it is replaced rather
// than loosened: the muted-notice pairing it asserted is exactly the defect, so
// the assertion now demands the two tones be told apart instead.
func TestAppCSSWarningsAreAdvisories(t *testing.T) {
	css := servedStylesheet(t)
	warning := cssRule(t, css, ".status-warning")
	ink := tokenIn(t, warning, "color")

	if strings.Contains(warning, "--focus") {
		t.Errorf(".status-warning paints itself with the focus ring's yellow:\n%s", warning)
	}
	if ink == "--danger" || ink == "--focus" || ink == "--text-muted" {
		t.Errorf(".status-warning takes %s, which is another role's ink; a warning needs its own", ink)
	}
	assertContrast(t, css, ink, "--surface", 4.5)

	// Distinguishable from the two inks it must not read as. Luminance alone is
	// not the axis — three mid-tone inks measure within 1.07:1 of each other — so
	// the delta is chromatic: CIE76 over the token values in each palette.
	for _, other := range []string{"--danger", "--text-muted"} {
		for _, dark := range []bool{false, true} {
			got := deltaE76(t, tokenValue(t, css, ink, dark), tokenValue(t, css, other, dark))
			if got < warningDistinctness {
				t.Errorf("%s palette: %s is %0.1f ΔE76 from %s, under %.0f: a warning must not read as that role", map[bool]string{false: "light", true: "dark"}[dark], ink, got, other, warningDistinctness)
			}
		}
	}
}

// warningDistinctness is the least CIE76 ΔE the warning ink may share with a
// neighbouring role and still be told apart at body size. 25 is comfortably
// inside "clearly different" while leaving the palette room to be re-fitted; the
// value the sheet actually achieves is measured, not assumed.
const warningDistinctness = 25.0

// deltaE76 is the CIE76 colour difference between two hex colours: the plain
// Euclidean distance in Lab, which is enough to say two inks at body size are not
// the same colour, and does not pretend to perceptual uniformity the way a
// CIEDE2000 would.
func deltaE76(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := labOf(t, a), labOf(t, b)
	return math.Sqrt((la[0]-lb[0])*(la[0]-lb[0]) + (la[1]-lb[1])*(la[1]-lb[1]) + (la[2]-lb[2])*(la[2]-lb[2]))
}

// labOf converts a #rrggbb colour to CIE Lab under the D65 white point.
func labOf(t *testing.T, hex string) [3]float64 {
	t.Helper()
	hex = strings.TrimPrefix(hex, "#")
	if len(hex) != 6 {
		t.Fatalf("%q is not a #rrggbb colour", hex)
	}
	var rgb [3]float64
	for i := range rgb {
		v, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
		if err != nil {
			t.Fatalf("%q is not a #rrggbb colour: %v", hex, err)
		}
		c := float64(v) / 255
		if c <= 0.04045 {
			rgb[i] = c / 12.92
			continue
		}
		rgb[i] = math.Pow((c+0.055)/1.055, 2.4)
	}
	x := (rgb[0]*0.4124 + rgb[1]*0.3576 + rgb[2]*0.1805) / 0.95047
	y := rgb[0]*0.2126 + rgb[1]*0.7152 + rgb[2]*0.0722
	z := (rgb[0]*0.0193 + rgb[1]*0.1192 + rgb[2]*0.9505) / 1.08883
	f := func(v float64) float64 {
		if v > 0.008856 {
			return math.Cbrt(v)
		}
		return 7.787*v + 16.0/116.0
	}
	fx, fy, fz := f(x), f(y), f(z)
	return [3]float64{116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)}
}
