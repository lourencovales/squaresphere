package server_test

import (
	"io/fs"
	"strconv"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSAccountPagesAreOneMeasuredColumn proves settings, contacts and
// filters compose from the grammar's page shape: one column, two form measures
// wide, centred in the shell and spaced by the rhythm ladder. Before it, these
// three surfaces had no page rule at all, so a fieldset stretched across the
// whole shell. The column is asserted on `.page` itself because the one surface
// that composes its own way inside it — settings, two columns of form measure —
// and the one that takes it whole — contacts, one stack — both start here
// (TestAppCSSSettingsComposesTwoColumns, TestAppCSSContactsStacksUnderThePageColumn).
func TestAppCSSAccountPagesAreOneMeasuredColumn(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".page")
	for _, want := range []string{
		"max-width: var(--measure-page)",
		"margin-inline: auto",
		"padding: var(--space-3)",
		"gap: var(--pane-gap)",
	} {
		if !strings.Contains(page, want) {
			t.Errorf(".page does not carry the account pages' grammar; missing %q:\n%s", want, page)
		}
	}

	// Each surface that composes inside the column says how its own panels sit in
	// it. Contacts states nothing and takes the column whole, one stack
	// (TestAppCSSContactsStacksUnderThePageColumn).
	for _, sel := range []string{".settings.page", ".filters.page"} {
		if !strings.Contains(css, "\n"+sel+" {\n") {
			t.Errorf("app.css has no %q rule, so the surface never joins the page column", sel)
		}
	}
}

// cssRem returns the rem value of a custom property on :root, so an assertion
// about a measure compares numbers instead of restating them.
func cssRem(t *testing.T, root, name string) float64 {
	t.Helper()
	value, ok := strings.CutSuffix(strings.TrimSuffix(cssValue(t, root, name), ";"), "rem")
	if !ok {
		t.Fatalf("%s is not a rem value", name)
	}
	rem, err := strconv.ParseFloat(value, 64)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return rem
}

// TestAppCSSSettingsComposesTwoColumns proves the preferences panel and the
// send-as identities sit side by side at the form measure instead of stacking
// down one full-width block, and that the page's heading, notices and closing
// reminders band span the page rather than one column.
func TestAppCSSSettingsComposesTwoColumns(t *testing.T) {
	css := servedStylesheet(t)
	settings := cssRule(t, css, ".settings.page")
	if !strings.Contains(settings, "grid-template-columns: repeat(2, minmax(0, var(--measure-form)))") {
		t.Errorf(".settings.page is not two form-measure columns:\n%s", settings)
	}

	full := strings.Join([]string{
		".settings.page > h1,",
		".settings.page > .settings-saved,",
		".settings.page > .settings-error,",
		".settings.page > .settings-reminders",
	}, "\n")
	if !strings.Contains(css, "\n"+full+" {\n") {
		t.Errorf("the settings heading, notices and reminders do not span both columns:\n%s", full)
	}

	// The panels cap at the form measure, and they say so by naming the token:
	// the token's value is pinned once on :root (TestAppCSSRootDeclarationsAre
	// Inventoried), so repeating the number here would be a spelling test.
	if fieldset := cssRule(t, css, ".settings fieldset"); !strings.Contains(fieldset, "max-width: var(--measure-form)") {
		t.Errorf(".settings fieldset no longer caps a panel at --measure-form:\n%s", fieldset)
	}
}

// cssRemResolved is cssRem for a token that names another token: --pane-gap is
// var(--space-3), so a sum of tokens has to read the rung it points at rather
// than fail on the spelling.
func cssRemResolved(t *testing.T, root, name string) float64 {
	t.Helper()
	value := strings.TrimSuffix(cssValue(t, root, name), ";")
	for inner, ok := strings.CutPrefix(value, "var("); ok; inner, ok = strings.CutPrefix(value, "var(") {
		ref, _, found := strings.Cut(inner, ")")
		if !found {
			t.Fatalf("%s is an unterminated var(): %q", name, value)
		}
		name = strings.TrimSpace(ref)
		value = strings.TrimSuffix(cssValue(t, root, name), ";")
	}
	rem, ok := strings.CutSuffix(value, "rem")
	if !ok {
		t.Fatalf("%s resolves to %q, which is not a rem value", name, value)
	}
	parsed, err := strconv.ParseFloat(rem, 64)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return parsed
}

