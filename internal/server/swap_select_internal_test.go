package server

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

// This file guards the obligation a converted route moves onto its swap sites.
//
// A route that answers with the whole document (swapDocument in the inventory)
// sends the page, not the region; the swap site must therefore name the region it
// wants with hx-select, or htmx inserts the document's body children into the
// target and the reader gets a second app bar, main#main and folder list. That
// was the reported regression: Esc on an open message activates the message
// view's Back link, and that link asked for the page without saying which part of
// it it wanted.
//
// composition_internal_test.go models route -> answer and can never see a swap
// site's attributes: a route answering with a document is correct on its own.
// This file is the other half — swap site -> route — and the only place the two
// are compared.
//
// The census is read off the template sources rather than off rendered pages,
// because a rendered page only shows the sites its fixture data reaches: the
// message list's pager needs a second page, the calendar grid needs an event, and
// both are invisible to a test server. Every htmx request in templates/ is
// therefore enumerated from the markup and has to be declared here, which is the
// deliberate act that a new or retargeted site cannot skip. A site the reader
// drives from a script is declared too: a synthetic click carries no attributes
// of its own, so the element the script clicks is resolved against a rendered
// page and held to the same rule — that is how static/keyboard.js's Esc, the
// reported path, stays covered.

// htmxVerbs are the attributes that make an element issue a request of its own.
var htmxVerbs = []string{"hx-get", "hx-post", "hx-put", "hx-patch", "hx-delete"}

// requestOf is the request an element issues: its method, the URL template it
// goes to, and whether it issues one at all.
func requestOf(n *xhtml.Node) (method, target string, ok bool) {
	for _, verb := range htmxVerbs {
		if value := attr(n, verb); value != "" {
			return strings.ToUpper(strings.TrimPrefix(verb, "hx-")), value, true
		}
	}
	return "", "", false
}

// siteLabel names an element by tag, id and first class, as both the template
// source and the rendered page spell it. The first class is enough to tell the
// sites of one template apart, and it is the part of the class attribute that is
// written literally rather than appended by a conditional.
func siteLabel(n *xhtml.Node) string {
	label := n.Data
	if id := attr(n, "id"); id != "" {
		label += "#" + id
	}
	for _, class := range strings.Fields(attr(n, "class")) {
		if strings.Contains(class, "{{") {
			break
		}
		return label + "." + class
	}
	return label
}

// swapSite is one htmx request a template issues: the element carrying it, the
// route the request goes to, and the template that renders it.
type swapSite struct {
	template string   // the template file the element comes from
	element  string   // siteLabel of the element
	method   string   // "GET", "POST", ...
	routes   []string // the route patterns the request can go to, one per origin
	why      string   // what the routes answer with, when the census needs to say
}

func (s swapSite) String() string {
	return s.template + ": " + s.element + " issues " + s.method + " " + strings.Join(s.routes, " or ")
}

