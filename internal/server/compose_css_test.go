package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// composeCSSSection returns the served stylesheet's compose section: from its
// surface banner up to the next banner. Bounding it keeps an assertion from
// passing on a rule that lives in a neighbouring surface.
func composeCSSSection(t *testing.T, css string) string {
	t.Helper()
	banner := strings.Index(css, "/* == surface: compose == */")
	if banner < 0 {
		t.Fatalf("app.css has no /* == surface: compose == */ banner")
	}
	section := css[banner:]
	if next := strings.Index(section[1:], "/* == "); next >= 0 {
		section = section[:next+1]
	}
	return section
}

// TestAppCSSStylesComposeSurface proves the stylesheet carries the v1.3 compose
// section: the row grid, the 40vh message box,
// the attachment control with its file-selector button, and the compact file
// list the script fills.
func TestAppCSSStylesComposeSurface(t *testing.T) {
	rec := get(t, "/static/app.css")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	css := rec.Body.String()
	section := composeCSSSection(t, css)

	// The section belongs beside the compose rules, never appended after the
	// last surface: an end-of-file block is what parallel lanes cannot merge.
	if shell := strings.Index(css, "/* == mobile shell == */"); shell >= 0 && strings.Index(css, "/* == surface: compose == */") > shell {
		t.Errorf("compose section sits after /* == mobile shell == */; it belongs with the surface rules, not at end of file")
	}

	for _, want := range []string{
		".compose-grid",
		"min-height: 40vh",
		".compose-file-control",
		"::file-selector-button",
		".compose-file-list",
		".compose-file-count",
		".btn-secondary",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("compose section missing %q", want)
		}
	}

	control := composeCSSRule(t, section, ".compose-file-control {")
	for _, want := range []string{"var(--surface-muted)", "var(--border-control)", "var(--radius)"} {
		if !strings.Contains(control, want) {
			t.Errorf("attachment control rule missing %q:\n%s", want, control)
		}
	}

	// Save draft comes first in the markup so implicit submission saves rather
	// than sends, and the row lays the two out left to right without reordering
	// them: a visual override would put focus order and reading order at odds.
	actions := composeCSSRule(t, section, ".compose-actions {")
	if !strings.Contains(actions, "display: flex") {
		t.Errorf("compose actions row is not a flex row:\n%s", actions)
	}
	if !strings.Contains(actions, "gap:") {
		t.Errorf("compose actions row has no gap between the buttons:\n%s", actions)
	}
	if strings.Contains(section, ".compose-actions .btn-primary {") {
		t.Error("compose section still overrides the action order; the row should follow document order")
	}
}

// composeCSSRule returns the declarations of the first rule whose selector text
// is selector.
func composeCSSRule(t *testing.T, css, selector string) string {
	t.Helper()
	at := strings.Index(css, selector)
	if at < 0 {
		t.Fatalf("stylesheet has no %q rule", selector)
	}
	rule := css[at:]
	if end := strings.Index(rule, "}"); end >= 0 {
		rule = rule[:end]
	}
	return rule
}

// TestAppCSSComposeFileControlIsAControl proves the attachment control reads as
// one field rather than a box inside a box, and that its inner button is a
// full-size touch target at phone width. The double frame the audit measured was
// the file-selector button's *own* 1px border sitting a rung inside the input's
// border, so the frame is removed where it is drawn: the inner button carries no
// border and no background of its own, and its padding no longer insets it from
// the field's edge. The browser keeps rendering the chosen file's name beside the
// button, so the row still reports what is attached.
func TestAppCSSComposeFileControlIsAControl(t *testing.T) {
	css := servedStylesheet(t)

	control := cssRule(t, css, ".compose-file-control")
	for _, want := range []string{"var(--surface-muted)", "var(--border-control)", "var(--radius)"} {
		if !strings.Contains(control, want) {
			t.Errorf("attachment control rule missing %q:\n%s", want, control)
		}
	}

	// The row is a control like the text fields above it, so it stands the same
	// height instead of shrinking to its text once the inner frame is gone.
	if !strings.Contains(control, "min-height: var(--control-height)") {
		t.Errorf("the attachment control is not the height of every other control:\n%s", control)
	}

	chip := cssRule(t, css, ".compose-file-control::file-selector-button")
	for _, want := range []string{"border: 0", "background: none", "padding: 0", "color: var(--text)"} {
		if !strings.Contains(chip, want) {
			t.Errorf("the inner file button still frames itself; missing %q:\n%s", want, chip)
		}
	}

	// The phone's second step of the control scale: the field is the 44px target
	// and the inner button fills its interior.
	if phone := phoneRule(t, css, ".compose-file-control"); !strings.Contains(phone, "min-height: var(--control-height-touch)") {
		t.Errorf("the attachment control is not a touch target on a phone:\n%s", phone)
	} else if strings.Contains(phone, "max-width") {
		t.Errorf("the attachment control states a measure of its own:\n%s", phone)
	}
	inner := phoneRule(t, css, ".compose-file-control::file-selector-button")
	if !strings.Contains(inner, "min-height: calc(var(--control-height-touch) - 2 * var(--space-1))") {
		t.Errorf("the inner file button does not fill the field's interior on a phone:\n%s", inner)
	}
}

