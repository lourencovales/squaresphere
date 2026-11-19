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