// swapSiteCensus is every htmx swap site in templates/, frozen, with the route
// each one's request goes to. It is a declaration, not documentation: adding,
// retargeting or deleting a site fails the test until this table says so.
func swapSiteCensus() []swapSite {
	return []swapSite{
		// bulk-actions.html
		{template: "templates/partials/bulk-actions.html", element: "button.bulk-delete", method: "GET", routes: []string{"/mail/bulk/delete/confirm"}},
		{template: "templates/partials/bulk-actions.html", element: "button.bulk-move-submit", method: "POST", routes: []string{"/mail/bulk/move"}},
		{template: "templates/partials/bulk-actions.html", element: "button.bulk-attention", method: "POST", routes: []string{"/mail/attention"}},
		{template: "templates/partials/bulk-actions.html", element: "button.bulk-attention (2)", method: "POST", routes: []string{"/mail/attention"}},
		{template: "templates/partials/bulk-actions.html", element: "form", method: "POST", routes: []string{"/mail/bulk/delete"}},
		{template: "templates/partials/bulk-actions.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/mail"}},
		// calendar.html
		{template: "templates/partials/calendar.html", element: "a#calendar-prev.prev", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-today.today", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-next.next", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-view-agenda", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-view-day", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-view-week", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "a#calendar-view-month", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "button.new", method: "GET", routes: []string{"/calendar/new"}},
		{template: "templates/partials/calendar.html", element: "a.title", method: "GET", routes: []string{"/calendar/event"}},
		{template: "templates/partials/calendar.html", element: "a.cell-date", method: "GET", routes: []string{"/calendar/new"}},
		{template: "templates/partials/calendar.html", element: "a", method: "GET", routes: []string{"/calendar/event"}},
		{template: "templates/partials/calendar.html", element: "a.cell-date (2)", method: "GET", routes: []string{"/calendar/new"}},
		{template: "templates/partials/calendar.html", element: "a.title (2)", method: "GET", routes: []string{"/calendar/event"}},
		{template: "templates/partials/calendar.html", element: "a.title (3)", method: "GET", routes: []string{"/calendar/event"}},
		{template: "templates/partials/calendar.html", element: "form.calendar-form", method: "POST", routes: []string{"/calendar/save"}},
		{template: "templates/partials/calendar.html", element: "button.btn-danger", method: "POST", routes: []string{"/calendar/delete"}},
		{template: "templates/partials/calendar.html", element: "a.btn-danger", method: "GET", routes: []string{"/calendar/delete/confirm"}},
		{template: "templates/partials/calendar.html", element: "button", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "form.calendar-form (2)", method: "POST", routes: []string{"/calendar/save"}},
		{template: "templates/partials/calendar.html", element: "button (2)", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "form.calendar-form (3)", method: "POST", routes: []string{"/calendar/delete"}},
		{template: "templates/partials/calendar.html", element: "button (3)", method: "GET", routes: []string{"/calendar"}},
		{template: "templates/partials/calendar.html", element: "form", method: "POST", routes: []string{"/calendar/delete"}},
		{template: "templates/partials/calendar.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/calendar"}},
		// compose.html
		{template: "templates/partials/compose.html", element: "form", method: "POST", routes: []string{"/compose/draft"}},
		{template: "templates/partials/compose.html", element: "button.btn-primary", method: "POST", routes: []string{"/compose/send"}},
		{template: "templates/partials/compose.html", element: "form (2)", method: "POST", routes: []string{"/compose/draft/discard"}},
		{template: "templates/partials/compose.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/compose/draft"}},
		{template: "templates/partials/compose.html", element: "a.btn-secondary", method: "GET", routes: []string{"/compose/draft/resume"}},
		{template: "templates/partials/compose.html", element: "a.confirm-cancel (2)", method: "GET", routes: []string{"/compose/draft/discard/confirm"}},
		{template: "templates/partials/compose.html", element: "a.btn-primary", method: "GET", routes: []string{"/compose"}},
		// contacts.html
		{template: "templates/partials/contacts.html", element: "input#contacts-query", method: "GET", routes: []string{"/contacts/list"}},
		{template: "templates/partials/contacts.html", element: "form#contact-form.contact-form", method: "POST", routes: []string{"/contacts/save"}},
		{template: "templates/partials/contacts.html", element: "a.contact-delete", method: "GET", routes: []string{"/contacts/delete/confirm"}},
		{template: "templates/partials/contacts.html", element: "button", method: "GET", routes: []string{"/contacts/edit"}},
		{template: "templates/partials/contacts.html", element: "form", method: "POST", routes: []string{"/contacts/delete"}},
		{template: "templates/partials/contacts.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/contacts"}},
		// filters.html
		{template: "templates/partials/filters.html", element: "a.btn-secondary", method: "GET", routes: []string{"/filters/script"}},
		{template: "templates/partials/filters.html", element: "select#filters-script-select", method: "GET", routes: []string{"/filters/script"}},
		{template: "templates/partials/filters.html", element: "form.filters-activate", method: "POST", routes: []string{"/filters/activate"}},
		{template: "templates/partials/filters.html", element: "a.filters-delete", method: "GET", routes: []string{"/filters/delete/confirm"}},
		{template: "templates/partials/filters.html", element: "form.filters-form", method: "POST", routes: []string{"/filters/save"}},
		{template: "templates/partials/filters.html", element: "button", method: "POST", routes: []string{"/filters/build"}},
		{template: "templates/partials/filters.html", element: "button (2)", method: "POST", routes: []string{"/filters/build"}},
		{template: "templates/partials/filters.html", element: "button (3)", method: "POST", routes: []string{"/filters/check"}},
		{template: "templates/partials/filters.html", element: "a.btn-secondary (2)", method: "GET", routes: []string{"/filters/script"}},
		{template: "templates/partials/filters.html", element: "form", method: "POST", routes: []string{"/filters/delete"}},
		{template: "templates/partials/filters.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/filters"}},
		// folder-list.html
		{template: "templates/partials/folder-list.html", element: "a#folder-{{.Name}}", method: "GET", routes: []string{"/mail"}},
		// login.html
		{template: "templates/partials/login.html", element: "form", method: "POST", routes: []string{"/login"}},
		// mail.html
		{template: "templates/partials/mail.html", element: "button.btn-primary", method: "GET", routes: []string{"/compose"}},
		{template: "templates/partials/mail.html", element: "form.quick-filter", method: "GET", routes: []string{"/mail/messages"}},
		// message-invite.html
		{template: "templates/partials/message-invite.html", element: "form.message-invite-form", method: "POST", routes: []string{"/mail/invitation"}},
		{template: "templates/partials/message-invite.html", element: "form.message-invite-form (2)", method: "POST", routes: []string{"/mail/invitation"}},
		{template: "templates/partials/message-invite.html", element: "form.message-invite-form (3)", method: "POST", routes: []string{"/mail/invitation"}},
		{template: "templates/partials/message-invite.html", element: "form.message-invite-form (4)", method: "POST", routes: []string{"/mail/invitation"}},
		{template: "templates/partials/message-invite.html", element: "form.message-invite-form (5)", method: "POST", routes: []string{"/mail/invitation"}},
		// message-list.html
		{template: "templates/partials/message-list.html", element: "a.quick-filter-clear", method: "GET", routes: []string{"/mail"}},
		{template: "templates/partials/message-list.html", element: "form#bulk-form.bulk-form", method: "POST", routes: []string{"/mail/bulk/flag"}},
		{template: "templates/partials/message-list.html", element: "a.message-link", method: "GET", routes: []string{"/mail/message"}},
		{template: "templates/partials/message-list.html", element: "a#message-pager-newer.pager-newer", method: "GET", routes: []string{"/mail/messages"}},
		{template: "templates/partials/message-list.html", element: "a#message-pager-older.pager-older", method: "GET", routes: []string{"/mail/messages"}},
		// message.html
		{template: "templates/partials/message.html", element: "a.message-back-top", method: "GET", routes: []string{"/mail/messages", "/mail/search"}},
		{template: "templates/partials/message.html", element: "a.message-sender-contact", method: "GET", routes: []string{"/contacts"}},
		{template: "templates/partials/message.html", element: "form.message-action-form", method: "POST", routes: []string{"/mail/message/flag"}},
		{template: "templates/partials/message.html", element: "form.message-action-form (2)", method: "POST", routes: []string{"/mail/attention"}},
		{template: "templates/partials/message.html", element: "form.message-action-form (3)", method: "POST", routes: []string{"/mail/attention"}},
		{template: "templates/partials/message.html", element: "a.message-dark-toggle", method: "GET", routes: []string{"/mail/message"}},
		{template: "templates/partials/message.html", element: "a.message-delete", method: "GET", routes: []string{"/mail/message/delete/confirm"}},
		{template: "templates/partials/message.html", element: "a.message-prev", method: "GET", routes: []string{"/mail/message"}},
		{template: "templates/partials/message.html", element: "a.message-next", method: "GET", routes: []string{"/mail/message"}},
		{template: "templates/partials/message.html", element: "a.message-back", method: "GET", routes: []string{"/mail/messages", "/mail/search"}},
		{template: "templates/partials/message.html", element: "form", method: "POST", routes: []string{"/mail/message/delete"}},
		{template: "templates/partials/message.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/mail/message"}},
		// realtime.html
		{template: "templates/partials/realtime.html", element: "div#realtime.realtime", method: "GET", routes: []string{"/mail/updates"}},
		// remote-content-banner.html
		{template: "templates/partials/remote-content-banner.html", element: "form.remote-content-form", method: "POST", routes: []string{"/mail/message/images"}},
		// search.html
		{template: "templates/partials/search.html", element: "a.search-chip", method: "GET", routes: []string{"/mail/search"}},
		{template: "templates/partials/search.html", element: "a#search-pager-newer.pager-newer", method: "GET", routes: []string{"/mail/search"}},
		{template: "templates/partials/search.html", element: "a#search-pager-older.pager-older", method: "GET", routes: []string{"/mail/search"}},
		// settings.html
		{template: "templates/partials/settings.html", element: "form.settings-form", method: "POST", routes: []string{"/settings"}},
		{template: "templates/partials/settings.html", element: "form.identity-form", method: "POST", routes: []string{"/settings/identities"}},
		{template: "templates/partials/settings.html", element: "a.identity-delete", method: "GET", routes: []string{"/settings/identities/delete/confirm"}},
		{template: "templates/partials/settings.html", element: "form.identity-form (2)", method: "POST", routes: []string{"/settings/identities"}},
		{template: "templates/partials/settings.html", element: "form", method: "POST", routes: []string{"/settings/identities/delete"}},
		// The calendar's Show toggles moved here from calendar.html in v2.0.
		{template: "templates/partials/settings.html", element: "form.calendar-legend-item", method: "POST", routes: []string{"/calendar/visibility"}},
		{template: "templates/partials/settings.html", element: "a.confirm-cancel", method: "GET", routes: []string{"/settings"}},
		// toast.html
		{template: "templates/partials/toast.html", element: "form.toast-form", method: "POST", routes: []string{"/undo/{id}"}},
	}
}

