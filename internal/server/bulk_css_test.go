package server_test

import (
	"strings"
	"testing"
)

// phoneRule returns the declaration block of the rule whose selector is exactly
// sel inside the sheet's one width query, where the rules are indented and so
// the exact-selector lookup the other stylesheet tests use cannot find them.
func phoneRule(t *testing.T, css, sel string) string {
	t.Helper()
	start := strings.Index(css, "@media (max-width: 48rem)")
	if start < 0 {
		t.Fatal("app.css has no 48rem width query")
	}
	phone := css[start:]
	at := strings.Index(phone, "\n  "+sel+" {\n")
	if at < 0 {
		t.Fatalf("the 48rem query has no %q rule", sel)
	}
	rule := phone[at:]
	if end := strings.Index(rule, "\n  }"); end >= 0 {
		rule = rule[:end]
	}
	return rule
}

// TestAppCSSSelectionCellIsVisibleAndNarrow proves the row's checkbox is a
// narrow, always-visible cell: a selection the user can only reach with a hover
// is a selection touch and keyboard users cannot make.
func TestAppCSSSelectionCellIsVisibleAndNarrow(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".message-select")
	for _, want := range []string{"width:", "padding-right: 0"} {
		if !strings.Contains(rule, want) {
			t.Errorf(".message-select rule missing %q:\n%s", want, rule)
		}
	}
	for _, banned := range []string{"display: none", "visibility: hidden", "box-shadow"} {
		if strings.Contains(rule, banned) {
			t.Errorf(".message-select is hidden or raised by %q:\n%s", banned, rule)
		}
	}
	// Hiding a checkbox behind hover is explicitly ruled out; the sheet has no
	// hover rule for the cell at all.
	if strings.Contains(css, ".message-select:hover") {
		t.Error("app.css hides the selection cell behind hover")
	}
}

// TestAppCSSActionBarIsStickyUnderTheHeader proves the bar pins to the top of
// the viewport on desktop, separates with the border and surface tokens rather
// than a shadow, and takes no layer.
func TestAppCSSActionBarIsStickyUnderTheHeader(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".bulk-actions")
	for _, want := range []string{
		"position: sticky",
		"top: 0",
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
		"display: flex",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".bulk-actions rule missing %q:\n%s", want, rule)
		}
	}
	for _, banned := range []string{"box-shadow", "z-index", "filter:", "--accent"} {
		if strings.Contains(rule, banned) {
			t.Errorf(".bulk-actions declares %q; it separates with surface and border and takes no layer:\n%s", banned, rule)
		}
	}
	// The hidden attribute must beat the flex display, or an empty selection
	// would leave the bar on screen.
	if hidden := cssRule(t, css, ".bulk-actions[hidden]"); !strings.Contains(hidden, "display: none") {
		t.Errorf(".bulk-actions[hidden] does not hide the bar:\n%s", hidden)
	}
	// The count is metadata text, not a state colour of its own.
	count := cssRule(t, css, ".bulk-count")
	if !strings.Contains(count, "color: var(--text-muted)") {
		t.Errorf(".bulk-count does not use the metadata ink:\n%s", count)
	}
	if strings.Contains(count, "background") {
		t.Errorf(".bulk-count paints a fill; the count is text:\n%s", count)
	}
}

// TestAppCSSActionBarIsFixedAboveTheSafeAreaOnMobile proves the bar leaves the
// list for the viewport bottom at phone width, respects the safe area, and that
// the list reserves the bar's own height so the fixed bar cannot cover the last
// row — the ticket's 390x844 requirement. The height is stated once, on :root,
// because the in-flow footer is a sibling of #main and cannot inherit it from
// the list; both consumers read the same token, and the footer reserves it too
// so the fixed bar never paints over the status line.
func TestAppCSSActionBarIsFixedAboveTheSafeAreaOnMobile(t *testing.T) {
	css := servedStylesheet(t)

	bar := phoneRule(t, css, ".bulk-actions")
	for _, want := range []string{
		"position: fixed",
		"bottom",
		"min-height: var(--bulk-bar-height)",
		"env(safe-area-inset-bottom)",
	} {
		if !strings.Contains(bar, want) {
			t.Errorf("phone-width .bulk-actions missing %q:\n%s", want, bar)
		}
	}
	if strings.Contains(bar, "box-shadow") {
		t.Errorf("the phone bar is raised with a shadow:\n%s", bar)
	}

	// The reserved space exists only while the bar is on screen and is exactly
	// the height the bar declares.
	reserve := phoneRule(t, css, `.message-list:has(.bulk-actions:not([hidden]))`)
	for _, want := range []string{
		"padding-bottom: calc(var(--bulk-bar-height) + env(safe-area-inset-bottom))",
	} {
		if !strings.Contains(reserve, want) {
			t.Errorf("the list does not reserve the bar's height: missing %q:\n%s", want, reserve)
		}
	}
	height := phoneRule(t, css, ":root")
	if !strings.Contains(height, "--bulk-bar-height:") {
		t.Errorf("the 48rem query states no --bulk-bar-height on :root for the bar, the list and the footer to share:\n%s", height)
	}
	// One declaration, two consumers: a second declaration is how the list's
	// reserve and the footer's drift apart.
	if declared := strings.Count(css, "--bulk-bar-height:"); declared != 1 {
		t.Errorf("--bulk-bar-height is declared %d times, want 1 on the 48rem :root", declared)
	}

	// The footer is in flow, so it only stays clear of the fixed bar by
	// reserving the same height while the bar is on screen.
	footer := phoneRule(t, css, "body:has(.bulk-actions:not([hidden])) .app-footer")
	for _, want := range []string{
		"padding-bottom: calc(var(--bulk-bar-height) + env(safe-area-inset-bottom))",
	} {
		if !strings.Contains(footer, want) {
			t.Errorf("the footer does not reserve the bar's height: missing %q:\n%s", want, footer)
		}
	}
}

// TestAppCSSSelectionCellJoinsTheCardShape proves the narrow card row keeps the
// checkbox: the card grid gains a select column instead of leaving the box to
// auto-place, and the comfortable density states the same.
func TestAppCSSSelectionCellJoinsTheCardShape(t *testing.T) {
	css := servedStylesheet(t)

	phone := phoneRule(t, css, ".message-table [data-message-row]")
	if !strings.Contains(phone, `"select from date"`) {
		t.Errorf("the phone card row does not place the selection cell:\n%s", phone)
	}
	comfortable := cssRule(t, css, `.message-list[data-density="comfortable"] .message-table [data-message-row]`)
	if !strings.Contains(comfortable, `"select from date"`) {
		t.Errorf("the comfortable card row does not place the selection cell:\n%s", comfortable)
	}
	cell := cssRule(t, css, `.message-list[data-density="comfortable"] .message-select`)
	if !strings.Contains(cell, "grid-area: select") {
		t.Errorf("the comfortable selection cell has no grid area:\n%s", cell)
	}
	// Compact keeps the dense table with the extra column pinned narrow, so its
	// two width rules follow the columns the select cell pushed along.
	if strings.Contains(css, `.message-list[data-density="compact"] .message-table th:nth-child(1)`) {
		t.Error("the compact widths still size the select column instead of the From column")
	}
	for _, sel := range []string{
		`.message-list[data-density="compact"] .message-table th:nth-child(2)`,
		`.message-list[data-density="compact"] .message-table th:nth-child(4)`,
	} {
		if !strings.Contains(css, sel+" {") {
			t.Errorf("compact column width missing for %q", sel)
		}
	}
}
