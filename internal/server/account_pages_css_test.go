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
		"max-width: calc(var(--measure-form) * 2 + var(--pane-gap))",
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

	// The form measure the columns and the panels both state is the token's
	// value, so the two cannot drift apart.
	form := cssValue(t, cssRule(t, css, ":root"), "--measure-form")
	if fieldset := cssRule(t, css, ".settings fieldset"); !strings.Contains(fieldset, "max-width: "+form) {
		t.Errorf(".settings fieldset no longer caps a panel at --measure-form (%s):\n%s", form, fieldset)
	}
}

// TestAppCSSContactsStacksUnderThePageColumn proves the contacts page is one
// stacked column — search row, then the form, then the list — instead of a form
// beside an address book whose right column held only "No contacts." (design
// triage 2026-12-02 §4.1; decision 5 rules the page becomes one stacked column
// at full width, no second column to balance).
//
// The guard is the relationship the ruling is about: contacts composes from the
// shared page column (`.page`) instead of a composition of its own, and the
// template draws its three parts in that order. A `.contacts.page` rule is what
// a second column needs — its tracks would have to be declared there, since
// `.page` is a flex column — so its absence is the one-region property this
// test can hold, and the sheet's own `.page` column is asserted beside it so the
// absence cannot be satisfied by both rules going missing. It is a sheet-text
// test because nothing in `go test` lays out CSS; the rendered proof is the
// geometry baseline in tools/browser-smoke, outside CI by design.
func TestAppCSSContactsStacksUnderThePageColumn(t *testing.T) {
	css := servedStylesheet(t)

	// The column it stacks in is the grammar's page column, not a bespoke one: a
	// flex column spaces its children by the ladder's gap, which is how the three
	// parts read as one stack.
	page := cssRule(t, css, ".page")
	for _, want := range []string{
		"display: flex",
		"flex-direction: column",
		"gap: var(--pane-gap)",
		"max-width: calc(var(--measure-form) * 2 + var(--pane-gap))",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page column is not the one stacked column contacts should compose from; missing %q:\n%s", want, page)
		}
	}

	// Contacts states no composition of its own. This is what removed the second
	// column: with a `.contacts.page` rule gone, nothing can declare the two
	// tracks that split the page, and the page's own measure stands.
	if strings.Contains(css, "\n.contacts.page {") {
		t.Errorf("app.css still gives the contacts page a composition of its own, which is where the second column lived:\n%s", cssRule(t, css, ".contacts.page"))
	}
	// The token that let the page outgrow the shared column existed only for that
	// second track; it is gone with it.
	if strings.Contains(css, "--measure-contacts") {
		t.Error("app.css still carries --measure-contacts, the measure the two-column composition needed")
	}

	partial, err := fs.ReadFile(webmail.Templates(), "partials/contacts.html")
	if err != nil {
		t.Fatalf("read partials/contacts.html: %v", err)
	}
	markup := string(partial)
	// The stack's order is the ruling's: the search row leads, the form follows,
	// and the list — what the page is about — sits beneath both.
	search := strings.Index(markup, `class="contacts-search"`)
	form := strings.Index(markup, `class="contact-form panel"`)
	list := strings.Index(markup, `id="contacts-list"`)
	if search < 0 || form < 0 || list < 0 || !(search < form && form < list) {
		t.Errorf("the contacts page is not drawn search row, then form, then list (search %d, form %d, list %d)", search, form, list)
	}
	// The field keeps the region boundary and the as-you-type swap exactly as they
	// were: this ticket is layout, not behaviour.
	for _, want := range []string{
		`hx-get="/contacts/list"`,
		`hx-select="#contacts-list"`,
		`hx-target="#contacts-list"`,
		`hx-swap="outerHTML"`,
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("the search field's swap lost %q", want)
		}
	}
	// The duplicated label is gone — the row read "Search [field] [Search]" — and
	// the field keeps its name from an aria-label instead, so the strip is one
	// label's worth of words above one input and one button.
	if strings.Contains(markup, `for="contacts-query"`) {
		t.Error("the contacts search field still carries a visible label beside its Search button")
	}
	if !strings.Contains(markup, `aria-label="Search contacts"`) {
		t.Error("the contacts search field has no accessible name of its own since the label went")
	}

	// The paint comes from the shared .panel rule (asserted in
	// page_shell_css_test.go), so the templates keep naming it.
	for _, want := range []string{`class="contact-form panel"`, `class="contacts-list panel"`} {
		if !strings.Contains(markup, want) {
			t.Errorf("the contacts panels do not name the shared panel class; missing %q", want)
		}
	}
	panels := strings.Join([]string{".contact-form", ".contacts-list"}, ",\n")
	if rule := cssRule(t, css, panels); !strings.Contains(rule, "min-width: 0") {
		t.Errorf("the contacts panels no longer shrink inside the column:\n%s", rule)
	}

	// The search strip keeps its cap: the strip is the page's one control row, not
	// a banner running the column's width.
	searchRule := cssRule(t, css, ".contacts-search")
	if !strings.Contains(searchRule, "max-width: var(--measure-form)") {
		t.Errorf("the search strip is uncapped:\n%s", searchRule)
	}
	// Its label rule went with the label; a rule for a control the template no
	// longer draws is what a stale selector looks like.
	if strings.Contains(css, "\n.contacts-search label {") {
		t.Errorf("app.css still styles a .contacts-search label the template no longer draws:\n%s", cssRule(t, css, ".contacts-search label"))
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
