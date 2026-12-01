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
// whole shell. The column is asserted on `.page` itself because contacts — the
// one surface whose second column is a list — widens it to its own measure
// instead (pinned in TestAppCSSContactsComposesFormBesideTheBook).
func TestAppCSSAccountPagesAreOneMeasuredColumn(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".page")
	for _, want := range []string{
		"max-width: calc(var(--measure-form) * 2 + var(--pane-gap))",
		"margin-inline: auto",
		"padding: var(--space-3)",
		"gap: var(--pane-gap)",
	} {
		if !strings.Contains(page, want) {
			t.Errorf(".page does not carry the account pages' grammar; missing %q:\n%s", want, page)
		}
	}

	// Each of the three surfaces states how its own panels sit inside the column.
	for _, sel := range []string{".settings.page", ".contacts.page", ".filters.page"} {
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

	// The form measure the columns and the panels both state is the token's
	// value, so the two cannot drift apart.
	form := cssValue(t, cssRule(t, css, ":root"), "--measure-form")
	if fieldset := cssRule(t, css, ".settings fieldset"); !strings.Contains(fieldset, "max-width: "+form) {
		t.Errorf(".settings fieldset no longer caps a panel at --measure-form (%s):\n%s", form, fieldset)
	}
}

// TestAppCSSContactsComposesFormBesideTheBook proves the contacts page is a form
// beside the address book rather than two stacked full-width blocks: the form
// takes the form measure, the list the column that is left, and both are
// panels with the shared field row. The paint comes from the shared .panel rule
// (asserted in page_shell_css_test.go), so the templates name the class and the
// surface rules keep only their own layout.
func TestAppCSSContactsComposesFormBesideTheBook(t *testing.T) {
	css := servedStylesheet(t)
	contacts := cssRule(t, css, ".contacts.page")
	if !strings.Contains(contacts, "grid-template-columns: minmax(0, var(--measure-form)) minmax(0, 1fr)") {
		t.Errorf(".contacts.page is not a form measure beside a flexible list:\n%s", contacts)
	}

	// The list track is why the page is wider than the shared column: at two form
	// measures it read 456px against the form's 480px. Contacts takes
	// --measure-contacts and the page column's own centring, and the token sits
	// between the page column and the shell, so the wider page still fits inside
	// the shell it is centred in.
	if !strings.Contains(contacts, "max-width: var(--measure-contacts)") {
		t.Errorf(".contacts.page does not take the contacts measure:\n%s", contacts)
	}
	root := cssRule(t, css, ":root")
	contactsMeasure := cssRem(t, root, "--measure-contacts")
	form := cssRem(t, root, "--measure-form")
	shell := cssRem(t, root, "--shell-measure")
	// The page column is two form measures plus a pane gap, so beating the two
	// measures is what widens the list track.
	if contactsMeasure <= 2*form {
		t.Errorf("--measure-contacts (%grem) is no wider than the page column's two form measures (%grem), so the list track does not grow", contactsMeasure, 2*form)
	}
	if contactsMeasure > shell {
		t.Errorf("--measure-contacts (%grem) is wider than --shell-measure (%grem), so the shell clips it and the extra width never renders", contactsMeasure, shell)
	}

	panels := strings.Join([]string{".contact-form", ".contacts-list"}, ",\n")
	if !strings.Contains(css, "\n"+panels+" {\n") {
		t.Fatalf("the contacts panels have no shared rule:\n%s", panels)
	}
	if rule := cssRule(t, css, panels); !strings.Contains(rule, "min-width: 0") {
		t.Errorf("the contacts panels no longer shrink inside their track:\n%s", rule)
	}
	partial, err := fs.ReadFile(webmail.Templates(), "partials/contacts.html")
	if err != nil {
		t.Fatalf("read partials/contacts.html: %v", err)
	}
	for _, want := range []string{`class="contact-form panel"`, `class="contacts-list panel"`} {
		if !strings.Contains(string(partial), want) {
			t.Errorf("the contacts panels do not name the shared panel class; missing %q", want)
		}
	}

	search := cssRule(t, css, ".contacts-search")
	if !strings.Contains(search, "max-width: var(--measure-form)") {
		t.Errorf("the search strip is uncapped:\n%s", search)
	}

	// A contact field is a row of the shared .field primitive, the same
	// label-over-control row the settings and login panels use; the primitive
	// itself is pinned by TestAppCSSFieldIsOnePrimitive.
	searchLabel := cssRule(t, css, ".contacts-search label")
	if !strings.Contains(searchLabel, "font-size: 0.9rem") {
		t.Errorf("the search strip's label is not the field label step:\n%s", searchLabel)
	}

	row := cssRule(t, css, ".contact-row")
	if !strings.Contains(row, "flex-wrap: wrap") {
		t.Errorf("a contact row cannot wrap, so it overflows the pane on a phone:\n%s", row)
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

	// Revert and Retry are links to a GET sitting beside boxed controls, and the
	// shared control rule matches elements, so the class carries the box.
	action := cssRule(t, css, ".filters a.btn-secondary")
	for _, want := range []string{
		"display: inline-flex",
		"min-height: var(--control-height)",
		"padding: var(--control-pad-block) var(--control-pad-inline)",
		"border: 1px solid var(--border-control)",
		"border-radius: var(--radius)",
	} {
		if !strings.Contains(action, want) {
			t.Errorf("a filters link control is not the button's box; missing %q:\n%s", want, action)
		}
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
// compositions collapse to one column below the sheet's single breakpoint, so a
// phone keeps reading one panel at a time.
func TestAppCSSAccountPagesStackBelowTheOneBreakpoint(t *testing.T) {
	css := servedStylesheet(t)
	phone := phoneQueryContaining(t, css, ".settings.page,")
	if !strings.Contains(phone, "grid-template-columns: minmax(0, 1fr)") {
		t.Errorf("the settings and contacts pages stay two columns below 48rem:\n%s", phone)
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
