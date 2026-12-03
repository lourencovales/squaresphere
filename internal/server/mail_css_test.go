package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSListHeaderCountUsesTabularFigures proves the header count is
// metadata in the design language: muted ink, wrapping, and tabular figures so
// the line does not shuffle while the user types.
func TestAppCSSListHeaderCountUsesTabularFigures(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".mail-count")
	for _, want := range []string{
		"color: var(--text-muted)",
		"font-variant-numeric: tabular-nums",
		"flex-wrap: wrap",
		"margin:",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".mail-count rule missing %q:\n%s", want, rule)
		}
	}
	if matches := cssRule(t, css, ".mail-count-matches::before"); !strings.Contains(matches, "content:") {
		t.Errorf(".mail-count-matches::before does not separate the two counts:\n%s", matches)
	}
}

// TestAppCSSMailCountRowPairsTheCountsWithTheClearLink proves the count row lays
// the counts and the clear link on one baseline and wraps at phone width, that it
// is the list's top edge — a hairline each side of the caption's own line (v2.0) —
// and that the clear link stays plain type: no colour of its own, no shadow.
func TestAppCSSMailCountRowPairsTheCountsWithTheClearLink(t *testing.T) {
	css := servedStylesheet(t)
	row := cssRule(t, css, ".mail-count-row")
	for _, want := range []string{
		"display: flex",
		"flex-wrap: wrap",
		"align-items: baseline",
		"gap:",
		"padding-block: var(--space-1)",
		"border-top: 1px solid var(--border)",
		"border-bottom: 1px solid var(--border)",
	} {
		if !strings.Contains(row, want) {
			t.Errorf(".mail-count-row rule missing %q:\n%s", want, row)
		}
	}
	if strings.Contains(row, "box-shadow") {
		t.Errorf(".mail-count-row raises itself with a shadow:\n%s", row)
	}
	clear := cssRule(t, css, ".quick-filter-clear")
	for _, banned := range []string{"color:", "background", "box-shadow"} {
		if strings.Contains(clear, banned) {
			t.Errorf(".quick-filter-clear declares %q; it is plain type:\n%s", banned, clear)
		}
	}
}

// TestAppCSSQuickFilterChipsAreControls proves a chip is a control in the
// palette — control-bg fill, border-control edge, no shadow — and that its
// checked state is not colour alone: the label gains weight beside the visible
// platform checkbox.
func TestAppCSSQuickFilterChipsAreControls(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".quick-filter-chip")
	for _, want := range []string{
		"background: var(--control-bg)",
		"border: 1px solid var(--border-control)",
		"border-radius: 999px",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf(".quick-filter-chip rule missing %q:\n%s", want, rule)
		}
	}
	if strings.Contains(rule, "box-shadow") {
		t.Errorf(".quick-filter-chip raises itself with a shadow; separation is a border:\n%s", rule)
	}
	checked := cssRule(t, css, ".quick-filter-chip input:checked + span")
	if !strings.Contains(checked, "font-weight: 600") {
		t.Errorf("a checked chip is signalled by colour alone:\n%s", checked)
	}
}

// TestAppCSSQuickFilterChipsScrollAtPhoneWidth proves the chip row stays one row
// below 48rem and scrolls inside itself, so three chips cannot push the count
// and the first messages off the screen.
func TestAppCSSQuickFilterChipsScrollAtPhoneWidth(t *testing.T) {
	css := servedStylesheet(t)
	start := strings.Index(css, "@media (max-width: 48rem)")
	if start < 0 {
		t.Fatal("app.css has no 48rem width query")
	}
	// The rules inside the query are indented, so the exact-selector lookup the
	// other stylesheet tests use cannot find them.
	phone := css[start:]
	at := strings.Index(phone, ".quick-filter-chips {")
	if at < 0 {
		t.Fatalf("the 48rem query has no .quick-filter-chips rule:\n%s", phone)
	}
	rule := phone[at:]
	if end := strings.Index(rule, "\n  }"); end >= 0 {
		rule = rule[:end]
	}
	for _, want := range []string{
		"flex-wrap: nowrap",
		"overflow-x: auto",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("the phone-width chip row missing %q:\n%s", want, rule)
		}
	}
}
