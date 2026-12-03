package server_test

import (
	"slices"
	"strings"
	"testing"
)

// TestAppCSSDeclaresTheLayoutGrammar proves the grammar lives where a surface
// can consume it: on :root, as named properties with the values DESIGN.md
// records. The shell measure, the three measures, the spacing ladder, the two
// control steps and the three pane proportions are the whole grammar; a surface
// that invents its own number instead of one of these is what it exists to stop.
func TestAppCSSDeclaresTheLayoutGrammar(t *testing.T) {
	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")

	for _, want := range []string{
		"--shell-measure: 84rem",
		"--measure-prose: 72ch",
		"--measure-form: 30rem",
		"--measure-dialog: 34rem",
		"--space-1: 0.25rem",
		"--space-2: 0.5rem",
		"--space-3: 0.75rem",
		"--space-4: 1rem",
		"--control-height: 2.25rem",
		"--control-height-touch: 2.75rem",
		"--control-pad-block: var(--space-1)",
		"--control-pad-inline: var(--space-3)",
		"--pane-sidebar-min: 12rem",
		"--pane-sidebar-width: 16rem",
		"--pane-list-min: 24rem",
		"--pane-gap: var(--space-3)",
	} {
		if !strings.Contains(root, want) {
			t.Errorf(":root does not carry the layout grammar's %q:\n%s", want, root)
		}
	}

	// The phone target is the second step, not a smaller one: 2.75rem is the
	// 44px the message actions established.
	if !strings.Contains(root, "--control-height-touch: 2.75rem") {
		t.Error("the phone control step is not 44px")
	}
}

// TestAppCSSShellIsCappedAndCentred proves the shell stops growing at the
// grammar's measure and centres what is left, so an account page in a 1440- or
// 3072-pixel window is a balanced page with even gutters instead of a column
// pinned to the left edge. The cap is a maximum on the shell only: the offline
// banner and the status footer stay full-bleed.
//
// The cap is a page measure, so the shell releases it for the workspace
// surfaces (ticket 13): 84rem is reasonable at 1440 and turns two-thirds of a
// 2560 display into margin, and a mailbox, a month grid and a search results
// list are workspaces rather than pages (ticket 17 added search: the same
// .message-rows table and the same reading task as the mailbox's list). The
// exception is declared directly after the cap it excepts, and outranks it —
// #main carrying a :has() argument is more specific than the bare id — so no
// ordering accident can resurrect the cap.
func TestAppCSSShellIsCappedAndCentred(t *testing.T) {
	css := servedStylesheet(t)
	shell := cssRule(t, css, "#main")
	for _, want := range []string{"max-width: var(--shell-measure)", "margin-inline: auto"} {
		if !strings.Contains(shell, want) {
			t.Errorf("#main is not a capped, centred shell; missing %q:\n%s", want, shell)
		}
	}
	for _, fullBleed := range []string{".offline-banner", ".app-bar", ".app-footer"} {
		if rule := cssRule(t, css, fullBleed); strings.Contains(rule, "max-width") {
			t.Errorf("%s is capped with the shell; it stays full-bleed:\n%s", fullBleed, rule)
		}
	}

	const workspace = "#main:has(> .mail),\n#main:has(> .calendar:not(.confirm-delete))"
	exception := cssRule(t, css, workspace)
	if !strings.Contains(exception, "max-width: none") {
		t.Errorf("the shell still caps the workspace surfaces, so a wide display reads as gutters:\n%s", exception)
	}
	if at, capped := strings.Index(css, "\n#main {\n"), strings.Index(css, workspace); at < 0 || capped < at {
		t.Errorf("the workspace exception is not declared after the #main cap it excepts (#main at %d, exception at %d)", at, capped)
	}
}

// TestAppCSSPaneGridConsumesTheProportions proves the desktop grid is built from
// the pane tokens: a sidebar that yields between its minimum and its width,
// beside one flexible column floored at the list minimum. A message opens in
// that column, so the grid never grows a third track.
func TestAppCSSPaneGridConsumesTheProportions(t *testing.T) {
	css := servedStylesheet(t)
	grid := cssRule(t, css, ".mail-body")
	for _, want := range []string{
		"minmax(var(--pane-sidebar-min), var(--pane-sidebar-width))",
		"minmax(var(--pane-list-min), 1fr)",
		"gap: var(--pane-gap)",
	} {
		if !strings.Contains(grid, want) {
			t.Errorf(".mail-body does not compose the pane grammar; missing %q:\n%s", want, grid)
		}
	}
	if strings.Contains(grid, "0.75rem") || strings.Contains(grid, "16rem") {
		t.Errorf(".mail-body restates a literal the pane grammar already names:\n%s", grid)
	}

	// Below the one breakpoint the panes stack into a single column.
	phone := phoneRule(t, css, ".mail-body")
	if !strings.Contains(phone, "grid-template-columns: 1fr") {
		t.Errorf("the phone grid is not one column:\n%s", phone)
	}
}

