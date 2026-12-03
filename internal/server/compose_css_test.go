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

// TestAppCSSStylesComposeSurface proves the stylesheet carries the compose
// section: the one-column row grid, the message box that grows into the height
// the page gives it, the attachment control with its file-selector button, and
// the compact file list the script fills. The `min-height: 40vh` this test used to
// pin is gone with the floor it asserted (TestAppCSSComposeMessageBoxFitsThePage).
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
		".compose-header",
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
	} else if margins := declaredVerticalMargins(decls); !zeroesWholeVerticalMargin(margins) {
		t.Errorf("%q does not zero the child's margin (%s), so a swapped-in paragraph's UA margin collapses through the slot and grows the reserved track:\n%s", reset, verticalMarginsName(margins), decls)
	}

	for sel, decls := range rules {
		if !strings.Contains(sel, "#compose-status ") && !strings.Contains(sel, "#compose-uploading ") {
			continue
		}
		// A child rule that states no margin inherits the reset; one that states a
		// non-zero vertical margin grows the slot. Read as a declaration, not as a
		// substring: `margin: 0 0 var(--space-1)` passes a grep for "margin: 0", and
		// `margin-top: var(--space-1)` passes a grep for "margin: 0" too, which is
		// why the longhands count as the same question. Every spelling the block
		// states is read, not the first one found: a block stating `margin: 0` and
		// then `margin-top: var(--space-1)` passes a first-match check and still
		// gives the child a top margin.
		if margins := nonzeroVerticalMargins(declaredVerticalMargins(decls)); len(margins) > 0 {
			t.Errorf("%q gives a child of a reserved slot the vertical margin %s: %q, which grows the slot:\n%s", sel, margins[0].property, margins[0].value, decls)
		}
	}

	// The uploading line is itself a paragraph in the flow, so its own margin
	// comes off the shared indicator idiom rather than this surface.
	idiom := cssRule(t, css, ".htmx-indicator")
	if margins := declaredVerticalMargins(idiom); !zeroesWholeVerticalMargin(margins) {
		t.Errorf("the indicator idiom does not zero the uploading line's own margin (%s), so the line adds a UA margin to its reserved track:\n%s", verticalMarginsName(margins), idiom)
	}
}

// verticalMarginProperties are the properties that state whether a box brings a
// vertical margin: the shorthand, the physical longhands and the logical ones.
// The sheet writes vertical margins as longhands in places, so a check that reads
// only `margin` answers a different question than the one it asks — a child rule
// stating `margin-top: var(--space-1)` would pass it.
var verticalMarginProperties = []string{
	"margin",
	"margin-block",
	"margin-block-start",
	"margin-block-end",
	"margin-top",
	"margin-bottom",
}

// declaredVerticalMargins returns every vertical margin a declaration block
// states, with the property each was spelled as. The whole list is returned, not
// the first spelling found: a block stating `margin: 0` and then `margin-top:
// var(--space-1)` resolves to a non-zero top margin, and a first-match read would
// pass the block CSS grows.
func declaredVerticalMargins(rule string) []verticalMargin {
	var margins []verticalMargin
	for _, candidate := range verticalMarginProperties {
		for _, value := range declaredValues(rule, candidate) {
			margins = append(margins, verticalMargin{property: candidate, value: value})
		}
	}
	return margins
}

// verticalMargin is one vertical margin a declaration block states, and the
// property it was spelled as.
type verticalMargin struct {
	property string
	value    string
}

// verticalSides returns the values a declaration gives the box's top and bottom
// margins, and whether it states each at all: a shorthand or the block-axis
// spelling states both, a longhand states one. The shorthand expands as CSS does
// — one value is all four sides, two are vertical then horizontal, three put the
// second on the inline axis, four run top, right, bottom, left — so `margin: 0
// auto` reads as a zeroed box rather than as a horizontal value. A value whose
// own parts hold spaces (a calc) is read as its space-separated parts and so
// fails closed.
func (m verticalMargin) verticalSides() (top, bottom string, statesTop, statesBottom bool) {
	sides := strings.Fields(m.value)
	switch m.property {
	case "margin":
		switch len(sides) {
		case 1, 2:
			return sides[0], sides[0], true, true
		case 3, 4:
			return sides[0], sides[2], true, true
		}
	case "margin-block":
		switch len(sides) {
		case 1:
			return sides[0], sides[0], true, true
		case 2:
			return sides[0], sides[1], true, true
		}
	case "margin-top", "margin-block-start":
		if len(sides) == 1 {
			return sides[0], "", true, false
		}
	case "margin-bottom", "margin-block-end":
		if len(sides) == 1 {
			return "", sides[0], false, true
		}
	}
	return "", "", false, false
}

