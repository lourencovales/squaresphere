package server_test

import (
	"io/fs"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestComposeActionsPrecedeTheFields proves the compose page's one action row —
// Save draft beside Send — sits in the markup above the fields and inside the
// form that submits them (design triage 2026-12-02, decision 6: the actions move
// up beside the "New message" title so they never fall below the fold). Because
// the row moves on screen it has to move in the document too: a row left last in
// the markup and lifted by a CSS `order` would put keyboard focus and
// screen-reader order out of step with what is drawn (WCAG 2.4.3).
//
// The price, stated in the commit body: the user now reaches Send before the
// fields. Two earlier properties are held beside it, because they are what the
// move could break — the row stays inside the form (so the buttons still submit
// it and hx-disable="find button" still finds them), and Save draft stays the
// first submit button in document order, so implicit submission from a field
// still saves a draft rather than sending.
func TestComposeActionsPrecedeTheFields(t *testing.T) {
	partial, err := fs.ReadFile(webmail.Templates(), "partials/compose.html")
	if err != nil {
		t.Fatalf("read partials/compose.html: %v", err)
	}
	block := defineBlock(t, string(partial), "compose")

	form := strings.Index(block, `<form method="post" action="/compose/draft"`)
	if form < 0 {
		t.Fatal("the compose form is not the draft form the actions submit")
	}
	end := strings.Index(block[form:], "</form>")
	if end < 0 {
		t.Fatal("the compose form is never closed")
	}
	formEnd := form + end

	actions := strings.Index(block, `<div class="compose-actions">`)
	if actions < 0 {
		t.Fatal(`the compose markup has no <div class="compose-actions"> row`)
	}
	firstField := strings.Index(block, `<div class="field`)
	if firstField < 0 {
		t.Fatal("the compose markup states no field row")
	}

	if actions < form || actions > formEnd {
		t.Errorf("the action row sits outside the compose form, so its buttons no longer submit it")
	}
	if actions > firstField {
		t.Errorf("the action row (offset %d) comes after the first field (offset %d): the row moves on screen, so it moves in document order too", actions, firstField)
	}

	save := strings.Index(block, `<button type="submit" class="btn-secondary">Save draft</button>`)
	send := strings.Index(block, `<button type="submit" class="btn-primary" formaction="/compose/send"`)
	if save < 0 || send < 0 {
		t.Fatalf("the action row does not carry both Save draft (%d) and Send (%d)", save, send)
	}
	if save > send {
		t.Errorf("Save draft (offset %d) no longer precedes Send (%d): implicit submission from a field would send the message instead of saving it", save, send)
	}
	// The attributes that make the row the form's actions travel with it.
	for _, want := range []string{`hx-post="/compose/send"`, `hx-disable="this"`} {
		if !strings.Contains(block[actions:formEnd], want) {
			t.Errorf("the moved action row lost %q", want)
		}
	}
}

// TestAppCSSComposeFieldsShareTheSurfaceMeasure proves every field of the compose
// form takes the form's one measure, so a single left edge runs down the page
// (design triage 2026-12-02, decision 6). The rows are the shared .field
// primitive, which caps itself at --measure-form; in compose that cap released,
// and no row states a narrower measure of its own. The old three-width shape —
// the address rows at --measure-form, the content rows at the surface column —
// is what this replaces.
func TestAppCSSComposeFieldsShareTheSurfaceMeasure(t *testing.T) {
	css := servedStylesheet(t)
	section := composeCSSSection(t, css)

	rows := cssRule(t, css, ".compose .field")
	if !strings.Contains(rows, "max-width: none") {
		t.Errorf("the compose rows keep the field primitive's --measure-form cap, so To/Cc/Bcc stay narrower than Subject and Message:\n%s", rows)
	}

	// Every measure the section states is the surface's own, or the release of a
	// row's. A narrower one would be a second left edge.
	for line := range strings.SplitSeq(section, "\n") {
		decl := strings.TrimSuffix(strings.TrimSpace(line), ";")
		if !strings.HasPrefix(decl, "max-width:") {
			continue
		}
		switch {
		case decl == "max-width: none":
		case strings.Contains(decl, "calc(var(--measure-form) * 2 + var(--pane-gap))"):
		default:
			t.Errorf("the compose section states a measure of its own: %q", decl)
		}
	}
}

// TestAppCSSComposeMessageBoxFitsThePage proves the message box takes the height
// the page has to give it instead of a floor of its own: the section, its form
// and the row the box sits in are one column that stretches into the shell's
// slack, and the box grows into what is left. A 40vh floor plus the rows above it
// put the bottom of the box under the sticky footer at 1440x900 — the box was cut
// on first view, which is the defect this replaces.
func TestAppCSSComposeMessageBoxFitsThePage(t *testing.T) {
	css := servedStylesheet(t)

	if box := cssRule(t, css, ".compose textarea"); strings.Contains(box, "40vh") {
		t.Errorf("the message box still states a viewport-height floor:\n%s", box)
	}
	if !strings.Contains(css, "#main:has(> .compose)") {
		t.Error("the shell does not spend its height on a whole-page compose, so the form has no space to fit into")
	}

	page := cssRule(t, css, "#main > .compose")
	for _, want := range []string{"flex: 1 1 auto", "display: flex", "flex-direction: column"} {
		if !strings.Contains(page, want) {
			t.Errorf("a whole-page compose does not take the height the shell gives it; missing %q:\n%s", want, page)
		}
	}
	if !strings.Contains(css, "\n#main > .compose > form {\n") {
		t.Error("the compose form is not a column of the page's height, so nothing below it can grow")
	}

	box := cssRule(t, css, ".compose textarea")
	if !strings.Contains(box, "flex: 1 1 auto") {
		t.Errorf("the message box does not grow into the space the row leaves it:\n%s", box)
	}
	if !strings.Contains(box, "min-height: var(--control-height-touch)") {
		t.Errorf("the message box has no floor on the control scale:\n%s", box)
	}
}