// TestAppCSSControlsComeFromTheScale proves one shared rule sizes every text
// field, select, button and textarea from the scale's tokens, that the
// indicator-sized platform controls and the file input are left out of it, and
// that the phone takes the scale's 44px step — with the docked action bar, whose
// height is a fixed budget, as the one stated exception.
func TestAppCSSControlsComeFromTheScale(t *testing.T) {
	css := servedStylesheet(t)
	// One rule, named by the elements it sizes rather than by its exact
	// spelling: an anchor-button is on the scale too, and asserting the literal
	// selector would make adding a control to the primitive look like a
	// regression.
	selector := controlScaleSelector(t, css)
	for _, element := range []string{"select", "button", "textarea", "input:not("} {
		if !slices.Contains(selectorBranches(selector), element) && !strings.Contains(selector, element) {
			t.Errorf("the shared control rule no longer sizes %s:\n%s", element, selector)
		}
	}
	scale := ruleBody(t, css, selector)
	for _, want := range []string{
		"min-height: var(--control-height)",
		"padding: var(--control-pad-block) var(--control-pad-inline)",
	} {
		if !strings.Contains(scale, want) {
			t.Errorf("the shared control rule does not take the scale; missing %q:\n%s", want, scale)
		}
	}

	touch := phoneControlRule(t, css)
	for _, want := range []string{
		"min-height: var(--control-height-touch)",
		".bulk-actions button {",
		"min-height: 0",
	} {
		if !strings.Contains(touch, want) {
			t.Errorf("the phone control step is missing %q:\n%s", want, touch)
		}
	}
}

// TestAppCSSMeasureTokensMatchTheSurfaces proves the measures are one value in
// two places: the token on :root and the rule that states it. Every surface that
// takes a measure consumes the token directly, so no rule restates a literal
// that could drift from it.
func TestAppCSSMeasureTokensMatchTheSurfaces(t *testing.T) {
	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")

	for _, sel := range []string{".message-body", ".message-body.message-html"} {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, "max-width: var(--measure-prose)") {
			t.Errorf("%s does not consume --measure-prose:\n%s", sel, rule)
		}
	}

	form := cssValue(t, root, "--measure-form")
	settings := cssRule(t, css, ".settings fieldset")
	if !strings.Contains(settings, "max-width: "+form) {
		t.Errorf(".settings fieldset states a measure other than --measure-form (%s):\n%s", form, settings)
	}

	for _, sel := range []string{"dialog.keyboard-help-dialog", ".confirm-delete"} {
		rule := cssRule(t, css, sel)
		if !strings.Contains(rule, "var(--measure-dialog)") {
			t.Errorf("%s does not consume --measure-dialog:\n%s", sel, rule)
		}
	}
}

// phoneControlRule returns the 48rem query's block that states the phone step of
// the control scale, so the assertion stays on the query that owns the scale
// rather than on the first width query in the sheet. The block is found by the
// docked action bar's exception, because other phone rules state the same
// 44px step for their own reasons (the mail title card and the filter
// disclosure's summary, v1.10 ticket 04) and sit earlier in the sheet.
func phoneControlRule(t *testing.T, css string) string {
	t.Helper()
	at := strings.Index(css, "\n  .bulk-actions button {")
	if at < 0 {
		t.Fatal("app.css never states the phone control step")
	}
	start := strings.LastIndex(css[:at], "@media (max-width: 48rem) {")
	if start < 0 {
		t.Fatal("the phone control step sits outside the 48rem query")
	}
	block := css[start:]
	if end := strings.Index(block, "\n}\n"); end >= 0 {
		block = block[:end]
	}
	return block
}

// cssValue returns the value a declaration on a rule block states for prop.
func cssValue(t *testing.T, rule, prop string) string {
	t.Helper()
	i := strings.Index(rule, prop+": ")
	if i < 0 {
		t.Fatalf("rule has no %s declaration:\n%s", prop, rule)
	}
	value := rule[i+len(prop)+2:]
	if end := strings.Index(value, "\n"); end >= 0 {
		value = value[:end]
	}
	return strings.TrimSpace(value)
}
