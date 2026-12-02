// Package web contains the server-rendered view layer: the template renderer
// shared by HTTP handlers. Handlers call Renderer.Render and let it decide
// whether the client wants a full page (HTML) or an htmx fragment, so fragment
// and full-page code paths cannot drift apart.
package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
)

// layoutFuncs are the template functions the base layout itself calls — data
// every page needs (the keyboard-help dialog) without a per-handler model.
func layoutFuncs() template.FuncMap {
	return template.FuncMap{
		"keyboardShortcuts": func() []Shortcut { return KeyboardShortcuts },
	}
}

// layoutName is the template that wraps a page fragment in the full HTML
// document. It is defined by templates/base.html.
const layoutName = "base"

// htmxHeader is the request header htmx sets on every request it makes. Its
// presence marks the request as wanting a fragment instead of a full page.
const htmxHeader = "HX-Request"

// historyRestoreHeader marks htmx's reconstruction of a history entry pushed by
// hx-push-url. The restore replaces the document body with the response rather
// than a fragment target, so it must be answered with a full page even when the
// request also carries htmxHeader.
const historyRestoreHeader = "HX-History-Restore-Request"

// Page is the base layout's view model. Body holds an already-rendered page
// fragment; it is trusted because it comes from our own templates, never from
// user input.
type Page struct {
	Body template.HTML

	// Footer is set on a page with a mailbox behind it: the footer is the
	// connectivity line, and the keymap the layout draws with it. The bare pages
	// (see barePages) have nothing to report and ask for neither.
	Footer bool

	// AppBar holds the app bar's links, with the surface on screen marked current;
	// it is empty on a page that draws no app bar (see appBarModes).
	AppBar []AppBarLink
}

// barePages are the page fragments the layout wraps that have neither a mailbox
// nor a mode: they ask for no footer, because the status line reports on the
// mailbox and there is none behind these pages. Every other page keeps the
// footer it has always carried.
var barePages = map[string]bool{
	"login": true,
	"leave": true,
	"error": true,
}

// AppBarLink is one mode in the layout's app bar: where it goes, what it is
// called, and whether it is the surface on screen.
type AppBarLink struct {
	Mode    string
	Label   string
	Href    string
	Current bool
}

// Attr is the attribute that marks the link as the surface on screen, spelled
// here rather than in the layout because a template conditional inside a tag
// would have to carry the quotes of aria-current's value as well as the markup.
// The value is this package's own constant, never input. The layout states the
// space before it, so an unmarked link renders as `href="/mail" `.
func (l AppBarLink) Attr() template.HTMLAttr {
	if l.Current {
		return `aria-current="page"` // #nosec G203 -- a constant of this package.
	}
	return ""
}

// appBarModes names every authenticated page the layout draws the app bar for,
// and the mode it marks current on it. The bar is the one navigation: a mode is
// a plain page load, so the same bar arrives whether the page was reached by a
// click, a typed URL, a reload or a browser Back/Forward restore. A page absent
// from this table is one with no mode to name — the anonymous sign-in card, the
// leave warning, the error page — and the mailbox's own toolbar keeps only the
// session controls (templates/partials/mail.html).
//
// The mode is the name the surface's content root carries in data-mode, which is
// what static/keyboard.js reads to pick the footer's keymap; the app bar marks
// the link of that mode current with it. Compose and the message list are the
// mailbox's own sub-pages, so they mark Mail. Search has no link of its own — it
// is reached from the mailbox or a keyword, not from a bar — so the current mode
// can name a mode no link carries.
var appBarModes = map[string]string{
	"mail":         "mail",
	"compose":      "mail",
	"message-list": "mail",
	"calendar":     "calendar",
	"settings":     "settings",
	"filters":      "filters",
	"contacts":     "contacts",
	"search-page":  "search",
}

