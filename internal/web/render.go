// Package web contains the server-rendered view layer: the template renderer
// shared by HTTP handlers. Handlers call Renderer.Render and let it decide
// whether the client wants a full page (HTML) or an htmx fragment, so fragment
// and full-page code paths cannot drift apart.
package web

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
)

// layoutFuncs are the template functions the base layout itself calls — data
// every page needs without a per-handler model: the keyboard-help dialog every
// page carries, the app bar's one order, and the URL of a static asset.
//
// resolveAsset states where assetURL's version comes from. The server passes the
// asset cache's own content hash, so the URL a template emits and the ETag the
// handler answers with are one value and cannot drift. A renderer with no
// resolver (a test fixture) emits the versionless URL, which still serves.
func layoutFuncs(resolveAsset AssetResolver) template.FuncMap {
	if resolveAsset == nil {
		resolveAsset = versionlessAssetURL
	}
	return template.FuncMap{
		"keyboardShortcuts": func() []Shortcut { return KeyboardShortcuts },
		"appBarLinks":       appBarLinks,
		"assetURL":          resolveAsset,
	}
}

// AssetResolver maps a static file's name under static/ to the URL the layout
// should emit for it. The server supplies one backed by the asset cache's
// content hash; a nil resolver leaves the versionless URL, which still serves.
type AssetResolver func(name string) string

// assetURL is the layout's assetURL function: a request-time read of the
// renderer's resolver, so a resolver set after parsing (the server sets it once,
// when it registers the static routes) still reaches the parsed template.
func (ren *Renderer) assetURL(name string) string {
	if ren.assets != nil {
		if u := ren.assets(name); u != "" {
			return u
		}
	}
	return versionlessAssetURL(name)
}

// versionlessAssetURL is the /static/ URL of a file with no version segment: the
// path the service worker precaches, and the fallback every renderer has.
func versionlessAssetURL(name string) string { return "/static/" + name }

// layoutName is the template that wraps a page fragment in the full HTML
// document. It is defined by templates/base.html.
const layoutName = "base"

// htmxHeader is the request header htmx sets on every request it makes. Its
// presence marks the request as wanting a fragment instead of a full page.
const htmxHeader = "HX-Request"

// Mode names a surface of the app: the value the surface's content root carries
// in data-mode, which is what static/keyboard.js reads to pick the footer's
// keymap, and what the app bar marks current.
type Mode string

const (
	ModeMail     Mode = "mail"
	ModeCalendar Mode = "calendar"
	ModeContacts Mode = "contacts"
	ModeSettings Mode = "settings"
)

// Chrome is what the layout draws around a page. A page states it, so a page
// that draws no bar says so, rather than leaving a field empty for the layout to
// read as an absence.
type Chrome uint8

const (
	// ChromeNone draws neither the app bar nor the status footer: the page has no
	// mode to name and no mailbox to report on. The sign-in card, the leave
	// warning and the error page are the pages that state it.
	ChromeNone Chrome = iota

	// ChromeFooter draws the status footer alone: a page with a mailbox behind it
	// but no surface of its own to name in the bar.
	ChromeFooter

	// ChromeFull draws the app bar above main#main and the status footer under
	// it: every surface of the app, with its mode marked current in the bar.
	ChromeFull
)

// Bar reports whether the layout draws the app bar for this chrome.
func (c Chrome) Bar() bool { return c == ChromeFull }

// Footer reports whether the layout draws the status footer for this chrome.
func (c Chrome) Footer() bool { return c != ChromeNone }

// Shell is the base layout's view model: the one document a page is, whichever
// entry path reached it. It states the mode the page is on and the chrome the
// layout owes it, and the layout draws both from those two facts — so there is
// no per-name table for the template to consult, and no field whose emptiness
// means "draw nothing".
type Shell struct {
	// Mode is the surface the page is on. A page that is no surface (an error)
	// names no mode.
	Mode Mode

	// Chrome is what the layout draws around the page.
	Chrome Chrome

	// Session is who the bar's session controls report on: the address it names
	// and the token its sign-out form posts. The layout draws them, so every
	// authenticated surface carries the same controls instead of the mailbox
	// carrying its own copy beside the pane.
	Session Session

	// Pane is the surface's already-rendered content: the one thing under
	// main#main. It is trusted because it comes from our own templates, never
	// from user input.
	Pane template.HTML
}