// TestAppCSSContactsSplitsAtTheDerivedBreakpoint proves the contacts page is
// the form beside the address book above a breakpoint the sheet derives, not one
// it picked: the smallest section width at which the form's measure, the gap and
// the list's floor fit inside the page column's content box. The assertions are
// that sum, read off :root, so a change to any of its four terms moves the query
// with it instead of leaving a stale round number behind (the sheet reversed a
// single-column decision here: a form beside a list whose column held only "No
// contacts." was a long form balanced against one line, and a list column floored
// at the contact list's own measure is not that shape).
func TestAppCSSContactsSplitsAtTheDerivedBreakpoint(t *testing.T) {
	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")

	form := cssRemResolved(t, root, "--measure-form")
	gap := cssRemResolved(t, root, "--pane-gap")
	listFloor := cssRemResolved(t, root, "--measure-contact-list-min")
	inset := cssRemResolved(t, root, "--space-3") // .page's padding, both sides

	// The section's content box is its width less that inset, and its width is
	// the viewport up to --measure-page, so the first viewport at which
	// form + gap + list floor fit is exactly this sum.
	breakpoint := form + gap + listFloor + 2*inset
	query := "min-width: " + strconv.FormatFloat(breakpoint, 'f', -1, 64) + "rem"

	block := widthQueryContaining(t, css, "@media ("+query+") {", ".contacts.page {")

	for _, want := range []string{
		"grid-template-columns: var(--measure-form) minmax(0, 1fr)",
		"gap: var(--pane-gap)",
		"align-items: start",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the wide contacts shape is not %q:\n%s", want, block)
		}
	}

	// The form is the left column and spans the two rows the right column needs;
	// the strip and the list are the right column, so the strip — which filters
	// the list — sits directly above it. The form is left because the template
	// draws it first: moving the list left would put visual order against the
	// focus order (WCAG 1.3.2).
	for _, want := range []string{
		".contacts.page > #contact-form {",
		"grid-column: 1;",
		"grid-row: span 2;",
		".contacts.page > .contacts-search,",
		".contacts.page > .contacts-list {",
		"grid-column: 2;",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the wide contacts columns are not placed as the focus order puts them; missing %q:\n%s", want, block)
		}
	}

	// The list track is minmax(0, 1fr), never a bare 1fr: a long email or a long
	// organization would otherwise force the track wider than its share and the
	// section would scroll sideways.
	if strings.Contains(block, "1fr) minmax") && !strings.Contains(block, "minmax(0, 1fr)") {
		t.Errorf("the list track has no zero minimum, so a long value can force overflow:\n%s", block)
	}

	// The breakpoint is a desktop courtesy, not a phone's: it clears the 48rem
	// phone query, so a tablet at 768 stays one column.
	if breakpoint <= 48 {
		t.Errorf("the two columns appear at %grem, at or below the phone breakpoint", breakpoint)
	}
}

