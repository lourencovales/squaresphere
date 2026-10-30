package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSMarksTheKeyboardCursorWithTheSelectedClass proves the j/k cursor is
// the `.message-row.selected` treatment and that the sheet styles no
// aria-selected row: aria-selected is not supported on `row`, so the attribute
// went rather than the table turning into a grid. The focus ring j/k lands on the
// row's message link comes from the sheet-wide :focus-visible rule, so the row
// needs no ring rule of its own.
func TestAppCSSMarksTheKeyboardCursorWithTheSelectedClass(t *testing.T) {
	css := servedStylesheet(t)

	rule := cssRule(t, css, ".message-row.selected")
	if !strings.Contains(rule, "background: var(--selected)") {
		t.Errorf(".message-row.selected does not paint the current row:\n%s", rule)
	}
	if strings.Contains(css, "aria-selected") {
		t.Error("app.css still styles aria-selected, which an ordinary table row does not support")
	}
}

// TestAppCSSHelpDialogIsANativePanel proves the shortcut help is the native
// <dialog> wearing the app's one panel treatment — surface, border, radius —
// with a backdrop mixed from an existing token and no shadow, no new colour and
// no layer of its own (DESIGN.md: no elevation, one accent, closed stack).
func TestAppCSSHelpDialogIsANativePanel(t *testing.T) {
	css := servedStylesheet(t)

	dialog := cssRule(t, css, "dialog.keyboard-help-dialog")
	for _, want := range []string{
		"padding: 0",
		"border: 0",
		"background: transparent",
		"color: var(--text)",
	} {
		if !strings.Contains(dialog, want) {
			t.Errorf("dialog.keyboard-help-dialog missing %q:\n%s", want, dialog)
		}
	}
	for _, banned := range []string{"box-shadow", "z-index", "--accent", "filter:"} {
		if strings.Contains(dialog, banned) {
			t.Errorf("dialog.keyboard-help-dialog declares %q:\n%s", banned, dialog)
		}
	}

	panel := cssRule(t, css, ".keyboard-help-panel")
	for _, want := range []string{
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
	} {
		if !strings.Contains(panel, want) {
			t.Errorf(".keyboard-help-panel missing %q:\n%s", want, panel)
		}
	}
	for _, banned := range []string{"box-shadow", "--accent"} {
		if strings.Contains(panel, banned) {
			t.Errorf(".keyboard-help-panel declares %q:\n%s", banned, panel)
		}
	}

	// The scrim is derived from a token, so the sheet still carries no literal
	// colour; it is not a layer either.
	backdrop := cssRule(t, css, "dialog.keyboard-help-dialog::backdrop")
	if !strings.Contains(backdrop, "color-mix(in srgb, var(--text)") {
		t.Errorf("the backdrop is not mixed from a token:\n%s", backdrop)
	}
	if strings.Contains(backdrop, "rgb(") || strings.Contains(backdrop, "#") {
		t.Errorf("the backdrop paints a literal colour:\n%s", backdrop)
	}
	if strings.Contains(backdrop, "z-index") {
		t.Errorf("the backdrop takes a layer of its own:\n%s", backdrop)
	}
}
