package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSAutoDensityIsTheViewportRule proves auto has no declarations of its
// own: it is the sheet's existing behaviour — the table above 48rem, two-line
// cards below it — so a density block for it would be a second, drifting source
// for the same rule.
func TestAppCSSAutoDensityIsTheViewportRule(t *testing.T) {
	css := servedStylesheet(t)
	if strings.Contains(css, `[data-density="auto"]`) {
		t.Error("app.css declares an auto density block; auto is the viewport rule and must not restate it")
	}
	for _, sel := range []string{".message-table [data-message-row]", ".message-table thead"} {
		if !strings.Contains(css, sel) {
			t.Errorf("app.css lost the narrow-viewport rule for %q, so auto no longer has a card shape", sel)
		}
	}
}

// TestAppCSSComfortableDensityIsTwoLineCards proves the explicit comfortable
// value is the card shape at every width: sender and date on the first line,
// subject on the second, with a border rather than a shadow between cards.
func TestAppCSSComfortableDensityIsTwoLineCards(t *testing.T) {
	css := servedStylesheet(t)
	row := cssRule(t, css, `.message-list[data-density="comfortable"] .message-table [data-message-row]`)
	for _, want := range []string{
		"display: grid",
		`grid-template-areas:
    "select from date"
    "select subject subject"`,
		"border-bottom: 1px solid var(--border)",
	} {
		if !strings.Contains(row, want) {
			t.Errorf("comfortable row rule missing %q:\n%s", want, row)
		}
	}
	if strings.Contains(row, "box-shadow") {
		t.Errorf("comfortable cards are raised with a shadow; separation is a border:\n%s", row)
	}
	if head := cssRule(t, css, `.message-list[data-density="comfortable"] .message-table thead`); !strings.Contains(head, "display: none") {
		t.Errorf("the comfortable list keeps its column headings:\n%s", head)
	}
}

// TestAppCSSCompactDensityStaysOneDenseLine proves explicit compact is the table
// at every width with one-line rows: a fixed layout pins the columns and the
// cells truncate, so a phone never scrolls the list sideways.
func TestAppCSSCompactDensityStaysOneDenseLine(t *testing.T) {
	css := servedStylesheet(t)
	table := cssRule(t, css, `.message-list[data-density="compact"] .message-table`)
	for _, want := range []string{"display: table", "table-layout: fixed"} {
		if !strings.Contains(table, want) {
			t.Errorf("compact table rule missing %q:\n%s", want, table)
		}
	}
	cell := cssRule(t, css, `.message-list[data-density="compact"] .message-table td`)
	for _, want := range []string{"display: table-cell", "overflow: hidden", "white-space: nowrap", "text-overflow: ellipsis"} {
		if !strings.Contains(cell, want) {
			t.Errorf("compact cell rule missing %q:\n%s", want, cell)
		}
	}
	if strings.Contains(cell, "overflow-x: auto") {
		t.Errorf("a compact row scrolls sideways instead of truncating:\n%s", cell)
	}
	// The narrow block flattens the table; compact has to put it back, or a phone
	// would get cards for a preference that asked for the dense list.
	for _, tc := range []struct{ sel, want string }{
		{`.message-list[data-density="compact"] .message-table thead`, "display: table-header-group"},
		{`.message-list[data-density="compact"] .message-table tbody`, "display: table-row-group"},
		{`.message-list[data-density="compact"] .message-table tr`, "display: table-row"},
	} {
		if rule := cssRule(t, css, tc.sel); !strings.Contains(rule, tc.want) {
			t.Errorf("%s missing %q:\n%s", tc.sel, tc.want, rule)
		}
	}
}

// TestAppCSSEarlierDividerIsALabelledRule proves the divider reads as a separator
// in the design language: muted metadata type and a border, no fill, no shadow,
// in both the table and the card shape.
func TestAppCSSEarlierDividerIsALabelledRule(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".message-table .message-divider td")
	for _, want := range []string{
		"border-bottom: 1px solid var(--border)",
		"color: var(--text-muted)",
		"padding:",
		"font-size:",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".message-divider cell rule missing %q:\n%s", want, rule)
		}
	}
	for _, banned := range []string{"box-shadow", "background"} {
		if strings.Contains(rule, banned) {
			t.Errorf(".message-divider cell declares %q; it is a rule and a label:\n%s", banned, rule)
		}
	}
	// Below 48rem the card shape drops a cell's own border, and so does the
	// comfortable density's cell rule — which out-specifies the base divider
	// rule — so the comfortable list restates both the inset and the rule.
	card := cssRule(t, css, `.message-list[data-density="comfortable"] .message-table .message-divider td`)
	for _, want := range []string{"padding:", "border-bottom: 1px solid var(--border)"} {
		if !strings.Contains(card, want) {
			t.Errorf("the comfortable divider rule missing %q, so the label has no separation in the card shape:\n%s", want, card)
		}
	}
}
