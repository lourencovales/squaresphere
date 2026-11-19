package server_test

import (
	"io/fs"
	"strings"
	"testing"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestAppCSSTitlesShareOneStep proves every surface title is the same size step:
// one token on :root, consumed by each title rule, so no page falls back to the
// browser's default h1 and reads two-thirds the size of the page beside it.
func TestAppCSSTitlesShareOneStep(t *testing.T) {
	css := servedStylesheet(t)

	root := cssRule(t, css, ":root")
	if got := strings.Count(root, "--text-title:"); got != 1 {
		t.Fatalf(":root declares --text-title %d times, want exactly one:\n%s", got, root)
	}

	// The search page's heading is a row of the page column, not a child of a
	// toolbar panel, so it carries its own rule; the surface names the same step.
	for _, sel := range []string{".page h1", ".mail-toolbar h1", ".search-toolbar h1", ".calendar h1", ".login h1", "#compose-title"} {
		rule := cssRule(t, css, sel)
		if !strings.Contains(rule, "font-size: var(--text-title)") {
			t.Errorf("%s does not consume the shared title step:\n%s", sel, rule)
		}
	}
}

// TestAppCSSPhoneKeepsTheTitleStep proves the phone's toolbar rule keeps the
// shared title size instead of restating a smaller one of its own: a title that
// changes size at the breakpoint is a second step the grammar does not have.
func TestAppCSSPhoneKeepsTheTitleStep(t *testing.T) {
	css := servedStylesheet(t)
	if phone := phoneRule(t, css, ".mail-toolbar h1"); strings.Contains(phone, "font-size:") {
		t.Errorf("the phone toolbar heading states its own font size:\n%s", phone)
	}
}

// TestAppCSSPanelIsOneRule proves the panel chrome is decided once: the four
// token-based declarations live on .panel, and the form surfaces that used to
// restate them name the class instead, so the paint cannot drift surface by
// surface. The panel opens no stacking level and no positioning context.
func TestAppCSSPanelIsOneRule(t *testing.T) {
	css := servedStylesheet(t)

	panel := cssRule(t, css, ".panel")
	for _, want := range []string{
		"background: var(--surface)",
		"border: 1px solid var(--border)",
		"border-radius: var(--radius)",
		"padding: var(--space-3)",
	} {
		if !strings.Contains(panel, want) {
			t.Errorf(".panel is missing %q:\n%s", want, panel)
		}
	}
	for _, banned := range []string{"z-index:", "position:"} {
		if strings.Contains(panel, banned) {
			t.Errorf(".panel opens a %q the grammar does not have:\n%s", banned, panel)
		}
	}

	// The surfaces keep their own layout declarations; only paint and inner
	// padding moved to .panel, so each of these rules states none of them.
	for _, sel := range []string{
		".search-form",
		".contact-form,\n.contacts-list",
		".filters-scripts,\n.filters-editor,\n.filters-builder",
		".settings fieldset",
	} {
		rule := cssRule(t, css, sel)
		for _, banned := range []string{"background:", "border:", "border-radius:", "padding:"} {
			if strings.Contains(rule, banned) && !(sel == ".settings fieldset" && banned == "padding:") {
				t.Errorf("%s restates %q the shared .panel rule owns:\n%s", sel, banned, rule)
			}
		}
	}
}

// pageShellPartials maps each form surface that paints a panel to the class
// attribute its template must carry. The mailbox and the calendar page have no
// form surface of their own — the mailbox's surfaces are its two panes and the
// calendar's event form is a sub-view — so they take no panel class; login is
// painted by .login and is the one route the shared rule must not double-paint.
func pageShellPartials() map[string][]string {
	return map[string][]string{
		"partials/search-page.html": {`class="search-form panel"`},
		"partials/settings.html":    {`<fieldset class="panel">`, `class="settings-identity panel"`},
		"partials/contacts.html":    {`class="contact-form panel"`, `class="contacts-list panel"`},
		"partials/filters.html":     {`class="filters-scripts panel"`, `class="filters-editor panel"`, `class="filters-builder panel"`},
		"partials/compose.html":     {`class="compose panel"`},
	}
}

// TestPageShellTemplatesNameThePanel proves each form surface's template names
// the shared class rather than relying on a per-surface paint rule, so the rule
// the stylesheet declares is the rule the page actually uses. The search page's
// heading stays out of a toolbar panel for the same reason.
func TestPageShellTemplatesNameThePanel(t *testing.T) {
	for name, wants := range pageShellPartials() {
		partial, err := fs.ReadFile(webmail.Templates(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for _, want := range wants {
			if !strings.Contains(string(partial), want) {
				t.Errorf("%s does not carry %s", name, want)
			}
		}
	}

	// The search page's heading is a row of the page column, not a child of the
	// toolbar panel: the bar carries .search-toolbar alone. A toolbar class there
	// would put the panel's own inline padding back on top of the page inset, and
	// the heading would sit two-thirds of an inset right of every other one.
	search, err := fs.ReadFile(webmail.Templates(), "partials/search-page.html")
	if err != nil {
		t.Fatalf("read partials/search-page.html: %v", err)
	}
	if strings.Contains(string(search), "mail-toolbar") {
		t.Errorf("the search page's bar carries .mail-toolbar, so its heading sits in a panel and is inset twice:\n%s", search)
	}

	login, err := fs.ReadFile(webmail.Templates(), "partials/login.html")
	if err != nil {
		t.Fatalf("read partials/login.html: %v", err)
	}
	if !strings.Contains(string(login), `class="login"`) {
		t.Error("the login page no longer renders its own panel class")
	}
	if strings.Contains(string(login), "panel") {
		t.Errorf("the login page carries the shared panel class as well as .login, so the card is painted twice:\n%s", login)
	}
}

// TestPageShellPutsTheBackLinkAboveTheHeading proves the one way back to the
// mailbox is the first row of every page it appears on, above that surface's
// heading, so it is the first stop in the tab order rather than a link the
// heading pushes aside. Compose's own exit link is ticket 07's criterion.
func TestPageShellPutsTheBackLinkAboveTheHeading(t *testing.T) {
	for _, name := range []string{
		"partials/search-page.html",
		"partials/calendar.html",
		"partials/settings.html",
		"partials/contacts.html",
		"partials/filters.html",
	} {
		partial, err := fs.ReadFile(webmail.Templates(), name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		body := string(partial)
		back := strings.Index(body, `class="section-back"`)
		heading := strings.Index(body, "<h1")
		if back < 0 {
			t.Errorf("%s carries no .section-back link", name)
			continue
		}
		if heading < 0 || back > heading {
			t.Errorf("%s places the back link after its heading", name)
		}
		if strings.Contains(body, "search-back") {
			t.Errorf("%s still uses the retired .search-back class", name)
		}
	}
}

// retiredFieldClasses are the seven per-surface field-layout classes the shared
// .field row replaced. They are gone from the sheet rather than aliased: an
// alias leaves two spellings of one concept for the template scan to special-case.
var retiredFieldClasses = []string{
	"login-field",
	"settings-field",
	"contact-field",
	"filters-field",
	"compose-field",
	"calendar-field",
	"search-field",
}

// fieldClassSelector reports whether the sheet styles class as a selector, and
// returns the selector text it matched. The match is selector-boundary aware —
// a class token followed by a delimiter from the CSS grammar or a rule's own
// opening — so `.settings-field-error`, a distinct error-message node that is
// kept, does not read as a `.settings-field` hit.
func fieldClassSelector(css, class string) (string, bool) {
	needle := "." + class
	for i := 0; ; {
		at := strings.Index(css[i:], needle)
		if at < 0 {
			return "", false
		}
		end := i + at + len(needle)
		if end < len(css) && strings.ContainsRune(" \t\n,{:.(>+~*[", rune(css[end])) {
			return classSelectorAt(css, i+at), true
		}
		i = end
	}
}

// classSelectorAt returns the whole selector a class match at offset sits in:
// the text from the previous rule boundary to the rule's opening brace, so a
// failure names a selector the reader can find in the sheet.
func classSelectorAt(css string, at int) string {
	start := strings.LastIndexAny(css[:at], "}\n") + 1
	if open := strings.Index(css[at:], " {"); open >= 0 {
		return strings.TrimSpace(css[start : at+open])
	}
	return strings.TrimSpace(css[start:min(at+40, len(css))])
}

// sectionStatesLength reports whether a section declares length as a whole
// token, so a glyph's `0.7rem` is never read as a `7rem` label column — the
// substring trap the field work exists to remove.
func sectionStatesLength(section, length string) bool {
	for _, token := range strings.FieldsFunc(section, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-' || r == '%')
	}) {
		if token == length {
			return true
		}
	}
	return false
}

// TestAppCSSFieldIsOnePrimitive proves the field row is decided once: a label
// above its control, the ladder's smallest rung between them, a ladder rung
// below the row and the form measure as its width, with the one variant dropping
// that width so a message body or a Sieve editor takes the panel. The seven
// per-surface field classes each restated this row with its own margin, gap,
// label size and width rule; none of them survives as a selector.
func TestAppCSSFieldIsOnePrimitive(t *testing.T) {
	css := servedStylesheet(t)

	// cssRule answers with the first matching rule, so a second `.field` selector
	// later in the sheet would win the cascade and no assertion here would read
	// it: a label column dropped into that duplicate would render undetected.
	if got := strings.Count(css, "\n.field {\n"); got != 1 {
		t.Errorf("app.css declares the .field row %d times, want exactly 1:"+
			" a second .field rule overrides the primitive and is read by nothing", got)
	}

	field := cssRule(t, css, ".field")
	for _, want := range []string{
		"display: flex",
		"flex-direction: column",
		"gap: var(--space-1)",
		"margin: 0 0 var(--space-3)",
		"max-width: var(--measure-form)",
	} {
		if !strings.Contains(field, want) {
			t.Errorf(".field is not the one field row; missing %q:\n%s", want, field)
		}
	}

	label := cssRule(t, css, ".field label")
	for _, want := range []string{"color: var(--text-muted)", "font-size: 0.9rem"} {
		if !strings.Contains(label, want) {
			t.Errorf(".field label is not the shared label style; missing %q:\n%s", want, label)
		}
	}

	wide := cssRule(t, css, ".field--wide")
	if !strings.Contains(wide, "max-width: none") {
		t.Errorf(".field--wide does not release the measure for a full-width control:\n%s", wide)
	}

	for _, retired := range retiredFieldClasses {
		if sel, ok := fieldClassSelector(css, retired); ok {
			t.Errorf("app.css still styles .%s (%s); the field row is .field", retired, sel)
		}
	}
}

// TestAppCSSComposeHasNoLabelColumn proves compose's two label placements are
// gone: no 7rem label column, no per-surface field row, and the primitive the
// rows now use is stated on the form's column axis at every width, so the phone
// query cannot reintroduce a column at the breakpoint.
func TestAppCSSComposeHasNoLabelColumn(t *testing.T) {
	css := servedStylesheet(t)
	section := composeCSSSection(t, css)

	if sectionStatesLength(section, "7rem") {
		t.Errorf("the compose section still states a label column width:\n%s", section)
	}
	for _, sel := range []string{"compose-field", "compose-field-wide"} {
		if found, ok := fieldClassSelector(section, sel); ok {
			t.Errorf("the compose section still carries .%s (%s); its rows are .field rows", sel, found)
		}
	}
	if phone := phoneRule(t, css, ".field"); !strings.Contains(phone, "flex-direction: column") {
		t.Errorf("the one width query does not state the stacked field row:\n%s", phone)
	}
}