// TestAppCSSTemplateOrderMatchesTheWideContactsLayout holds the template's
// source order to the wide layout's visual order. The contacts page is a
// two-column grid above its breakpoint: the form is the left column and the
// search strip sits above the list in the right one. A grid placement can put
// the strip visually first while the markup still draws it first too, and then
// a keyboard or screen-reader user meets the columns in the opposite order to a
// sighted one (WCAG 1.3.2). Neither half can drift alone: this reads the partial
// and the stylesheet and requires them to state the same order — form, then
// search, then list — with the form in column 1 and the strip and list in
// column 2.
func TestAppCSSTemplateOrderMatchesTheWideContactsLayout(t *testing.T) {
	partial, err := fs.ReadFile(webmail.Templates(), "partials/contacts.html")
	if err != nil {
		t.Fatalf("read partials/contacts.html: %v", err)
	}
	markup := string(partial)

	form := strings.Index(markup, `<form class="contact-form panel"`)
	search := strings.Index(markup, `<form class="contacts-search"`)
	list := strings.Index(markup, `{{template "contacts-list" .}}`)
	if form < 0 || search < 0 || list < 0 {
		t.Fatalf("the contacts partial no longer draws its form (%d), search strip (%d) and list (%d)", form, search, list)
	}
	if !(form < search && search < list) {
		t.Errorf("the contacts markup draws form %d, search strip %d, list %d: the wide layout reads form, strip, list left-to-right and top-to-bottom, so the source order must match it (WCAG 1.3.2)", form, search, list)
	}

	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")
	breakpoint := cssRemResolved(t, root, "--measure-form") + cssRemResolved(t, root, "--pane-gap") +
		cssRemResolved(t, root, "--measure-contact-list-min") + 2*cssRemResolved(t, root, "--space-3")
	query := "min-width: " + strconv.FormatFloat(breakpoint, 'f', -1, 64) + "rem"
	block := widthQueryContaining(t, css, "@media ("+query+") {", ".contacts.page {")

	// Both column placements are read as the block's text: the rules are indented
	// inside the width query, so cssRule's unindented `\n}` never terminates them.
	if !strings.Contains(block, ".contacts.page > #contact-form {\n    grid-column: 1;") {
		t.Errorf("the form is not the wide layout's first column, so the template's order no longer matches the visual one:\n%s", block)
	}
	if !strings.Contains(block, ".contacts.page > .contacts-search,\n  .contacts.page > .contacts-list {\n    grid-column: 2;") {
		t.Errorf("the strip and the list are not the wide layout's second column, so the template's order no longer matches the visual one:\n%s", block)
	}
}

// TestAppCSSContactsStacksBelowTheBreakpoint proves the other half of the shape:
// below the derived breakpoint the page is the shared column and no part of it
// caps itself, so the form, the strip and the list each take the column's whole
// width. A 480px panel inside a 712px column was the void the surface was
// reported for, so the caps and the fields' own cap are what this holds.
func TestAppCSSContactsStacksBelowTheBreakpoint(t *testing.T) {
	css := servedStylesheet(t)

	page := cssRule(t, css, ".page")
	for _, want := range []string{"display: flex", "flex-direction: column", "max-width: var(--measure-page)"} {
		if !strings.Contains(page, want) {
			t.Errorf("the stacked contacts shape is not the page column; missing %q:\n%s", want, page)
		}
	}

	// The section is a grid inside the query and nowhere else: a base rule would
	// split the column at every width.
	if strings.Contains(css, "\n.contacts.page {\n") {
		t.Errorf("app.css gives the contacts page a composition outside its width query:\n%s", css)
	}

	for _, capped := range []string{"\n.contacts-search {\n  max-width", "\n.contact-form {\n  max-width"} {
		if strings.Contains(css, capped) {
			t.Errorf("a contacts part caps itself at the form measure, which leaves the void beside it below the breakpoint: %q", capped)
		}
	}

	// The rows fill the panel at every width: above the breakpoint the panel *is*
	// the form measure, below it the panel is the column.
	if fields := cssRule(t, css, ".contact-form .field"); !strings.Contains(fields, "max-width: none") {
		t.Errorf("the contact form's rows keep the field primitive's cap, so they sit in a wider panel:\n%s", fields)
	}
}

