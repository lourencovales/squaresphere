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
}

// Renderer renders page fragments and the full layout from a parsed template
// set.
type Renderer struct {
	templates *template.Template
}

// New parses the base layout plus every page fragment. The layout lives at the
// root of templatesFS; fragments live under partials/.
func New(templatesFS fs.FS) (*Renderer, error) {
	t, err := template.ParseFS(templatesFS, "*.html", "partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	return &Renderer{templates: t}, nil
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
		var page bytes.Buffer
		if err := ren.templates.ExecuteTemplate(&page, layoutName, Page{Body: template.HTML(fragment.String())}); err != nil {
			return fmt.Errorf("render layout %q: %w", layoutName, err)
		}
		out = page.Bytes()
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, err := w.Write(out)
	return err
}