// TestAppCSSComposeReservesTheStatusTrack proves feedback paints into a reserved
// slot instead of inserting a line: the uploading line and the status block keep
// the height of one control whether or not they hold text, so the form's actions
// row and the footer below it do not move when a request starts or finishes. The
// slot is reserved with min-height, not `display: none`, which is what collapsed
// the box and pushed the page.
func TestAppCSSComposeReservesTheStatusTrack(t *testing.T) {
	css := servedStylesheet(t)

	status := cssRule(t, css, "#compose-status")
	for _, want := range []string{"min-height: var(--control-height)", "margin: 0"} {
		if !strings.Contains(status, want) {
			t.Errorf("the status block does not reserve its track; missing %q:\n%s", want, status)
		}
	}
	for _, sel := range []string{"#compose-status", "#compose-uploading"} {
		rule := cssRule(t, css, sel)
		if strings.Contains(rule, "display: none") {
			t.Errorf("%s hides its slot instead of reserving it:\n%s", sel, rule)
		}
	}
	if uploading := cssRule(t, css, "#compose-uploading"); !strings.Contains(uploading, "min-height: var(--control-height)") {
		t.Errorf("the uploading line does not reserve the same track as the status block:\n%s", uploading)
	}
}

// TestAppCSSComposeReservedSlotsPinTheirChildren proves a reserved track is only
// reserved if what lands inside it brings no margin of its own. #compose-status
// has no border and no padding, so a swapped-in `<p class="saved">`/`<p
// class="error">` would have its UA margins collapse through the slot and grow
// the 36px track to roughly 68px, moving the footer — exactly the shift the
// reserved track exists to prevent. The reset below covers whatever element a
// response lands, and the scan fails any rule that gives a child of a reserved
// slot a margin back.
func TestAppCSSComposeReservedSlotsPinTheirChildren(t *testing.T) {
	css := servedStylesheet(t)
	rules := composeSectionRules(composeCSSSection(t, css))

	const reset = "#compose-status > *"
	if decls, ok := rules[reset]; !ok {
		t.Fatalf("app.css has no %q rule; a swapped-in paragraph would grow the reserved status track", reset)
	} else if !strings.Contains(decls, "margin: 0") {
		t.Errorf("%q does not zero the child's margin:\n%s", reset, decls)
	}

	for sel, decls := range rules {
		if !strings.Contains(sel, "#compose-status ") && !strings.Contains(sel, "#compose-uploading ") {
			continue
		}
		if !strings.Contains(decls, "margin: 0") {
			t.Errorf("%q gives a child of a reserved slot a margin, which grows the slot:\n%s", sel, decls)
		}
	}

	// The uploading line is itself a paragraph in the flow, so its own margin
	// comes off the shared indicator idiom rather than this surface.
	if idiom := cssRule(t, css, ".htmx-indicator"); !strings.Contains(idiom, "margin: 0") {
		t.Errorf("the indicator idiom does not zero the uploading line's own margin:\n%s", idiom)
	}
}

// composeSectionRules returns a stylesheet section's rules as exact selector to
// declaration block, with comments stripped and the width query's inner rules
// unwrapped, so a test can look a rule up by selector and scan every selector
// that reaches into an element.
func composeSectionRules(section string) map[string]string {
	for {
		start := strings.Index(section, "/*")
		if start < 0 {
			break
		}
		end := strings.Index(section[start:], "*/")
		if end < 0 {
			break
		}
		section = section[:start] + section[start+end+2:]
	}

	rules := make(map[string]string)
	for {
		open := strings.Index(section, "{")
		if open < 0 {
			return rules
		}
		sel := section[:open]
		if close := strings.LastIndex(sel, "}"); close >= 0 {
			sel = sel[close+1:]
		}
		section = section[open+1:]
		end := strings.Index(section, "}")
		if end < 0 {
			return rules
		}
		rules[strings.TrimSpace(sel)] = strings.TrimSpace(section[:end])
		section = section[end+1:]
	}
}

// TestComposeScriptRendersChosenFileNames proves the compose script owns the
// file-list rendering: it listens for change on the attachment input, builds
// list rows from the chosen files' names, and assembles them as DOM nodes
// rather than markup strings.
func TestComposeScriptRendersChosenFileNames(t *testing.T) {
	rec := get(t, "/static/compose.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	js := rec.Body.String()

	for _, want := range []string{
		`"[data-compose-files]"`,
		`"[data-compose-file-list]"`,
		`"change"`,
		`createElement("li")`,
		`file.name`,
		`files.length > 1`,
		`replaceChildren`,
	} {
		if !strings.Contains(js, want) {
			t.Errorf("compose.js missing %q", want)
		}
	}
	if strings.Contains(js, "innerHTML") {
		t.Error("compose.js builds the file list with innerHTML; construct DOM nodes instead")
	}
	// The form is swapped into #mail-pane after the script loads, so the handler
	// is delegated from the document rather than bound to the input.
	if !strings.Contains(js, `document.addEventListener("change"`) {
		t.Error("compose.js does not delegate the change handler from the document")
	}
}

// TestComposeScriptIsServedNotInlined proves the compose behaviour lives in the
// served script the layout loads on every page, not in an inline block the CSP
// would have to relax.
func TestComposeScriptIsServedNotInlined(t *testing.T) {
	page := get(t, "/login")
	if page.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", page.Code)
	}
	if !strings.Contains(page.Body.String(), `src="/static/compose.js"`) {
		t.Error("the layout does not load /static/compose.js")
	}
}
