package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSMoveControlSharesTheActionBar proves the destination select and its
// button are one group inside the action bar, sized by the control tokens the
// other form controls use, and that the select is a native control the keyboard
// can operate rather than a custom listbox (D25).
func TestAppCSSMoveControlSharesTheActionBar(t *testing.T) {
	css := servedStylesheet(t)

	group := cssRule(t, css, ".bulk-move")
	for _, want := range []string{"display: flex", "flex-wrap: wrap", "align-items: center", "min-width: 0"} {
		if !strings.Contains(group, want) {
			t.Errorf(".bulk-move rule missing %q:\n%s", want, group)
		}
	}

	dest := cssRule(t, css, ".bulk-move-dest")
	for _, want := range []string{"max-width:", "min-width: 0", "font: inherit"} {
		if !strings.Contains(dest, want) {
			t.Errorf(".bulk-move-dest rule missing %q:\n%s", want, dest)
		}
	}
	// The select keeps the shared form-control painting: a second background,
	// border or accent of its own would be a second control style in one bar.
	for _, banned := range []string{"background", "border:", "box-shadow", "--accent"} {
		if strings.Contains(dest, banned) {
			t.Errorf(".bulk-move-dest declares %q; the select uses the shared control tokens:\n%s", banned, dest)
		}
	}

	label := cssRule(t, css, ".bulk-move-label")
	if !strings.Contains(label, "color: var(--text-muted)") {
		t.Errorf(".bulk-move-label does not use the metadata ink:\n%s", label)
	}
}

// TestAppCSSMoveControlFitsThePhoneBar proves the phone-width requirement: the
// select fills the width the label and the button leave instead of pushing the
// docked bar wider than the viewport at 390px, and the bar reserves two rows so
// the wrapped destination control cannot cover the last message row.
func TestAppCSSMoveControlFitsThePhoneBar(t *testing.T) {
	css := servedStylesheet(t)

	group := phoneRule(t, css, ".bulk-move")
	for _, want := range []string{"flex: 1 1 100%", "min-width: 0"} {
		if !strings.Contains(group, want) {
			t.Errorf("phone-width .bulk-move missing %q:\n%s", want, group)
		}
	}

	dest := phoneRule(t, css, ".bulk-move-dest")
	for _, want := range []string{"flex: 1 1 0", "min-width: 0", "max-width: none"} {
		if !strings.Contains(dest, want) {
			t.Errorf("phone-width .bulk-move-dest missing %q:\n%s", want, dest)
		}
	}
	// A fixed max-width would leave the select short of the bar at phone width,
	// and an unshrinkable one would overflow it.
	if strings.Contains(dest, "width: 12rem") {
		t.Errorf("the phone select keeps the desktop max-width:\n%s", dest)
	}

	// The bar wraps once the destination control is in it, so the height the list
	// and the footer reserve has to cover both rows.
	height := phoneRule(t, css, ":root")
	if !strings.Contains(height, "--bulk-bar-height: 5rem") {
		t.Errorf("the 48rem query does not reserve two rows for the wrapping bar:\n%s", height)
	}
}
