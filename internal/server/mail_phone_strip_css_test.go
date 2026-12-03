package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSPhoneFolderStripSnapsAndFadesItsEdge proves the phone's folder strip
// is a snap-scrolling strip whose overflowing edge fades, so a clipped chip reads
// as "more this way" instead of a truncated word.
//
// The guard is the phone query's declarations and not a measurement of the
// rendered strip. `scrollWidth > clientWidth` at 390 is a fact about content the
// sheet does not decide: the strip's chips are nowrap, fixed-size and more
// numerous than a 390px pane holds, which
// TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip already pins. Measuring the
// rendered scroll width or a chip's offset after a scroll needs a browser, and
// this module's browser tooling is a separate module (tools/browser-smoke) that
// go test deliberately does not run. So the test asserts the three declarations
// that make the behaviour: a horizontal scroll container, snap on that container
// with a snap alignment on the items it scrolls, and a mask on the strip's
// trailing edge.
func TestAppCSSPhoneFolderStripSnapsAndFadesItsEdge(t *testing.T) {
	css := servedStylesheet(t)
	phoneStart := strings.Index(css, "@media (max-width: 48rem)")

	strip := phoneRule(t, css, ".folder-list")
	for _, want := range []string{
		"overflow-x: auto",
		"scroll-snap-type: x",
	} {
		if !strings.Contains(strip, want) {
			t.Errorf("the phone folder strip is not a snap-scrolling container; missing %q:\n%s", want, strip)
		}
	}

	// The fade is a mask, not a painted colour. An overlay gradient would have to
	// name the surface it fades into and would be wrong in the other theme; the
	// mask fades the strip's own ink out, so the edge composites against the
	// surface token the pane already carries and reads correctly in both themes.
	mask := maskImageOf(strip)
	for _, want := range []string{"linear-gradient(to right", "var(--surface)", "transparent"} {
		if !strings.Contains(mask, want) {
			t.Errorf("the strip's trailing edge is not a mask fading into the pane's surface; missing %q in %q", want, mask)
		}
	}

	// The items the container snaps are the chips, and they align on the strip's
	// leading edge: a chip is never left half-shown.
	chip := phoneRule(t, css, ".folder-link")
	if !strings.Contains(chip, "scroll-snap-align: start") {
		t.Errorf("the chips are not snap targets, so a scroll can leave one half-shown:\n%s", chip)
	}

	// The fade belongs to the phone only: the wide layout keeps its sidebar, so a
	// mask above the query would fade a column that does not scroll.
	if wide := css[:phoneStart]; strings.Contains(wide, "mask-image") {
		t.Error("a mask is declared above the one width query, so the wide folder sidebar is faded as if it scrolled")
	}
}

// maskImageOf returns the strip's mask gradient declaration, preferring the
// unprefixed property so the assertion reads one value rather than two.
func maskImageOf(rule string) string {
	for _, prefix := range []string{"mask-image: ", "-webkit-mask-image: "} {
		for line := range strings.SplitSeq(rule, "\n") {
			if _, value, ok := strings.Cut(strings.TrimSpace(line), prefix); ok {
				return value
			}
		}
	}
	return ""
}