// documentSwapRoutesOutsideTheInventory are the routes that answer with the whole
// document and are not GET surfaces in compositionSurfaces: the compose family's
// POSTs, which renderComposePane answers with the mailbox page. A GET route
// declares itself by its inventory row (TestEveryHTMLRouteDeclaresItsSurface
// forces every registered GET pattern into that table); a POST route answering
// with a document declares itself here, and a site whose route is declared
// nowhere fails by name.
func documentSwapRoutesOutsideTheInventory() map[string]string {
	return map[string]string{
		"POST /compose/draft":         "renderComposePane answers with the mailbox page (compose.go)",
		"POST /compose/draft/discard": "renderComposePane answers with the mailbox page (compose.go)",
		"POST /compose/send":          "renderComposePane answers with the mailbox page (compose.go)",
	}
}

// fragmentSwapRoutes are the POST routes whose answer is the region alone, so
// the site must NOT name an hx-select: a selector matching nothing in a fragment
// makes htmx swap nothing and delete the target. Each entry says what the
// handler answers with, so a route whose answer changes has to change here.
func fragmentSwapRoutes() map[string]string {
	return map[string]string{
		"POST /calendar/save":              "renderCalendar answers with the #calendar region (calendar.go)",
		"POST /calendar/delete":            "renderCalendar answers with the #calendar region (calendar.go)",
		"POST /calendar/visibility":        "renderCalendar answers with the #calendar region (calendar.go)",
		"POST /contacts/save":              "renderContacts answers with the #contacts region (contacts.go)",
		"POST /contacts/delete":            "renderContactsSection answers with the #contacts region (contacts.go)",
		"POST /filters/activate":           "the filters form re-renders the #filters region (filters.go)",
		"POST /filters/build":              "the script builder re-renders the #filters region (filters.go)",
		"POST /filters/check":              "the check action re-renders the #filters region (filters.go)",
		"POST /filters/delete":             "the filters form re-renders the #filters region (filters.go)",
		"POST /filters/save":               "the filters form re-renders the #filters region (filters.go)",
		"POST /login":                      "loginError answers with the #login region (login.go)",
		"POST /mail/attention":             "renderAttention answers with the message view or the list (attention.go)",
		"POST /mail/bulk/delete":           "renderBulkOutcome answers with the #message-list region (bulk.go)",
		"POST /mail/bulk/flag":             "renderBulkOutcome answers with the #message-list region (bulk.go)",
		"POST /mail/bulk/move":             "renderBulkOutcome answers with the #message-list region (bulk.go)",
		"POST /mail/invitation":            "the RSVP endpoint re-renders the message view (invitation.go)",
		"POST /mail/message/delete":        "renderMessageStatus answers with the #mail-pane region (actions.go)",
		"POST /mail/message/flag":          "renderMessageStatus answers with the #mail-pane region (actions.go)",
		"POST /mail/message/images":        "renderMessageStatus answers with the #mail-pane region (actions.go)",
		"POST /settings":                   "renderSettings answers with the .settings region (settings.go)",
		"POST /settings/identities":        "renderSettings answers with the .settings region (settings.go)",
		"POST /settings/identities/delete": "renderSettings answers with the .settings region (settings.go)",
		"POST /undo/{id}":                  "renderUndoList answers with the out-of-band undo toast (undo.go)",
	}
}