// appBarLinks is the app bar's one order: the mailbox first, then the surfaces
// beside it, with the names the footer's keymap gives them. The bar lists
// places, not documentation: the keyboard map is the footer's `?` button and
// key and the dialog they open, on every page, so it needs no destination here.
var appBarLinks = []AppBarLink{
	{Mode: "mail", Label: "Mail", Href: "/mail"},
	{Mode: "calendar", Label: "Calendar", Href: "/calendar"},
	{Mode: "contacts", Label: "Contacts", Href: "/contacts"},
	{Mode: "settings", Label: "Settings", Href: "/settings"},
	{Mode: "filters", Label: "Filters", Href: "/filters"},
}

// appBarFor returns the app bar's links for a page of the given fragment name,
// marking the current surface, or nothing when that page draws no bar.
func appBarFor(name string) []AppBarLink {
	mode, ok := appBarModes[name]
	if !ok {
		return nil
	}
	links := make([]AppBarLink, len(appBarLinks))
	copy(links, appBarLinks)
	for i := range links {
		links[i].Current = links[i].Mode == mode
	}
	return links
}

// Renderer renders page fragments and the full layout from a parsed template
// set.
type Renderer struct {
	templates *template.Template
}

// New parses the base layout plus every page fragment. The layout lives at the
// root of templatesFS; fragments live under partials/.
func New(templatesFS fs.FS) (*Renderer, error) {
	t, err := ParseTemplates(templatesFS)
	if err != nil {
		return nil, err
	}
	return &Renderer{templates: t}, nil
}

// ParseTemplates parses the layout and every fragment with the layout's own
// template functions registered, so a caller that wants to execute a template
// directly (a test asserting markup) sees exactly what the renderer parses.
func ParseTemplates(templatesFS fs.FS) (*template.Template, error) {
	return template.New(layoutName).Funcs(layoutFuncs()).ParseFS(templatesFS, "*.html", "partials/*.html")
}

// IsHTMX reports whether r is an htmx swap request and so expects a fragment
// rather than a full page. htmx sends the header with the exact value "true"; a
// history restore sends it too, but swaps the body, so it is deliberately not
// treated as a fragment request here.
func IsHTMX(r *http.Request) bool {
	return r.Header.Get(htmxHeader) == "true" && r.Header.Get(historyRestoreHeader) != "true"
}

// Render writes the template named name with status 200. For an htmx request
// it writes only the fragment; for any other request it wraps the fragment in
// the base layout.
func (ren *Renderer) Render(w http.ResponseWriter, r *http.Request, name string, data any) error {
	return ren.RenderStatus(w, r, http.StatusOK, name, data)
}

// Fragment renders one named template as HTML for another template to embed,
// without wrapping it in the base layout. A page that composes a surface into a
// pane (for example the mailbox shell holding an opened message) needs the
// surface's own markup, not a second document. The result is trusted: it comes
// from this package's templates, never from user input.
func (ren *Renderer) Fragment(name string, data any) (template.HTML, error) {
	var buf bytes.Buffer
	if err := ren.templates.ExecuteTemplate(&buf, name, data); err != nil {
		return "", fmt.Errorf("render fragment %q: %w", name, err)
	}
	return template.HTML(buf.String()), nil // #nosec G203 -- own templates, never user input.
}

// RenderStatus is Render with an explicit HTTP status, used for error pages.
// Output is rendered into memory first so a template error cannot emit a
// half-written response.
func (ren *Renderer) RenderStatus(w http.ResponseWriter, r *http.Request, status int, name string, data any) error {
	var fragment bytes.Buffer
	if err := ren.templates.ExecuteTemplate(&fragment, name, data); err != nil {
		return fmt.Errorf("render %q: %w", name, err)
	}

	out := fragment.Bytes()
	if !IsHTMX(r) {
		view := Page{
			Body:   template.HTML(fragment.String()),
			Footer: !barePages[name],
			AppBar: appBarFor(name),
		}
		var page bytes.Buffer
		if err := ren.templates.ExecuteTemplate(&page, layoutName, view); err != nil {
			return fmt.Errorf("render layout %q: %w", layoutName, err)
		}
		out = page.Bytes()
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(out)
	return err
}