// TestAppCSSContactsRowsShowTheMatchedFieldsOnlyWhileFiltered proves a contact's
// row is its name and its action, and that the strip's query brings back the
// fields a match can hide in. The list is searched over the organization, job
// title, note, every address, every email and every phone (filterContacts), so a
// row that always showed only the name would answer a search with a result whose
// reason is invisible. The muted fields are therefore inside the template's query
// guard, not beside it.
func TestAppCSSContactsRowsShowTheMatchedFieldsOnlyWhileFiltered(t *testing.T) {
	partial, err := fs.ReadFile(webmail.Templates(), "partials/contacts.html")
	if err != nil {
		t.Fatalf("read partials/contacts.html: %v", err)
	}
	markup := string(partial)

	start := strings.Index(markup, `<li class="contact-row">`)
	if start < 0 {
		t.Fatal("the contacts list draws no row")
	}
	end := strings.Index(markup[start:], "</li>")
	if end < 0 {
		t.Fatal("a contact row is not closed")
	}
	row := markup[start : start+end]

	guard := strings.Index(row, "{{if $.Query}}")
	emails := strings.Index(row, `class="contact-emails"`)
	org := strings.Index(row, `class="contact-org"`)
	action := strings.Index(row, "<button")
	if guard < 0 {
		t.Error("a contact row shows its fields at every width; the list is searched on more than the name, so an unfiltered row should be the name and its action")
	} else if !(guard < emails && emails < org && org < action) {
		t.Errorf("the row's muted fields are not the ones the query brings back (guard %d, emails %d, org %d, action %d):\n%s", guard, emails, org, action, row)
	}
	if strings.Count(row, "{{end}}") < 2 {
		t.Errorf("the query guard does not close before the action:\n%s", row)
	}

	// The name leads every row, unfiltered, because a name is what the list is for.
	if name := strings.Index(row, `class="contact-name"`); name < 0 || (guard >= 0 && name > guard) {
		t.Errorf("the name is not the row's unguarded content:\n%s", row)
	}

	// The action names the contact it acts on: the visible text is one word.
	if !strings.Contains(row, `aria-label="Edit {{.DisplayName}}"`) {
		t.Errorf("the row's Edit control does not name the contact it edits:\n%s", row)
	}

	// The muted treat is what marks the fields as metadata rather than the row.
	if css := servedStylesheet(t); !strings.Contains(css, "\n.contact-emails,\n.contact-org {\n") {
		t.Error("app.css no longer paints the filtered row's fields as muted metadata")
	}
}

// widthQueryContaining returns the body of the width query whose prelude is
// `open` when that query states a rule for marker, so an assertion stays on the
// query that owns the rule rather than on the first width query in the sheet.
func widthQueryContaining(t *testing.T, css, open, marker string) string {
	t.Helper()
	for rest := css; ; {
		at := strings.Index(rest, open)
		if at < 0 {
			t.Fatalf("app.css has no %q query stating %q", open, marker)
		}
		block, tail, ok := bracedBlock(rest[at+len(open):])
		if !ok {
			t.Fatalf("%q block is not terminated", open)
		}
		if strings.Contains(block, marker) {
			return block
		}
		rest = tail
	}
}

// TestAppCSSFiltersComposesPanelsWithinTheMeasure proves the filters page is one
// column of panels on the page's ladder, that its prose keeps the reading
// measure, and that a rule reads as a sub-panel of the builder whose controls
// wrap instead of overflowing.
func TestAppCSSFiltersComposesPanelsWithinTheMeasure(t *testing.T) {
	css := servedStylesheet(t)
	filters := cssRule(t, css, ".filters.page")
	if !strings.Contains(filters, "gap: var(--pane-gap)") {
		t.Errorf(".filters.page does not space its panels on the ladder:\n%s", filters)
	}

	panels := strings.Join([]string{
		".filters-scripts,",
		".filters-editor,",
		".filters-builder",
	}, "\n")
	if !strings.Contains(css, "\n"+panels+" {\n") {
		t.Fatalf("the filters panels have no shared rule:\n%s", panels)
	}
	if rule := cssRule(t, css, panels); !strings.Contains(rule, "min-width: 0") {
		t.Errorf("the filters panels no longer shrink on the page column:\n%s", rule)
	}
	partial, err := fs.ReadFile(webmail.Templates(), "partials/filters.html")
	if err != nil {
		t.Fatalf("read partials/filters.html: %v", err)
	}
	for _, want := range []string{
		`class="filters-scripts panel"`,
		`class="filters-editor panel"`,
		`class="filters-builder panel"`,
	} {
		if !strings.Contains(string(partial), want) {
			t.Errorf("a filters panel does not name the shared panel class; missing %q", want)
		}
	}

	if hint := cssRule(t, css, ".filters-hint"); !strings.Contains(hint, "max-width: var(--measure-prose)") {
		t.Errorf("the filters explanation is uncapped, so it runs the page's width:\n%s", hint)
	}

	if rule := cssRule(t, css, ".filters-rule"); !strings.Contains(rule, "background: var(--surface-muted)") {
		t.Errorf("a rule does not read as a sub-panel of the builder:\n%s", rule)
	}

	row := cssRule(t, css, ".filters-row")
	if !strings.Contains(row, "gap: var(--space-2) var(--space-3)") {
		t.Errorf("a rule row left the rhythm ladder:\n%s", row)
	}
	// The row wraps inside its controls column rather than the card (ticket
	// 08 replaced the row's own `flex-wrap: wrap` with the grid below); the
	// wrap itself is asserted where it now lives.
	if controls := cssRule(t, css, ".filters-row-controls"); !strings.Contains(controls, "flex-wrap: wrap") {
		t.Errorf("a rule row's controls cannot wrap, so four of them overflow the fieldset on a phone:\n%s", controls)
	}
}