// jsClickTarget declares one control static/ activates with a synthetic click.
// Such a click has no attributes of its own: what happens is entirely the clicked
// element's markup, so the element the selector finds is held to the same
// hx-select rule as a site the reader clicks directly.
type jsClickTarget struct {
	file     string // the script
	snippet  string // the click as the source spells it, so an undeclared new one is caught
	selector string // the element it clicks, in the subset matchSelector understands
	// censusSite is the declared site the click activates, for a control no
	// rendered page carries: the test server's mailbox is empty, so a message row
	// exists in the templates and in a real list but not in any page here.
	censusSite *swapSite
	why        string // what the click does, when it issues no request at all
}

// jsClickTargets is every synthetic click in static/, plus the one htmx.ajax
// call there. A htmx.ajax caller can override the element's hx-select, and one
// whose source is document.body has no attributes to inherit, so a call cannot be
// left to the markup: the route it goes to is declared with it.
func jsClickTargets() []jsClickTarget {
	return []jsClickTarget{
		{
			file: "static/keyboard.js", snippet: "link.click()",
			selector: ".message-link",
			// Opening a message swaps the pane with the message fragment: the route
			// answers with #mail-pane's content, so there is nothing to select.
			censusSite: &swapSite{template: "templates/partials/message-list.html", element: "a.message-link", method: "GET", routes: []string{"/mail/message"}},
		},
		{
			file: "static/keyboard.js", snippet: "back.click()",
			selector: "#message-view .message-back",
			// Esc dismisses the open message through the Back control the view renders.
		},
		{
			file: "static/keyboard.js", snippet: "el.click()",
			selector: "[data-shortcut-action]",
			// The shortcut keys activate whichever action control the current view
			// offers, so every such control has to obey the rule, not one named one.
		},
		{
			file: "static/selection.js", snippet: "box.click()",
			selector: "input[name='uid']",
			why:      "a row's checkbox toggles a sibling of the list and issues no request",
		},
	}
}