// Session is the signed-in user as the layout's header states it. It is a fact
// of the request, not of a page fragment, which is why the renderer fills it
// from a SessionSource rather than every surface restating it in its own view
// model: a page that names a mode gets the controls, and a page that states
// ChromeNone draws no bar to put them in.
type Session struct {
	User      string
	CSRFToken string

	// Theme is the signed-in user's chosen interface theme, rendered on the
	// document root so the palette choice travels with every page response
	// (ADR-0032). Empty follows the operating system's colour scheme.
	Theme string
}

// SessionSource returns the session the layout's header states for a request,
// or false when the request carries none. The zero Session is then drawn as an
// empty identity line, which is what a page with no bar (the sign-in card, the
// leave warning, the error page) would get anyway.
type SessionSource func(context.Context) (Session, bool)

// barLink is one destination in the app bar's one order: the mode it is, where
// it goes, and the name the layout gives it. It carries no current marking of
// its own: appBarLinks marks the shell's own mode, so the bar cannot describe
// another surface than the page.
type barLink struct {
	Mode    Mode
	Label   string
	Href    string
	Current bool
}

// Attr is the attribute that marks the link as the surface on screen, spelled
// here rather than in the layout because a template conditional inside a tag
// would have to carry the quotes of aria-current's value as well as the markup.
// The value is this package's own constant, never input. The layout states the
// space before it, so an unmarked link renders as `href="/mail" `.
func (l barLink) Attr() template.HTMLAttr {
	if l.Current {
		return `aria-current="page"` // #nosec G203 -- a constant of this package.
	}
	return ""
}

// barLinks is the app bar's one order: the mailbox first, then the surfaces
// beside it, with the names the footer's keymap gives them. The bar lists
// places, not documentation: the keyboard map is the footer's `?` button and
// key and the dialog they open, on every page, so it needs no destination here.
var barLinks = []barLink{
	{Mode: ModeMail, Label: "Mail", Href: "/mail"},
	{Mode: ModeCalendar, Label: "Calendar", Href: "/calendar"},
	{Mode: ModeContacts, Label: "Contacts", Href: "/contacts"},
	{Mode: ModeSettings, Label: "Settings", Href: "/settings"},
}

// appBarLinks returns the bar's one order with current marked: the mode the
// shell states is the surface on screen, and it is the only thing that decides
// the marking.
func appBarLinks(current Mode) []barLink {
	links := make([]barLink, len(barLinks))
	for i, link := range barLinks {
		link.Current = link.Mode == current
		links[i] = link
	}
	return links
}

// surfaces is what each page fragment is when the layout wraps it: the mode it
// names and the chrome the layout owes it. It is the render layer's one
// statement of both, in place of the two tables that used to answer "does this
// page get a footer?" and "which link does this page mark current?" separately.
//
// It is keyed by fragment name only because Render is handed a name and nothing
// else. Tickets 04-08 convert each route to render one document and to hand the
// renderer its own Shell; this table is what goes when they do.
var surfaces = map[string]Shell{
	"mail":         {Mode: ModeMail, Chrome: ChromeFull},
	"compose":      {Mode: ModeMail, Chrome: ChromeFull},
	"message-list": {Mode: ModeMail, Chrome: ChromeFull},
	"calendar":     {Mode: ModeCalendar, Chrome: ChromeFull},
	"contacts":     {Mode: ModeContacts, Chrome: ChromeFull},
	"settings":     {Mode: ModeSettings, Chrome: ChromeFull},

	// The pages with no mailbox behind them: no bar to name a mode in, and no
	// footer to report a mailbox's connectivity in.
	"login": {Chrome: ChromeNone},
	"leave": {Chrome: ChromeNone},
	"error": {Chrome: ChromeNone},
}

// contentShell is the shell of a fragment with no row in surfaces: a surface's
// own content, which has a mailbox behind it (so the footer) but no mode of its
// own to name in the bar. It is the state the confirm and result fragments are
// in until tickets 04-08 put them in the shell they belong to.
var contentShell = Shell{Chrome: ChromeFooter}

// shellFor returns the Shell a page fragment is laid out in.
func shellFor(name string) Shell {
	if shell, ok := surfaces[name]; ok {
		return shell
	}
	return contentShell
}

// Renderer renders page fragments and the full layout from a parsed template
// set.
type Renderer struct {
	templates *template.Template
	// session is where the layout's header reads the session from, set by the
	// server that owns request authentication. A renderer without one draws an
	// empty identity line, which is all a fixture layout needs.
	session SessionSource
	// assets is where the layout's assetURL function reads a static file's
	// content-addressed URL from. Nil until a server that serves static files
	// states one, so a fixture renderer emits the versionless path.
	assets AssetResolver
}