// TestAppCSSFiltersFieldsFillTheirPanels proves the editor's fields share one
// width and the Scripts panel's controls span the panel: a 475px name input over
// a 1152px textarea, and a picker row occupying ~200px of a 1152px fieldset, are
// the drift the .field primitive and one row layout exist to end.
func TestAppCSSFiltersFieldsFillTheirPanels(t *testing.T) {
	css := servedStylesheet(t)

	field := cssRule(t, css, ".filters-editor .field")
	if !strings.Contains(field, "max-width: none") {
		t.Errorf("the Script name row keeps the form measure instead of the editor's width:\n%s", field)
	}

	row := cssRule(t, css, ".filters-scripts-row")
	for _, want := range []string{"display: flex", "gap: var(--space-2)"} {
		if !strings.Contains(row, want) {
			t.Errorf("the Scripts panel's controls are not one row; missing %q:\n%s", want, row)
		}
	}

	picker := cssRule(t, css, ".filters-picker")
	if !strings.Contains(picker, "flex: 1 1 auto") {
		t.Errorf("the picker does not take the row's leftover width:\n%s", picker)
	}
	if selectRule := cssRule(t, css, ".filters-picker select"); !strings.Contains(selectRule, "flex: 1") || !strings.Contains(selectRule, "min-width: 0") {
		t.Errorf("the script select does not fill the picker:\n%s", selectRule)
	}

	// Revert and Retry are links to a GET sitting beside boxed controls, so they
	// take the secondary variant's box. This used to be a rule of the surface's
	// own (`.filters a.btn-secondary`); what the surface is owed is that the
	// class carries the box, not that the sheet restates one anchor at a time.
	if got := cssRuleBody(t, css, ".btn-secondary"); !strings.Contains(got, "border: 1px solid var(--border-control)") {
		t.Errorf("the secondary variant does not paint a filters link control; the class is what carries the box:\n%s", got)
	}
	if !strings.Contains(css, "a:where(.btn-primary, .btn-secondary, .btn-danger, .mail-search-link)") {
		t.Errorf("the shared control scale has no anchor branch, so a filters link resolves to its text height")
	}
}

// TestAppCSSFiltersRowsShareOneControlColumn proves every control on every
// builder row starts on one x: the If/Then label is a column of its own and the
// row's controls share the second, so the Then select can never sit 47px right
// of the target input it pairs with (the 390px misalignment ticket 02 handed to
// this one).
func TestAppCSSFiltersRowsShareOneControlColumn(t *testing.T) {
	css := servedStylesheet(t)
	row := cssRule(t, css, ".filters-row")
	for _, want := range []string{"display: grid", "grid-template-columns: auto minmax(0, 1fr)"} {
		if !strings.Contains(row, want) {
			t.Errorf("a rule row is not two columns; missing %q:\n%s", want, row)
		}
	}

	controls := cssRule(t, css, ".filters-row-controls")
	for _, want := range []string{"display: flex", "flex-wrap: wrap", "min-width: 0"} {
		if !strings.Contains(controls, want) {
			t.Errorf("the row's controls column is missing %q:\n%s", want, controls)
		}
	}
}