// jsHTMXAJAXCalls declares every direct htmx.ajax call in static/ with the route
// it goes to, so a new caller has to be named as deliberately as a new element.
func jsHTMXAJAXCalls() map[string]string {
	return map[string]string{
		// The long poll's re-arm: hx-swap-oob replacements for regions that already
		// exist, so there is no document to select from (a declared non-surface).
		"static/realtime.js": "GET /mail/updates",
	}
}

// renderedSurface is one surface's page, rendered once and reused.
type renderedSurface struct {
	pattern string
	route   string // "GET /mail/messages"
	doc     *xhtml.Node
}

// TestEveryHTMLRequestSiteIsDeclared is the census's completeness clause: every
// htmx request in templates/ is declared, and every declaration still matches a
// template. A new site therefore cannot reach a browser without a line here
// saying which route it asks for.
func TestEveryHTMLRequestSiteIsDeclared(t *testing.T) {
	found := templateSites(t)
	census := swapSiteCensus()

	for _, site := range found {
		if slices.ContainsFunc(census, func(declared swapSite) bool {
			return declared.template == site.template && declared.element == site.element && declared.method == site.method
		}) {
			continue
		}
		t.Errorf("%s issues %s %s and swapSiteCensus does not declare it.\n"+
			"Add {template: %q, element: %q, method: %q, routes: []string{\"<the route pattern the URL resolves to>\"}} to the census; if that route answers with the whole document, the site has to carry hx-select.",
			site.template, site.method, site.target, site.template, site.element, site.method)
	}
	for _, declared := range census {
		if !slices.ContainsFunc(found, func(site templateSite) bool {
			return site.template == declared.template && site.element == declared.element && site.method == declared.method
		}) {
			t.Errorf("swapSiteCensus declares %s, but no template renders that element issuing that request; fix the template or delete the stale entry.", declared)
		}
	}
}

// TestEverySwapSiteOfADocumentRouteNamesItsRegion is the rule: a site whose route
// answers with the whole document must name the region with hx-select, replace it
// with outerHTML, and name a selector that exists in the answer (a selector
// matching nothing makes htmx delete the target).
func TestEverySwapSiteOfADocumentRouteNamesItsRegion(t *testing.T) {
	answers := swapRouteAnswers(t)
	sites := templateSites(t)
	pages := renderSurfaces(t)

	for _, declared := range swapSiteCensus() {
		checkCensusSite(t, declared, sites, answers, pages)
	}
}