// SetSessionSource states where the layout's header reads the request's session
// from. The server sets it once at construction, because the authenticated user
// is the server's fact and the layout is the renderer's; nothing in between has
// to restate it.
func (ren *Renderer) SetSessionSource(src SessionSource) { ren.session = src }

// SetAssetURL states where the layout's assetURL function reads a static file's
// URL from. The server that serves static files sets it once at construction, so
// the URL the layout emits carries the same content hash the asset handler
// answers with; a renderer left without one emits the versionless path.
func (ren *Renderer) SetAssetURL(resolve AssetResolver) { ren.assets = resolve }

// New parses the base layout plus every page fragment. The layout lives at the
// root of templatesFS; fragments live under partials/.
func New(templatesFS fs.FS) (*Renderer, error) {
	ren := &Renderer{}
	t, err := parseTemplates(templatesFS, ren.assetURL)
	if err != nil {
		return nil, err
	}
	ren.templates = t
	return ren, nil
}

// ParseTemplates parses the layout and every fragment with the layout's own
// template functions registered, so a caller that wants to execute a template
// directly (a test asserting markup) sees exactly what the renderer parses.
func ParseTemplates(templatesFS fs.FS) (*template.Template, error) {
	return parseTemplates(templatesFS, nil)
}

func parseTemplates(templatesFS fs.FS, assets AssetResolver) (*template.Template, error) {
	return template.New(layoutName).Funcs(layoutFuncs(assets)).ParseFS(templatesFS, "*.html", "partials/*.html")
}

// IsHTMX reports whether r is an htmx swap request and so expects a fragment
// rather than a full page. htmx sends the header with the exact value "true".
//
// A history restore is answered with a whole page because it is a plain GET by
// this rule, not by a special case: a measured restore sends
// HX-History-Restore-Request and no HX-Request at all (v2.0 ticket 02).
func IsHTMX(r *http.Request) bool {
	return r.Header.Get(htmxHeader) == "true"
}

// Render writes the template named name with status 200. For an htmx request
// it writes only the fragment; for any other request it wraps the fragment in
// the base layout.
func (ren *Renderer) Render(w http.ResponseWriter, r *http.Request, name string, data any) error {
	return ren.RenderStatus(w, r, http.StatusOK, name, data)
}

// RenderPage writes the template named name wrapped in the base layout whichever
// entry path reached it. A route converted to one composition answers an htmx
// swap with the same document a reader loads, and the swap site's hx-select
// picks the region out of it; that is why the HX-Request branch in RenderStatus
// is not taken here. Unconverted routes keep calling Render, whose fragment path
// is the transition seam.
func (ren *Renderer) RenderPage(w http.ResponseWriter, r *http.Request, name string, data any) error {
	return ren.renderStatus(w, r, http.StatusOK, name, data, true)
}

// RenderStatusPage is RenderPage with an explicit HTTP status, for a converted
// route whose document reports a rejected request (an expired CSRF token, say)
// without falling back to a plain-text body.
func (ren *Renderer) RenderStatusPage(w http.ResponseWriter, r *http.Request, status int, name string, data any) error {
	return ren.renderStatus(w, r, status, name, data, true)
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
	return ren.renderStatus(w, r, status, name, data, false)
}

// renderStatus is RenderStatus with the entry-path decision made explicit:
// alwaysPage bypasses the htmx fragment branch, so a converted route answers
// every path with the one document.
func (ren *Renderer) renderStatus(w http.ResponseWriter, r *http.Request, status int, name string, data any, alwaysPage bool) error {
	var fragment bytes.Buffer
	if err := ren.templates.ExecuteTemplate(&fragment, name, data); err != nil {
		return fmt.Errorf("render %q: %w", name, err)
	}

	out := fragment.Bytes()
	// A request carrying HX-Request is answered with the fragment alone. That is
	// the transition seam of one composition, not the design: tickets 04-08
	// convert each route to render the one document, and only then does this
	// branch go. It stays until they do, because a swap whose template still
	// lacks hx-select would insert a whole document inside the page (the trap
	// v2.0 ticket 02 measured).
	if alwaysPage || !IsHTMX(r) {
		shell := shellFor(name)
		shell.Pane = template.HTML(fragment.String())
		// A request with no session keeps the zero Session: the template draws
		// its identity line empty, and such a page states ChromeNone, so there
		// is no bar to draw it in.
		if ren.session != nil {
			shell.Session, _ = ren.session(r.Context())
		}
		var page bytes.Buffer
		if err := ren.templates.ExecuteTemplate(&page, layoutName, shell); err != nil {
			return fmt.Errorf("render layout %q: %w", layoutName, err)
		}
		out = page.Bytes()
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(out)
	return err
}