// TestAppCSSAccountConfirmationsAreDialogPanels proves the delete confirmations
// these three pages render are capped by the dialog measure and centred, with
// the page's inset above them, rather than pinned to the shell's left edge.
func TestAppCSSAccountConfirmationsAreDialogPanels(t *testing.T) {
	css := servedStylesheet(t)
	if dialog := cssRule(t, css, ".confirm-delete"); !strings.Contains(dialog, "max-width: var(--measure-dialog)") {
		t.Errorf(".confirm-delete is not capped by the dialog measure:\n%s", dialog)
	}

	sel := strings.Join([]string{
		".settings.confirm-delete,",
		".contacts.confirm-delete,",
		".filters.confirm-delete",
	}, "\n")
	if !strings.Contains(css, "\n"+sel+" {\n") {
		t.Fatalf("the account confirmations have no placement rule:\n%s", sel)
	}
	rule := cssRule(t, css, sel)
	if !strings.Contains(rule, "margin: var(--space-3) auto") {
		t.Errorf("the account confirmations are not centred with the page's inset:\n%s", rule)
	}
}

// TestAppCSSAccountPagesStackBelowTheOneBreakpoint proves the two-column
// composition collapses to one column below the sheet's single breakpoint, so a
// phone keeps reading one panel at a time. Settings is the only account page left
// with two columns: contacts stacks at every width now (design triage 2026-12-02,
// decision 5), so the page column it takes needs no collapse.
func TestAppCSSAccountPagesStackBelowTheOneBreakpoint(t *testing.T) {
	css := servedStylesheet(t)
	// The marker carries the phone's own declaration: the desktop settings rule
	// states the two-track form-measure columns, so the selector alone is not
	// unique to the query.
	phone := phoneQueryContaining(t, css, ".settings.page {\n    grid-template-columns: minmax(0, 1fr)")
	if !strings.Contains(phone, "grid-template-columns: minmax(0, 1fr)") {
		t.Errorf("the settings page stays two columns below 48rem:\n%s", phone)
	}
	if !strings.Contains(phone, "\n  .page {\n") || !strings.Contains(phone, "padding: var(--space-2)") {
		t.Errorf("the account pages keep their desktop inset on a phone:\n%s", phone)
	}
}

// phoneQueryContaining returns the body of the 48rem width query that states a
// rule for marker, so an assertion stays on the query that owns the rule rather
// than on the first width query in the sheet.
func phoneQueryContaining(t *testing.T, css, marker string) string {
	t.Helper()
	at := strings.Index(css, marker)
	if at < 0 {
		t.Fatalf("app.css never states %q", marker)
	}
	start := strings.LastIndex(css[:at], "@media (max-width: 48rem) {")
	if start < 0 {
		t.Fatalf("%q sits outside the 48rem query", marker)
	}
	block := css[start:]
	if end := strings.Index(block, "\n}\n"); end >= 0 {
		block = block[:end]
	}
	return block
}

// TestAppCSSSettingsBothColumnsArePanels proves the two settings columns read as
// the same kind of surface (design triage 2026-12-02, decision on Settings): the
// left column is a bordered panel with its legend on the border, while the right
// column's "Send-as identities" heading sat on the page's own fill and its panel
// only began below it. The identities column is given the panel box from the same
// tokens, and its heading is lifted onto that box's top border so it stands where
// the legend beside it stands. The identity fieldsets inside stay panels: they
// group one form each, and the left column's single form has no such child.
func TestAppCSSSettingsBothColumnsArePanels(t *testing.T) {
	css := servedStylesheet(t)

	column := cssRule(t, css, ".settings-identities")
	for _, want := range []string{
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
		"padding: var(--space-3)",
	} {
		if !strings.Contains(column, want) {
			t.Errorf("the identities column is not the panel surface the preferences panel is; missing %q:\n%s", want, column)
		}
	}

	// The heading is a legend on that border, so it leaves the column's flex flow
	// at its start, breaks the rule with the panel's own fill behind it, and is
	// pulled up by the column's inset plus half its own line box.
	title := cssRule(t, css, ".settings-identities h2")
	for _, want := range []string{
		"align-self: flex-start",
		"background: var(--surface)",
		"padding: 0 var(--space-1)",
		"margin: calc(-1 * var(--space-3) - 0.5lh) 0 var(--space-1)",
	} {
		if !strings.Contains(title, want) {
			t.Errorf("the identities heading does not sit on the column's border like the legend beside it; missing %q:\n%s", want, title)
		}
	}
}