// checkCensusSite applies the rule to one declared site on every route its
// request can go to.
func checkCensusSite(t *testing.T, declared swapSite, sites []templateSite, answers map[string]bool, pages map[string]renderedSurface) {
	t.Helper()
	site := findTemplateSite(t, sites, declared)
	for _, route := range declared.routes {
		key := declared.method + " " + route
		answersWithDocument, known := answers[key]
		if !known {
			t.Errorf("%s: %s issues %s, a route nothing declares.\n"+
				"Say in compositionSurfaces (GET), or in documentSwapRoutesOutsideTheInventory / fragmentSwapRoutes (POST), whether %s answers with the whole document; if it does, the site has to carry hx-select.",
				declared.template, declared.element, key, key)
			continue
		}
		if !answersWithDocument {
			// A fragment answer needs no hx-select, and selecting out of one is
			// harmless while the fragment's root is the region it names. The
			// composition test pins what a fragment swap lands with; this guard is
			// about the document answer, where a missing hx-select nests a surface.
			continue
		}
		checkDocumentSwapSite(t, declared, site.node, key, pages)
	}
}

// checkDocumentSwapSite holds one site of a document route to the swap contract:
// hx-select names the region, hx-swap replaces it, and the selector exists in the
// document the route answers with.
func checkDocumentSwapSite(t *testing.T, site swapSite, element *xhtml.Node, route string, pages map[string]renderedSurface) {
	t.Helper()
	selector := attr(element, "hx-select")
	target := attr(element, "hx-target")
	swap := attr(element, "hx-swap")
	if selector == "" {
		t.Errorf("%s: %s asks for %s, which answers with the whole document, and carries no hx-select — htmx would insert that document's body into %q and the reader would get a second app bar, main#main and folder list.\nAdd hx-select=%q hx-swap=\"outerHTML\".",
			site.template, site.element, route, target, target)
		return
	}
	if mode, _, _ := strings.Cut(swap, " "); mode != "outerHTML" {
		t.Errorf("%s: %s selects %q into %q but swaps %q; the selected region replaces the target, so the swap has to be outerHTML or it nests inside itself.",
			site.template, site.element, selector, target, swap)
	}
	if answer, rendered := pages[route]; rendered {
		if findElement(answer.doc, selector) == nil {
			t.Errorf("%s: %s selects %q out of %s, but that answer does not contain it — htmx would swap nothing and delete the target.",
				site.template, site.element, selector, route)
		}
	}
}

// TestTheCensusSeesWhatTheReaderSees is the bridge between the two views of the
// pages: every htmx request a rendered page carries is found by the template
// scan, and resolves to the route the census declares for it. Without it, the
// static census could agree with itself while missing what a browser actually
// sends.
func TestTheCensusSeesWhatTheReaderSees(t *testing.T) {
	found := templateSites(t)
	census := swapSiteCensus()
	checked := 0

	for _, page := range renderSurfaces(t) {
		walkElements(page.doc, func(n *xhtml.Node) {
			method, target, ok := requestOf(n)
			if !ok {
				return
			}
			route := resolveRoute(t, method, target)
			checked++
			label := siteLabel(n)
			matches := slices.DeleteFunc(slices.Clone(census), func(declared swapSite) bool {
				return declared.method != method || !slices.Contains(declared.routes, route)
			})
			if len(matches) == 0 {
				t.Errorf("%s renders %s, which issues %s %s, and no census entry declares both; the census and the pages disagree.",
					page.route, label, method, route)
				return
			}
			if !slices.ContainsFunc(found, func(site templateSite) bool {
				return site.element == label && site.method == method
			}) {
				t.Errorf("%s renders %s (%s %s) and the template scan does not find that site; the scan is missing a template or a spelling.",
					page.route, label, method, route)
			}
		})
	}
	if checked == 0 {
		t.Fatal("no htmx site found on a rendered page, so the census is not being checked against what a browser sends")
	}
}

