package server_test

import (
	"io/fs"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSAccountPagesAreOneMeasuredColumn proves settings, contacts and
// filters compose from the grammar's page shape: one column, two form measures
// wide, centred in the shell and spaced by the rhythm ladder. Before it, these
// three surfaces had no page rule at all, so a fieldset stretched across the
// whole shell.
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
	for _, want := range []string{"flex-wrap: wrap", "gap: var(--space-2) var(--space-3)"} {
		if !strings.Contains(row, want) {
			t.Errorf("a rule row is missing %q, so four controls overflow the fieldset:\n%s", want, row)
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
