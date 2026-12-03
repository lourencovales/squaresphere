package server_test

import (
	"io/fs"
	"slices"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSComposeTakesTheSurfaceColumn proves the compose surface is a
// surface, not a field: it takes the page column's two form measures and the pane
// gap on the whole-page route and the whole work area inside the mailbox pane
// (ticket 13), instead of the single field measure that made a 2560-wide screen
// show a 480px strip. The measure is stated once per home — the page column on
// the page route, the pane inside the mailbox — and every row of the form takes
// that one measure, so a second left edge cannot appear. This replaces the
// three-width shape it used to pin, where the address rows kept --measure-form
// and only the subject and message rows took the surface's column (design triage
// 2026-12-02, decision 6; the rows' own measure is asserted by
// TestAppCSSComposeFieldsShareTheSurfaceMeasure).
func TestAppCSSComposeTakesTheSurfaceColumn(t *testing.T) {
	css := servedStylesheet(t)
	section := composeCSSSection(t, css)

	page := cssRule(t, css, ".compose")
	if want := "max-width: calc(var(--measure-form) * 2 + var(--pane-gap))"; !strings.Contains(page, want) {
		t.Errorf(".compose does not take the page column: missing %q:\n%s", want, page)
	}
	if pane := cssRule(t, css, ".mail-pane > .compose"); !strings.Contains(pane, "max-width: none") {
		t.Errorf("a compose inside the mailbox pane is still a strip, not the pane's content:\n%s", pane)
	}
	// The surface's two homes and the rows' release of the primitive's cap: any
	// other max-width in the section is a measure of a row's own.
	if got := composeMeasureDecls(section); got != 3 {
		t.Errorf("the compose section states %d max-widths, want the surface's two homes and the rows' single `none`", got)
	}
	if rule := cssRule(t, css, ".compose-grid"); strings.Contains(rule, "max-width") || strings.Contains(rule, "\n  width:") {
		t.Errorf(".compose-grid states a width of its own; the surface's measure already caps it:\n%s", rule)
	}
	// The rows are the shared .field primitive, which states the row itself; the
	// surface carries no label column and no per-row width.

	centred := cssRule(t, css, "#main > .compose")
	if !strings.Contains(centred, "margin: var(--space-4) auto") {
		t.Errorf("a whole-page compose is not centred and set clear of the viewport edge:\n%s", centred)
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
		{".compose-format", "margin: 0 0 var(--space-3)"},
		{".compose-file-control", "padding: var(--space-1)"},
		{".compose-file-control::file-selector-button", "margin-right: var(--space-2)"},
		{".compose-file-list", "margin: var(--space-2) 0 0"},
		{".compose-actions", "gap: var(--space-2)"},
		{".compose-actions", "margin: var(--space-3) 0 0"},
	} {
		if rule := cssRule(t, css, want.sel); !strings.Contains(rule, want.decl) {
			t.Errorf("%s is not spaced from the ladder; missing %q:\n%s", want.sel, want.decl, rule)
		}
	}

	// The grid states no gap of its own: the rows are .field rows, so their bottom
	// margin is the section's one spacing authority, and a gap here would add to
	// it and leave the margin-less fieldset a rung apart from the rows.
	if grid := cssRule(t, css, ".compose-grid"); strings.Contains(grid, "gap:") {
		t.Errorf(".compose-grid states a gap on top of the rows' own margins:\n%s", grid)
	}

	// Phone: the rows are the same .field rows at the same rungs, so the narrow
	// form is the desktop form rotated, not a second rhythm.
	if phone := phoneRule(t, css, ".field"); !strings.Contains(phone, "flex-direction: column") {
		t.Errorf("the phone field row is not the stacked row every width has:\n%s", phone)
	}
}

// TestAppCSSComposeActionsTakeTheControlScale proves the surface's link actions
// are the same target as its buttons. "Resume draft" and the two after-sending
// destinations are anchors, which the shared element rule does not match, so
// without the scale's anchor branch they would paint at their text height beside
// a button of the scale's — and on a phone they would fall below the 44px target.
// The saved-draft notice's row is one wrapping row on a ladder gap, and the
// secondary treatment reaches it so Resume reads as the surface's secondary
// action rather than a bare link.
func TestAppCSSComposeActionsTakeTheControlScale(t *testing.T) {
	css := servedStylesheet(t)

	// The box is the shared scale's now, which composes every anchor-button; the
	// assertion is that this surface's links are covered by it, not that compose
	// restates a box for them.
	for _, class := range []string{".btn-primary", ".btn-secondary"} {
		if !slices.ContainsFunc(selectorBranches(controlScaleSelector(t, css)), func(branch string) bool {
			return strings.HasPrefix(branch, "a:") && strings.Contains(branch, class)
		}) {
			t.Errorf("the control scale does not reach an anchor carrying %s, so a compose link action is not on the scale", class)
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

	// The phone's touch step is the scale's too, so a link action and a button
	// action are the same target at every width.
	if touch := phoneRuleBody(t, css, controlScaleSelector(t, css)); !strings.Contains(touch, "min-height: var(--control-height-touch)") {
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
	// The panel's two rows are the shared .field primitive, so the surface states
	// no field box of its own; that row is pinned by TestAppCSSFieldIsOnePrimitive.
	if rule := cssRule(t, css, ".login .error"); !strings.Contains(rule, "margin: 0 0 var(--space-4)") {
		t.Errorf("the login error line is not spaced from the ladder:\n%s", rule)
	}
}

// TestAppCSSLoginFieldsTakeTheSharedControlBox proves the panel's controls take
// their box from the shared control scale and their width from the field row's
// column stretch, not from a login rule: the deleted `.login-field input` had to
// spell out `width: 100%` because its row was not a flex column yet, and a login
// selector restating a width or a padding would split the two again.
func TestAppCSSLoginFieldsTakeTheSharedControlBox(t *testing.T) {
	css := servedStylesheet(t)

	for line := range strings.SplitSeq(loginCSSSection(t, css), "\n") {
		sel := strings.TrimSuffix(line, "{")
		if sel == line || strings.HasPrefix(line, " ") || !strings.Contains(sel, "input") {
			continue
		}
		t.Errorf("the login surface styles %q; the field row gives the control its box", strings.TrimSpace(sel))
	}

	// The fill the deleted rule declared is the shared row's: a column flex box
	// stretches its children across the row, so the control cannot be narrower
	// than the field.
	if field := cssRule(t, css, ".field"); !strings.Contains(field, "flex-direction: column") {
		t.Errorf("the login rows' control has no column to stretch across:\n%s", field)
	}
}

// loginCSSSection returns the `/* == surface: login == */` block, so an
// assertion about the login surface reads only the rules that surface states.
func loginCSSSection(t *testing.T, css string) string {
	t.Helper()
	banner := strings.Index(css, "/* == surface: login == */")
	if banner < 0 {
		t.Fatalf("app.css has no /* == surface: login == */ banner")
	}
	section := css[banner:]
	if next := strings.Index(section[1:], "/* == "); next >= 0 {
		section = section[:next+1]
	}
	return section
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