// TestTheSwapSiteGuardSeesEverySyntheticClick keeps the script side honest: every
// .click() in static/ has to be declared with the element it clicks, every
// declared element has to be found in a rendered page (an entry that resolves to
// nothing checks nothing), and the element it clicks is held to the swap rule.
func TestTheSwapSiteGuardSeesEverySyntheticClick(t *testing.T) {
	targets := jsClickTargets()
	pages := renderSurfaces(t)
	answers := swapRouteAnswers(t)

	for _, path := range staticScripts(t) {
		name := filepath.Base(path)
		source := readFile(t, path)
		for line := range strings.SplitSeq(source, "\n") {
			if !strings.Contains(line, ".click()") {
				continue
			}
			declared := slices.ContainsFunc(targets, func(target jsClickTarget) bool {
				return target.file == "static/"+name && strings.Contains(line, target.snippet)
			})
			if !declared {
				t.Errorf("static/%s clicks an element on %q and no jsClickTargets entry declares it.\n"+
					"A click the guard cannot see is a request whose hx-select nothing checks: declare it with the selector it clicks.",
					name, strings.TrimSpace(line))
			}
		}
		if strings.Contains(source, "htmx.ajax(") {
			if _, declared := jsHTMXAJAXCalls()["static/"+name]; !declared {
				t.Errorf("static/%s calls htmx.ajax and jsHTMXAJAXCalls does not declare the route it goes to.\n"+
					"A JS-issued request is not saved by any element's attributes: declare its route, and pass select: in its options if that route answers with a document.",
					name)
			}
		}
	}

	for _, target := range targets {
		if target.why != "" {
			continue
		}
		matched := false
		for _, page := range pages {
			for _, element := range matchSelector(page.doc, target.selector) {
				matched = true
				owner := htmxOwner(element)
				if owner == nil {
					// A plain link or a control outside any htmx form: activating it is a
					// full page load, which has no swap to get wrong.
					continue
				}
				method, url, ok := requestOf(owner)
				if !ok {
					t.Errorf("%s clicks %s, whose nearest htmx ancestor issues no request", target.file, target.selector)
					continue
				}
				route := resolveRoute(t, method, url)
				answersWithDocument, known := answers[method+" "+route]
				if !known {
					t.Errorf("%s clicks %s, which issues %s %s, a route nothing declares.", target.file, target.selector, method, route)
					continue
				}
				if !answersWithDocument {
					continue
				}
				site := swapSite{template: target.file, element: siteLabel(owner), method: method}
				checkDocumentSwapSite(t, site, owner, method+" "+route, pages)
			}
		}
		if matched {
			continue
		}
		if target.censusSite == nil {
			t.Errorf("jsClickTargets declares %s clicking %q, but no rendered page contains it; give the entry the census site it activates, or fix the selector.",
				target.file, target.selector)
			continue
		}
		checkCensusSite(t, *target.censusSite, templateSites(t), answers, pages)
	}
}

// templateSite is one htmx request as a template writes it: the element, the URL
// template it asks for, and the node, so the swap rule can read its attributes.
type templateSite struct {
	template string
	element  string
	method   string
	target   string // the URL as written: a literal path, or a template expression
	node     *xhtml.Node
}

func findTemplateSite(t *testing.T, sites []templateSite, declared swapSite) templateSite {
	t.Helper()
	at := slices.IndexFunc(sites, func(site templateSite) bool {
		return site.template == declared.template && site.element == declared.element && site.method == declared.method
	})
	if at < 0 {
		t.Fatalf("swapSiteCensus declares %s and no template renders it", declared)
	}
	return sites[at]
}

// templateSites reads every htmx request out of templates/. It tokenizes the
// sources rather than parsing them, because the markup is a Go template: the
// tokenizer is only asked for tags and their attributes, which template actions
// inside a value leave intact.
func templateSites(t *testing.T) []templateSite {
	t.Helper()
	var sites []templateSite
	for _, path := range templateFiles(t) {
		root := filepath.Join("..", "..")
		source := readFile(t, path)
		tokenizer := xhtml.NewTokenizer(strings.NewReader(source))
		seen := map[string]int{}
		for {
			switch tokenizer.Next() {
			case xhtml.ErrorToken:
				goto next
			case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
				token := tokenizer.Token()
				if token.DataAtom == 0 && token.Data == "" {
					continue
				}
				node := &xhtml.Node{Type: xhtml.ElementNode, Data: token.Data, Attr: token.Attr}
				method, target, ok := requestOf(node)
				if !ok {
					continue
				}
				element := siteLabel(node)
				seen[element+" "+method]++
				if nth := seen[element+" "+method]; nth > 1 {
					// Sites of one template are told apart by occurrence, so a second
					// copy of the same element is its own declaration.
					element += " (" + strconv.Itoa(nth) + ")"
				}
				sites = append(sites, templateSite{
					template: filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator))),
					element:  element, method: method, target: target, node: node,
				})
			}
		}
	next:
	}
	if len(sites) == 0 {
		t.Fatal("no htmx request found in templates/, so this guard checks nothing")
	}
	return sites
}

// templateFiles is every template source, in a stable order.
func templateFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, pattern := range []string{"../../templates/*.html", "../../templates/partials/*.html"} {
		matched, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatalf("list %s: %v", pattern, err)
		}
		files = append(files, matched...)
	}
	slices.Sort(files)
	return files
}

