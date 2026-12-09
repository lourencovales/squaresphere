package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSMessageMorePanelAnchorsToItsDisclosure proves the open More panel is
// positioned against the disclosure that opened it, not against the action row
// it sits in. The row is the wrong containing block: at phone width it wraps
// (Delete drops to its own line beneath More), so a panel anchored to the row's
// block-end opened a row's height below the trigger — measured as a 56px gap at
// 390 and 7px at 1440, against the few pixels a menu should leave. The <details>
// holds the summary, so making it the containing block anchors the panel to the
// control the operator pressed at every width.
//
// This is a relationship between the sheet's rules rather than a pixel: the row
// must not claim a containing block, and the disclosure must declare one.
func TestAppCSSMessageMorePanelAnchorsToItsDisclosure(t *testing.T) {
	css := servedStylesheet(t)

	row := cssRule(t, css, ".message-actions")
	if strings.Contains(row, "position: relative") {
		t.Errorf(".message-actions still declares a containing block; the open More panel anchors to the row instead of its trigger:\n%s", row)
	}

	disclosure := cssRule(t, css, ".message-actions-more")
	if !strings.Contains(disclosure, "position: relative") {
		t.Errorf(".message-actions-more declares no containing block; the open panel cannot anchor to the disclosure:\n%s", disclosure)
	}

	panel := cssRule(t, css, ".message-actions-more[open] > .message-actions-more-body")
	if !strings.Contains(panel, "position: absolute") {
		t.Errorf("the open More panel left the flow; it must not size the action row again:\n%s", panel)
	}
	if !strings.Contains(panel, "inset-inline-end: 0") {
		t.Errorf("the open More panel lost its inline-end anchor, so it opens inward no more:\n%s", panel)
	}
	if !strings.Contains(panel, "inset-block-start: 100%") {
		t.Errorf("the open More panel does not hang from the block-end of its containing block:\n%s", panel)
	}
	// The width cap must be an absolute measure. A percentage here resolves
	// against the panel's containing block — the disclosure, barely wider than
	// its own trigger — and clamps the menu inside its buttons (the
	// 2026-12-09 defect).
	if !strings.Contains(panel, "max-inline-size: var(--measure-form)") {
		t.Errorf("the open More panel lost its measure cap; a percentage ceiling would resolve against the trigger:\n%s", panel)
	}
	if strings.Contains(panel, "max-inline-size: min(") {
		t.Errorf("the open More panel's width cap mixes in a percentage, which resolves against the narrow disclosure:\n%s", panel)
	}
}
