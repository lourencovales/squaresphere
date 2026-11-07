package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSPlacesTheSectionBackLinkOnThePageColumn proves the way back to the
// mailbox is placed as the surface's first row on every section page: the
// account pages are grids whose heading spans both columns, so the link must
// span them too, or it takes the first grid cell and pushes the heading — and
// with it every panel under the heading — down a row.
func TestAppCSSPlacesTheSectionBackLinkOnThePageColumn(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".section-back")
	for _, want := range []string{"grid-column: 1 / -1", "align-self: start"} {
		if !strings.Contains(rule, want) {
			t.Errorf(".section-back does not take the page column; missing %q:\n%s", want, rule)
		}
	}

	// The calendar's first row is normal flow, not a page column with a row
	// gap, so its link brings its own space under it.
	calendar := cssRule(t, css, ".calendar > .section-back")
	for _, want := range []string{"display: inline-block", "margin-bottom: var(--space-2)"} {
		if !strings.Contains(calendar, want) {
			t.Errorf(".calendar > .section-back does not space itself from the heading; missing %q:\n%s", want, calendar)
		}
	}
}