// staticScripts is every script in static/, minus the htmx library itself, which
// defines ajax and clicks nothing.
func staticScripts(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../../static/*.js")
	if err != nil {
		t.Fatalf("list the static scripts: %v", err)
	}
	return slices.DeleteFunc(files, func(path string) bool { return filepath.Base(path) == "htmx.min.js" })
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// renderSurfaces renders every surface in the inventory once, keyed by route.
func renderSurfaces(t *testing.T) map[string]renderedSurface {
	t.Helper()
	pages := map[string]renderedSurface{}
	for _, surface := range compositionSurfaces(t) {
		page := renderSurfaceEntryPath(t, surface, entryPlain)
		doc, err := xhtml.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatalf("%s does not parse as HTML: %v", surface.pattern, err)
		}
		route := "GET " + surface.pattern
		pages[route] = renderedSurface{pattern: surface.pattern, route: route, doc: doc}
	}
	return pages
}

// swapRouteAnswers says, for every route a site may target, whether the answer is
// the whole document. GET routes come from the inventory (which the route
// completeness test keeps complete); the compose POSTs are declared here.
func swapRouteAnswers(t *testing.T) map[string]bool {
	t.Helper()
	answers := make(map[string]bool)
	for _, surface := range compositionSurfaces(t) {
		answers["GET "+surface.pattern] = surface.swap == swapDocument
	}
	for pattern := range nonSurfaceGETRoutes() {
		answers["GET "+pattern] = false
	}
	for pattern := range documentSwapRoutesOutsideTheInventory() {
		answers[pattern] = true
	}
	for pattern := range fragmentSwapRoutes() {
		answers[pattern] = false
	}
	if len(answers) == 0 {
		t.Fatal("no route answers are known, so the guard cannot classify a single swap site")
	}
	return answers
}

// resolveRoute maps a request URL to the path the router registered it under, and
// fails when no pattern answers it: a request to a URL no handler serves cannot
// be classified, so it must not pass quietly.
func resolveRoute(t *testing.T, method, url string) string {
	t.Helper()
	path, _, _ := strings.Cut(url, "?")
	pattern := method + " " + path
	if !registeredPatterns(t)[pattern] {
		t.Errorf("a swap site issues %s, which the router does not register; a request no handler answers cannot be checked.", pattern)
	}
	return path
}

// registeredPatterns is the router's own list, through the same recording
// registrar the route completeness test uses.
func registeredPatterns(t *testing.T) map[string]bool {
	t.Helper()
	rec := &recordingRegistrar{}
	settingsTestServer(t, nil).registerRoutes(rec, nil)
	patterns := make(map[string]bool, len(rec.patterns))
	for _, pattern := range rec.patterns {
		patterns[pattern] = true
	}
	if len(patterns) == 0 {
		t.Fatal("the router registered no patterns, so no swap site can be resolved to a route")
	}
	return patterns
}

// htmxOwner is the nearest element that issues a request: the clicked control
// itself, or the form it submits through.
func htmxOwner(n *xhtml.Node) *xhtml.Node {
	for current := n; current != nil; current = current.Parent {
		if _, _, ok := requestOf(current); ok {
			return current
		}
	}
	return nil
}

// matchSelector resolves the small selector subset the scripts use: descendant
// steps, each of them #id, .class, tag, tag.class, [attr] or tag[attr='value'].
func matchSelector(root *xhtml.Node, selector string) []*xhtml.Node {
	nodes := []*xhtml.Node{root}
	for step := range strings.FieldsSeq(selector) {
		var found []*xhtml.Node
		for _, node := range nodes {
			walkElements(node, func(n *xhtml.Node) {
				if n != node && stepMatches(n, step) && !slices.Contains(found, n) {
					found = append(found, n)
				}
			})
		}
		nodes = found
	}
	return nodes
}

// stepMatches is one step of matchSelector's subset.
func stepMatches(n *xhtml.Node, step string) bool {
	if rest, ok := strings.CutPrefix(step, "["); ok {
		name := strings.TrimSuffix(rest, "]")
		if at, want, ok := strings.Cut(name, "="); ok {
			return attr(n, at) == strings.Trim(want, "'\"")
		}
		return attr(n, name) != ""
	}
	if id, ok := strings.CutPrefix(step, "#"); ok {
		return attr(n, "id") == id
	}
	tag, class, _ := strings.Cut(step, ".")
	return (tag == "" || n.Data == tag) && (class == "" || hasClass(n, class))
}
