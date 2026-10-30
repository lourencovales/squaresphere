package server_test

import (
	"io/fs"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSComposeSitsOnTheFormMeasure proves the compose surface stops at the
// grammar's form measure instead of stretching across the pane or the shell it
// renders in, and that the measure is stated once: if a row grew a width of its
// own the subject and the message would be slabs again while the address rows
// stayed narrow. A whole-page compose centres that capped column in the shell
// the way the help page and the login panel do.
func TestAppCSSComposeSitsOnTheFormMeasure(t *testing.T) {
	css := servedStylesheet(t)
	section := composeCSSSection(t, css)

	if rule := cssRule(t, css, ".compose"); !strings.Contains(rule, "max-width: var(--measure-form)") {
		t.Errorf(".compose does not take the grammar's form measure:\n%s", rule)
	}
	if got := composeMeasureDecls(section); got != 1 {
		t.Errorf("the compose section states %d measures, want the surface's single one", got)
	}
	for _, sel := range []string{".compose-grid", ".compose-field", ".compose-field-wide"} {
		if rule := cssRule(t, css, sel); strings.Contains(rule, "max-width") || strings.Contains(rule, "\n  width:") {
			t.Errorf("%s states a width of its own; the surface's measure already caps it:\n%s", sel, rule)
		}
	}

	// The address rows keep the 7rem label column DESIGN.md records; the wide
	// rows give the whole measure to the control.
	if field := cssRule(t, css, ".compose-field"); !strings.Contains(field, "grid-template-columns: 7rem minmax(0, 1fr)") {
		t.Errorf(".compose-field lost its 7rem label column:\n%s", field)
	}
	if wide := cssRule(t, css, ".compose-field-wide"); !strings.Contains(wide, "grid-template-columns: minmax(0, 1fr)") {
		t.Errorf(".compose-field-wide no longer gives the control the full measure:\n%s", wide)
	}

	page := cssRule(t, css, "#main > .compose")
	if !strings.Contains(page, "margin: var(--space-4) auto") {
		t.Errorf("a whole-page compose is not centred and set clear of the viewport edge:\n%s", page)
	}
	if inset := phoneRule(t, css, "#main > .compose"); !strings.Contains(inset, "padding-inline: var(--space-2)") {
		t.Errorf("a phone's whole-page compose has no inset, so its labels run to the window edge:\n%s", inset)
	}
}

// TestAppCSSComposeRhythmComesFromTheLadder proves every gap, inset and offset
// the compose section states is a rung of the spacing ladder rather than a
// number of its own, at both the desktop and the phone step of the grid.
func TestAppCSSComposeRhythmFromTheLadder(t *testing.T) {
	css := servedStylesheet(t)

	for _, want := range []struct{ sel, decl string }{
		{".compose-grid", "gap: var(--space-2)"},
		{".compose-field", "gap: var(--space-1) var(--space-4)"},
		{".compose-field-wide", "gap: var(--space-1)"},
		{".compose-file-control", "padding: var(--space-1)"},
		{".compose-file-control::file-selector-button", "padding: var(--space-1) var(--space-3)"},
		{".compose-file-list", "margin: var(--space-2) 0 0"},
		{".compose-actions", "gap: var(--space-2)"},
		{".compose-actions", "margin: var(--space-3) 0 0"},
	} {
		if rule := cssRule(t, css, want.sel); !strings.Contains(rule, want.decl) {
			t.Errorf("%s is not spaced from the ladder; missing %q:\n%s", want.sel, want.decl, rule)
		}
	}

	// Phone: the label moves above the control but the gap stays a rung, so the
	// narrow grid is the desktop grid rotated, not a second rhythm.
	if phone := phoneRule(t, css, ".compose-field"); !strings.Contains(phone, "gap: var(--space-1)") {
		t.Errorf("the phone compose row states its own gap:\n%s", phone)
	}
}

// TestAppCSSComposeActionsTakeTheControlScale proves the surface's link actions
// are the same target as its buttons. "Resume draft" and the two after-sending
// destinations are anchors, which the shared element rule does not match, so
// without a rule of their own they would paint at their text height beside a
// button of the scale's — and on a phone they would fall below the 44px target.
// The saved-draft notice's row is one wrapping row on a ladder gap, and the
// secondary treatment reaches it so Resume reads as the surface's secondary
// action rather than a bare link.
func TestAppCSSComposeActionsTakeTheControlScale(t *testing.T) {
	css := servedStylesheet(t)

	links := cssRule(t, css, ".compose a.btn-primary,\n.compose a.btn-secondary")
	for _, want := range []string{
		"display: inline-flex",
		"min-height: var(--control-height)",
		"padding: var(--control-pad-block) var(--control-pad-inline)",
	} {
		if !strings.Contains(links, want) {
			t.Errorf("the compose link actions are not on the control scale; missing %q:\n%s", want, links)
		}
	}

	secondary := cssRule(t, css, ".compose .btn-secondary")
	for _, want := range []string{"var(--surface-muted)", "var(--border-control)", "var(--radius)"} {
		if !strings.Contains(secondary, want) {
			t.Errorf("the secondary treatment does not reach the draft notice's action; missing %q:\n%s", want, secondary)
		}
	}

	if rule := cssRule(t, css, ".compose-draft-actions"); !strings.Contains(rule, "gap: var(--space-2)") {
		t.Errorf("the saved-draft actions are not spaced from the ladder:\n%s", rule)
	}

	touch := phoneRule(t, css, ".compose a.btn-primary,\n  .compose a.btn-secondary")
	if !strings.Contains(touch, "min-height: var(--control-height-touch)") {
		t.Errorf("a phone keeps the compact step for a link action:\n%s", touch)
	}
}

// TestAppCSSLoginPanelComposesFromTheGrammar proves the login panel's inset and
// its internal rhythm come from the ladder, and that the field rows take their
// box from the shared control scale instead of restating a height or a padding
// of their own.
func TestAppCSSLoginPanelComposesFromTheGrammar(t *testing.T) {
	css := servedStylesheet(t)

	if rule := cssRule(t, css, ".login"); !strings.Contains(rule, "padding: var(--space-4)") {
		t.Errorf(".login states a panel inset that is not a rung:\n%s", rule)
	}
	if rule := cssRule(t, css, ".login h1"); !strings.Contains(rule, "margin: 0 0 var(--space-4)") {
		t.Errorf(".login h1 does not space its heading from the ladder:\n%s", rule)
	}
	field := cssRule(t, css, ".login-field")
	for _, want := range []string{"gap: var(--space-1)", "margin: 0 0 var(--space-3)"} {
		if !strings.Contains(field, want) {
			t.Errorf(".login-field is not spaced from the ladder; missing %q:\n%s", want, field)
		}
	}
	input := cssRule(t, css, ".login-field input")
	if strings.Contains(input, "padding") {
		t.Errorf(".login-field input overrides the control scale's padding:\n%s", input)
	}
	if !strings.Contains(input, "width: 100%") {
		t.Errorf(".login-field input no longer fills the capped panel:\n%s", input)
	}
	if rule := cssRule(t, css, ".login .error"); !strings.Contains(rule, "margin: 0 0 var(--space-4)") {
		t.Errorf("the login error line is not spaced from the ladder:\n%s", rule)
	}
}

// TestComposeTemplateKeepsTheMeasuredSection proves the markup the cap is
// declared on holds the whole surface: the form, its actions row and the status
// line render inside #compose, and the sent completion keeps its own section
// around its summary and actions. A row moved out of the section would render at
// the pane's full width again.
func TestComposeTemplateKeepsTheMeasuredSection(t *testing.T) {
	src, err := fs.ReadFile(webmail.Templates(), "partials/compose.html")
	if err != nil {
		t.Fatalf("read partials/compose.html: %v", err)
	}
	partial := string(src)

	form := defineBlock(t, partial, "compose")
	if got := strings.Count(form, "<section"); got != 1 {
		t.Errorf("the compose view renders %d sections, want the one the measure is declared on:\n%s", got, form)
	}
	inside := sectionBody(t, form, `<section id="compose"`)
	for _, want := range []string{`<form method="post" action="/compose/draft"`, `class="compose-grid"`, `<div class="compose-actions">`, `<div id="compose-status"`} {
		if !strings.Contains(inside, want) {
			t.Errorf("the compose section does not hold %q:\n%s", want, inside)
		}
	}

	sent := defineBlock(t, partial, "compose-sent")
	if got := strings.Count(sent, "<section"); got != 1 {
		t.Errorf("the sent completion renders %d sections, want one measured section:\n%s", got, sent)
	}
	summary := sectionBody(t, sent, `<section id="compose-sent"`)
	for _, want := range []string{`class="compose-sent-summary"`, `class="compose-actions"`} {
		if !strings.Contains(summary, want) {
			t.Errorf("the sent completion's section does not hold %q:\n%s", want, summary)
		}
	}
}

// composeMeasureDecls counts the rules in a section that state a measure of
// their own. The 48rem width query is not one: it is the one breakpoint, and the
// count is about what the rules inside it say.
func composeMeasureDecls(section string) int {
	decls := 0
	for line := range strings.SplitSeq(section, "\n") {
		if strings.HasPrefix(line, "  max-width:") {
			decls++
		}
	}
	return decls
}

// defineBlock returns one {{define "name"}}…{{end}} block of a template file, so
// an assertion names the view it belongs to instead of matching anywhere in the
// file.
func defineBlock(t *testing.T, partial, name string) string {
	t.Helper()
	start := strings.Index(partial, `{{define "`+name+`"}}`)
	if start < 0 {
		t.Fatalf("partials/compose.html has no %q template", name)
	}
	block := partial[start:]
	body := block[len(`{{define "`+name+`"}}`):]
	if end := strings.Index(body, `{{define "`); end >= 0 {
		block = block[:len(block)-len(body)+end]
	}
	return block
}

// sectionBody returns what a section holds: the markup between its opening tag
// and its closing tag.
func sectionBody(t *testing.T, block, opening string) string {
	t.Helper()
	start := strings.Index(block, opening)
	if start < 0 {
		t.Fatalf("no %q section in:\n%s", opening, block)
	}
	body := block[start:]
	tagEnd := strings.Index(body, ">")
	if tagEnd < 0 {
		t.Fatalf("the %q opening tag is not terminated", opening)
	}
	body = body[tagEnd:]
	end := strings.LastIndex(body, "</section>")
	if end < 0 {
		t.Fatalf("the %q section is not closed", opening)
	}
	return body[:end]
}