// zeroesWholeVerticalMargin reports whether a block's stated vertical margins
// leave the box with no vertical margin at all: at least one declaration, and
// every one of them stating both sides and reading zero on each. It holds the
// reset to a declaration that covers the axis — `margin: 0`, `margin: 0 auto`,
// `margin-block: 0` — because a single side (`margin-top: 0`) leaves the other
// margin to the user agent, so a reset written that way is not yet a reset.
func zeroesWholeVerticalMargin(margins []verticalMargin) bool {
	if len(margins) == 0 {
		return false
	}
	for _, margin := range margins {
		top, bottom, statesTop, statesBottom := margin.verticalSides()
		if !statesTop || !statesBottom || top != "0" || bottom != "0" {
			return false
		}
	}
	return true
}

// nonzeroVerticalMargins returns the stated vertical margins that give the box a
// non-zero vertical side — the ones that grow a reserved track.
func nonzeroVerticalMargins(margins []verticalMargin) []verticalMargin {
	var nonzero []verticalMargin
	for _, margin := range margins {
		top, bottom, statesTop, statesBottom := margin.verticalSides()
		if (statesTop && top != "0") || (statesBottom && bottom != "0") {
			nonzero = append(nonzero, margin)
		}
	}
	return nonzero
}

// verticalMarginsName names what a block said about its vertical margin: each
// spelling with the value it states, or that it states none at all.
func verticalMarginsName(margins []verticalMargin) string {
	if len(margins) == 0 {
		return "no vertical margin stated"
	}
	stated := make([]string, 0, len(margins))
	for _, margin := range margins {
		stated = append(stated, margin.property+" "+margin.value)
	}
	return strings.Join(stated, ", ")
}

// TestDeclaredVerticalMarginsReadEverySpelling pins both directions of the
// reserved-slot read. Reading only the first spelling a block states lets a child
// evasion through (`margin: 0` then `margin-top: var(--space-1)` resolves to a top
// margin), and demanding the bare value "0" rejects a legitimate declaration
// (`margin: 0 auto` zeroes the vertical axis and centres the box). The reset keeps
// its narrower question: one spelling that covers both sides with zero.
func TestDeclaredVerticalMarginsReadEverySpelling(t *testing.T) {
	tests := []struct {
		name        string
		rule        string
		nonzero     string
		zeroesWhole bool
		reason      string
	}{
		{
			name:        "bare zero",
			rule:        "\tmargin: 0;\n",
			nonzero:     "no vertical margin stated",
			zeroesWhole: true,
			reason:      "the reset the sheet states gives the child no vertical margin",
		},
		{
			name:        "horizontal auto",
			rule:        "\tmargin: 0 auto;\n",
			nonzero:     "no vertical margin stated",
			zeroesWhole: true,
			reason:      "a centred box still has no vertical margin, so the slot is reserved",
		},
		{
			name:        "four components",
			rule:        "\tmargin: 0 auto 0 auto;\n",
			nonzero:     "no vertical margin stated",
			zeroesWhole: true,
			reason:      "both vertical components read zero",
		},
		{
			name:        "block axis",
			rule:        "\tmargin-block: 0;\n",
			nonzero:     "no vertical margin stated",
			zeroesWhole: true,
			reason:      "the logical spelling of the same reset",
		},
		{
			name:    "non-zero bottom",
			rule:    "\tmargin: 0 0 var(--space-1);\n",
			nonzero: "margin 0 0 var(--space-1)",
			reason:  "the third component is the bottom margin, so the slot grows",
		},
		{
			name:    "all auto",
			rule:    "\tmargin: auto;\n",
			nonzero: "margin auto",
			reason:  "auto is not zero: the UA margin the reset exists to remove is back",
		},
		{
			name:    "combined spelling",
			rule:    "\tmargin: 0;\n\tmargin-top: var(--space-1);\n",
			nonzero: "margin-top var(--space-1)",
			reason:  "every spelling counts, not the first one stated: CSS applies the longhand",
		},
		{
			name:    "one side is not a reset",
			rule:    "\tmargin-top: 0;\n",
			nonzero: "no vertical margin stated",
			reason:  "the bottom margin is left to the user agent, so this is not yet a reset",
		},
		{
			name:    "no margin at all",
			rule:    "\tpadding: 0;\n",
			nonzero: "no vertical margin stated",
			reason:  "a block that states none inherits the reset, so nothing grows the slot",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			margins := declaredVerticalMargins(tt.rule)
			if got := verticalMarginsName(nonzeroVerticalMargins(margins)); got != tt.nonzero {
				t.Errorf("the scan flags %q as growing the slot, want %q: %s", got, tt.nonzero, tt.reason)
			}
			if got := zeroesWholeVerticalMargin(margins); got != tt.zeroesWhole {
				t.Errorf("the scan reads the block as %v for the reset, want %v: %s", got, tt.zeroesWhole, tt.reason)
			}
		})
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
