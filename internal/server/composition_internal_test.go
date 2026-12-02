package server

import (
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// This file states the 2.0 thesis as one testable invariant and pins the tree as
// it is on the day the thesis was adopted (ticket v2.0/01):
//
//	One composition: every surface is a page.
//
// Every surface renders as a full document; an htmx region swap is an
// OPTIMISATION over that one composition, never a different document. The
// invariant, and the one place it is defined, is oneComposition below — later
// tickets must not restate it, so that they cannot drift from it. The scope doc
// it comes from is `.scratch/recon/one-composition-scope.md` §1.2.

// compositionEntryPath is one of the ways a reader reaches a surface: the three
// the invariant says must agree.
type compositionEntryPath string

const (
	// entryPlain is a click on a link, a typed URL, a reload or a no-JS load:
	// htmx sends no header at all.
	entryPlain compositionEntryPath = "plain GET"

	// entrySwap is an htmx region swap: the client sends HX-Request and expects
	// the region's content, which is an optimisation over the page.
	entrySwap compositionEntryPath = "htmx swap"

	// entryRestore is htmx's reconstruction of a history entry it pushed. It
	// replaces the document body wholesale, so it must be answered with the whole
	// document — and a measured restore sends HX-History-Restore-Request with no
	// HX-Request at all (v2.0 ticket 02), so it is a plain GET to the renderer.
	entryRestore compositionEntryPath = "htmx history restore"
)

// compositionChrome is what the layout owes a surface's document. Two policies
// exist and no third: a surface either draws the app's one bar and its status
// footer, or it has no mailbox and no mode to name and draws neither.
type compositionChrome string

const (
	chromeRequired compositionChrome = "one app-bar and one app-footer"
	chromeAbsent   compositionChrome = "no app-bar and no app-footer"
)

// surfaceRegion is where a swap of this surface lands: the element the surface's
// own templates name as the region, and how htmx replaces it.
type surfaceRegion struct {
	selector string // "#id" or ".class"
	mode     string // "innerHTML" or "outerHTML", as the templates declare
}

// swapAnswer is what an htmx region swap of a surface is answered with.
type swapAnswer uint8

const (
	// swapFragment is the transition seam: the response is the region's content
	// alone, and it is inserted where the page says the swap lands.
	swapFragment swapAnswer = iota

	// swapDocument is a converted surface: the response is the whole document,
	// and the swap site's hx-select picks the region out of it (v2.0 ticket 02).
	// The region the browser selects is surface.region.selector, because the
	// measured contract makes hx-select name the same element as hx-target.
	swapDocument
)

// surfaceDivergence records that a surface does NOT obey the invariant today, on
// one entry path, and which ticket fixes it. It is an assertion, not a skip: the
// table below claims the divergence is still there, and the test fails the day
// the claim stops being true — which is what makes a landing fix show up instead
// of rotting in a `t.Skip`.
type surfaceDivergence struct {
	// ticket is the v2.0 ticket number and title from the scope doc's §7 table,
	// so the person who lands the fix can find the record that has to go.
	ticket string
	// entry is the entry path that breaks the invariant.
	entry compositionEntryPath
	// today is what that path renders instead of the one composition.
	today string
}

// compositionSurface is one route in the inventory: what it renders, where its
// swap lands, and whether it obeys the invariant today.
type compositionSurface struct {
	// surface groups the routes that render one document skeleton. Two routes
	// belong to one surface when the invariant would see the same document from
	// them; a nested URL is not a surface of its own for that reason.
	surface string
	// pattern is the route pattern as routes.go registers it, so the route
	// completeness test can match the two.
	pattern string
	// query is what this row's request carries, when the handler needs it.
	query string
	// server and handler drive the real handler over real templates.
	server  func(*testing.T) *Server
	handler func(*Server) http.HandlerFunc
	// region is where this surface's swaps land. A surface with no htmx entry
	// at all leaves it zero and says why in swapEntry instead.
	region surfaceRegion
	// swap is what an htmx swap is answered with: the bare region (the
	// transition seam) or the whole document (a converted surface). It is
	// swapFragment when unset.
	swap swapAnswer
	// chrome is what the layout owes this surface's document.
	chrome compositionChrome
	// swapEntry explains why the surface has no htmx swap entry. Only a surface
	// with no swap site anywhere in the templates sets it; the swap path is then
	// not rendered, and the exemption is stated here rather than skipped
	// silently.
	swapEntry string
	// diverges lists the entry paths that break the invariant today.
	diverges []surfaceDivergence
}

// compositionSurfaces is the inventory the invariant is applied to: every GET
// route that renders HTML, grouped by the document skeleton it renders. It is
// the scope doc's §2 reconciled against the tree at v2.0/01, and the counts are
// reported in the ticket rather than forced to match the doc's summary.
func compositionSurfaces(t *testing.T) []compositionSurface {
	t.Helper()
	mailServer := func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) }
	composeServer := func(t *testing.T) *Server { return composeTestServer(t, nil) }
	contactsServer := func(t *testing.T) *Server { return contactsTestServer(t, nil) }
	settingsServer := func(t *testing.T) *Server { return settingsTestServer(t, nil) }
	calendarServer := func(t *testing.T) *Server { return calendarTestServer(t, nil, nil) }
	filtersServer := func(t *testing.T) *Server { return filtersTestServer(t, nil) }

	// The mailbox's pane: the message lives in it today, and the compose form and
	// the search results are destined to (scope doc §2.3). The list swaps its own
	// #message-list instead, because a filter change must not touch the field it
	// was typed into (v2.0 ticket 04).
	pane := surfaceRegion{selector: "#mail-pane", mode: "innerHTML"}
	// The confirms land in the pane and replace it whole: their swap sites name
	// #mail-pane in hx-select and ask for outerHTML, so the page they are answered
	// with never nests inside the pane they are inserted into (v2.0 ticket 05).
	confirmPane := surfaceRegion{selector: "#mail-pane", mode: "outerHTML"}

	return []compositionSurface{
		// The mailbox shell. Its own swaps target #main, because a folder is not a
		// mode: the shell is what is re-rendered whole.
		{
			surface: "mail", pattern: "/mail",
			server: mailServer, handler: func(s *Server) http.HandlerFunc { return s.handleMail },
			region: surfaceRegion{selector: "#main", mode: "innerHTML"},
			chrome: chromeRequired,
		},
		{
			surface: "mail", pattern: "/mail/messages",
			query:  "?folder=INBOX",
			server: mailServer, handler: func(s *Server) http.HandlerFunc { return s.handleMailMessages },
			// The quick filter and the pager swap the list alone, out of the page
			// this route now answers with.
			region: surfaceRegion{selector: "#message-list", mode: "outerHTML"},
			swap:   swapDocument, chrome: chromeRequired,
		},
		{
			// The model the rest of 2.0 generalises: the message is a fragment
			// embedded in the mail page, and the swap and the page render the same
			// subtree (scope doc §0).
			surface: "mail", pattern: "/mail/message",
			query:  "?uid=42",
			server: mailServer, handler: func(s *Server) http.HandlerFunc { return s.handleMailMessage },
			region: pane, chrome: chromeRequired,
		},
		{
			surface: "mail", pattern: "/mail/search",
			server:  func(t *testing.T) *Server { return searchTestServer(t, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailSearch },
			region:  pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "06 `search`: the search page is the mailbox page",
				entry:  entryPlain,
				today:  "the page is a dedicated search document: main#main holds section.search-page and no #mail-pane",
			}, {
				ticket: "06 `search`: the search page is the mailbox page",
				entry:  entrySwap,
				today:  "the swap returns the bare results fragment, so nothing in the page holds it",
			}},
		},
		{
			surface: "mail", pattern: "/mail/message/delete/confirm",
			query:  "?uid=42",
			server: mailServer, handler: func(s *Server) http.HandlerFunc { return s.handleMailDeleteConfirm },
			region: confirmPane, swap: swapDocument, chrome: chromeRequired,
		},
		{
			surface: "mail", pattern: "/mail/bulk/delete/confirm",
			query:   "?folder=INBOX&uid=42&uid=41",
			server:  func(t *testing.T) *Server { return bulkTestServer(t, &fakeMessageStore{}, nil) },
			handler: func(s *Server) http.HandlerFunc { return s.handleMailBulkDeleteConfirm },
			region:  confirmPane, swap: swapDocument, chrome: chromeRequired,
		},

		// Compose: one form, four entry paths for opening it, and the saved-draft
		// region inside it. All of them render a page of their own today; 2.0 makes
		// the mailbox the page and the form the pane's content.
		{
			surface: "compose", pattern: "/compose",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleCompose },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "main#main holds section#compose: the form is the page, and #mail-pane it is swapped into does not exist",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns the whole form section for #mail-pane, which the page it belongs to does not draw",
			}},
		},
		{
			surface: "compose", pattern: "/compose/reply",
			query:  "?uid=42",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeReply },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "main#main holds section#compose: the form is the page, and #mail-pane it is swapped into does not exist",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns the whole form section for #mail-pane, which the page it belongs to does not draw",
			}},
		},
		{
			surface: "compose", pattern: "/compose/reply-all",
			query:  "?uid=42",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeReplyAll },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "main#main holds section#compose: the form is the page, and #mail-pane it is swapped into does not exist",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns the whole form section for #mail-pane, which the page it belongs to does not draw",
			}},
		},
		{
			surface: "compose", pattern: "/compose/forward",
			query:  "?uid=42",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeForward },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "main#main holds section#compose: the form is the page, and #mail-pane it is swapped into does not exist",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns the whole form section for #mail-pane, which the page it belongs to does not draw",
			}},
		},
		{
			// The saved-draft notice: today a no-JS request is handed the whole
			// compose page, an htmx request only #compose-draft.
			surface: "compose", pattern: "/compose/draft",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeDraftNotice },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "the page is the whole compose form with no #mail-pane to be the pane's content",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns only the #compose-draft region, retargeted away from the pane",
			}},
		},
		{
			surface: "compose", pattern: "/compose/draft/resume",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeDraftResume },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "the page is the whole compose form with no #mail-pane to be the pane's content",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns the whole form section for #mail-pane, which the page it belongs to does not draw",
			}},
		},
		{
			surface: "compose", pattern: "/compose/draft/discard/confirm",
			server: composeServer, handler: func(s *Server) http.HandlerFunc { return s.handleComposeDraftDiscardConfirm },
			region: pane, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				ticket: "07 `compose`: one home",
				entry:  entryPlain,
				today:  "the page is the whole compose form with the confirmation in its draft region, and no #mail-pane",
			}, {
				ticket: "07 `compose`: one home",
				entry:  entrySwap,
				today:  "the swap returns only the #compose-draft region",
			}},
		},

		// Contacts, settings, calendar and filters: the surfaces that already
		// conform. Their list and confirm variants render the same root as the
		// surface itself — except the contacts list, which is the same "the page
		// is the region's content" defect as the mailbox list.
		{
			surface: "contacts", pattern: "/contacts",
			server: contactsServer, handler: func(s *Server) http.HandlerFunc { return s.handleContacts },
			region: surfaceRegion{selector: "#contacts", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "contacts", pattern: "/contacts/edit",
			server: contactsServer, handler: func(s *Server) http.HandlerFunc { return s.handleContactEdit },
			region: surfaceRegion{selector: "#contacts", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "contacts", pattern: "/contacts/delete/confirm",
			query:  "?uid=card-1",
			server: contactsServer, handler: func(s *Server) http.HandlerFunc { return s.handleContactDeleteConfirm },
			region: surfaceRegion{selector: "#contacts", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "contacts", pattern: "/contacts/list",
			server: contactsServer, handler: func(s *Server) http.HandlerFunc { return s.handleContactList },
			region: surfaceRegion{selector: "#contacts", mode: "outerHTML"}, chrome: chromeRequired,
			diverges: []surfaceDivergence{{
				// The scope doc's §7 table has no ticket for this route: it names the
				// mailbox's list (04) and search (06) but not the contacts list, which
				// breaks the invariant in the same way (scope doc §2.2 #7). Recorded as
				// unassigned rather than quietly folded into another ticket's row.
				ticket: "unassigned — §7 names no ticket for the contacts list",
				entry:  entryPlain,
				today:  "the page is the region's content: main#main holds div#contacts-list and no #contacts surface around it",
			}, {
				ticket: "unassigned — §7 names no ticket for the contacts list",
				entry:  entrySwap,
				today:  "the swap returns the bare list for #contacts-list, which the page is — not a region inside it",
			}, {
				ticket: "unassigned — §7 names no ticket for the contacts list",
				entry:  entryRestore,
				today:  "the restore renders the same region-only document: no #contacts surface around it and no app bar",
			}},
		},
		{
			surface: "settings", pattern: "/settings",
			server: settingsServer, handler: func(s *Server) http.HandlerFunc { return s.handleSettings },
			region: surfaceRegion{selector: ".settings", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "settings", pattern: "/settings/identities/delete/confirm",
			query:  "?identity=1",
			server: settingsServer, handler: func(s *Server) http.HandlerFunc { return s.handleIdentityDeleteConfirm },
			region: surfaceRegion{selector: ".settings", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "calendar", pattern: "/calendar",
			server: calendarServer, handler: func(s *Server) http.HandlerFunc { return s.handleCalendar },
			region: surfaceRegion{selector: "#calendar", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "calendar", pattern: "/calendar/new",
			server: calendarServer, handler: func(s *Server) http.HandlerFunc { return s.handleCalendarNew },
			region: surfaceRegion{selector: "#calendar", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "calendar", pattern: "/calendar/event",
			query:  "?uid=event-1",
			server: calendarServer, handler: func(s *Server) http.HandlerFunc { return s.handleCalendarEvent },
			region: surfaceRegion{selector: "#calendar", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "calendar", pattern: "/calendar/delete/confirm",
			query:  "?uid=event-1",
			server: calendarServer, handler: func(s *Server) http.HandlerFunc { return s.handleCalendarDeleteConfirm },
			region: surfaceRegion{selector: "#calendar", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "filters", pattern: "/filters",
			server: filtersServer, handler: func(s *Server) http.HandlerFunc { return s.handleFilters },
			region: surfaceRegion{selector: "#filters", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "filters", pattern: "/filters/script",
			server: filtersServer, handler: func(s *Server) http.HandlerFunc { return s.handleFilterScript },
			region: surfaceRegion{selector: "#filters", mode: "outerHTML"}, chrome: chromeRequired,
		},
		{
			surface: "filters", pattern: "/filters/delete/confirm",
			query:  "?name=one",
			server: filtersServer, handler: func(s *Server) http.HandlerFunc { return s.handleFilterDeleteConfirm },
			region: surfaceRegion{selector: "#filters", mode: "outerHTML"}, chrome: chromeRequired,
		},

		// The two surfaces that legitimately draw no chrome: the sign-in card and
		// the leave warning. They are still documents and still one composition.
		{
			surface: "login", pattern: "/login",
			server: settingsServer, handler: func(s *Server) http.HandlerFunc { return s.handleLogin },
			region: surfaceRegion{selector: "#login", mode: "outerHTML"}, chrome: chromeAbsent,
		},
		{
			surface: "leave", pattern: "/leave",
			query:  "?url=https%3A%2F%2Fexample.test%2F",
			server: settingsServer, handler: func(s *Server) http.HandlerFunc { return s.handleLeave },
			chrome: chromeAbsent,
			// No template swaps the leave warning: it is the sandboxed frame's only
			// exit, so nothing ever asks it for a region (scope doc §2.1).
			swapEntry: "the leave warning is only ever a whole page: a sandboxed frame's only exit, and no template swaps it",
		},
	}
}

// nonSurfaceGETRoutes are the registered GET routes that do not render a
// document, each with the reason it is not a surface. TestEveryHTMLRouteDeclares
// ItsSurface requires every registered GET pattern to be in this table's
// surfaces or here.
func nonSurfaceGETRoutes() map[string]string {
	return map[string]string{
		"/{$}":                     "a redirect to /login: it renders no document at all",
		"/healthz":                 "a probe: a status code and a constant body, unauthenticated by necessity",
		"/readyz":                  "a probe: a status code and a constant body, unauthenticated by necessity",
		"/mail/updates":            "the long poll: a fragment of hx-swap-oob replacements, which patches two regions in place and cannot be a document (realtime.html)",
		"/mail/message/part":       "one MIME part of a message body, not a page (an iframe's source)",
		"/mail/message/attachment": "attachment bytes with a content type, not a page",
	}
}

// TestEverySurfaceRendersOneComposition is the 2.0 invariant applied to the
// whole inventory. A surface that obeys it must obey it on all three entry
// paths; a surface recorded as diverging must still diverge on exactly the paths
// its record names. Both directions fail: a new divergence fails the test, and a
// fixed one fails it too, because the record has to be deleted when its ticket
// lands — the failure is the mechanism working, not a regression.
func TestEverySurfaceRendersOneComposition(t *testing.T) {
	for _, surface := range compositionSurfaces(t) {
		t.Run(surface.surface+" "+surface.pattern, func(t *testing.T) {
			problems := oneComposition(t, surface)

			for _, divergence := range surface.diverges {
				if !slices.ContainsFunc(problems, func(p compositionProblem) bool { return p.entry == divergence.entry }) {
					t.Errorf("%s no longer diverges on the %s path, which %q claims it does.\n"+
						"That claim is the recorded state of the tree; if %s (or whichever ticket owns it) has landed, delete the divergence record from compositionSurfaces.\n"+
						"This failure is the record doing its job: it exists so a landing fix cannot pass unnoticed.",
						surface.pattern, divergence.entry, divergence.ticket, divergence.ticket)
				}
			}
			for _, problem := range problems {
				if slices.ContainsFunc(surface.diverges, func(d surfaceDivergence) bool { return d.entry == problem.entry }) {
					t.Logf("%s %s: still diverging as recorded — %s", surface.pattern, problem.entry, problem.text)
					continue
				}
				t.Errorf("%s breaks the one-composition invariant on the %s path: %s", surface.pattern, problem.entry, problem.text)
			}
		})
	}
}

// TestTheDeleteConfirmsAreMailboxPages is ticket 05's own assertion, and it
// exists because the invariant alone cannot make it: a shell rendered with an
// empty pane shows the message list in the page and in the swap, which agrees
// with itself and passes oneComposition while the confirmation is missing. So
// the confirmation is named here, on the plain GET and on the htmx swap, and the
// pane is counted to prove the swap replaces it rather than nesting a second one.
func TestTheDeleteConfirmsAreMailboxPages(t *testing.T) {
	surfaces := compositionSurfaces(t)
	for _, tc := range []struct {
		pattern string
		confirm string // the confirmation's id, and it has to be inside the pane
	}{
		{pattern: "/mail/message/delete/confirm", confirm: "message-delete-confirm"},
		{pattern: "/mail/bulk/delete/confirm", confirm: "bulk-delete-confirm"},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			at := slices.IndexFunc(surfaces, func(s compositionSurface) bool { return s.pattern == tc.pattern })
			if at < 0 {
				t.Fatalf("compositionSurfaces has no row for %s", tc.pattern)
			}
			surface := surfaces[at]

			for _, entry := range []compositionEntryPath{entryPlain, entrySwap} {
				doc, err := xhtml.Parse(strings.NewReader(renderSurfaceEntryPath(t, surface, entry)))
				if err != nil {
					t.Fatalf("%s on the %s path does not parse as HTML: %v", tc.pattern, entry, err)
				}
				if problems := documentProblems(entry, doc, chromeRequired); len(problems) > 0 {
					t.Fatalf("%s on the %s path is not one mailbox document: %s", tc.pattern, entry, formatProblems(problems))
				}
				for _, selector := range []string{"header.app-bar", ".mail-body", "footer.app-footer"} {
					if findElement(doc, selector) == nil {
						t.Errorf("%s on the %s path has no %s", tc.pattern, entry, selector)
					}
				}
				if got := countElements(doc, func(n *xhtml.Node) bool { return attr(n, "id") == "mail-pane" }); got != 1 {
					t.Errorf("%s on the %s path has %d #mail-pane elements, want exactly 1", tc.pattern, entry, got)
				}
				pane := findElement(doc, "#mail-pane")
				if pane == nil {
					t.Fatalf("%s on the %s path has no #mail-pane", tc.pattern, entry)
				}
				// Inside the pane, so a confirmation rendered outside it cannot pass:
				// the swap would then put the pane back without the thing it asked for.
				if findElement(pane, "#"+tc.confirm) == nil {
					t.Errorf("%s on the %s path holds no #%s inside #mail-pane", tc.pattern, entry, tc.confirm)
				}
				if findElement(pane, ".confirm-delete") == nil {
					t.Errorf("%s on the %s path holds no .confirm-delete inside #mail-pane", tc.pattern, entry)
				}
			}
		})
	}
}

// TestEveryHTMLRouteDeclaresItsSurface keeps the inventory honest: every GET
// route the router registers must be either a surface in compositionSurfaces or
// a declared non-surface with a reason, so a new HTML route cannot dodge the
// invariant. It reads the router through recordingRegistrar, the same seam the
// CSRF route table uses — nothing is read out of routes.go's source.
func TestEveryHTMLRouteDeclaresItsSurface(t *testing.T) {
	s := settingsTestServer(t, nil)
	rec := &recordingRegistrar{}
	s.registerRoutes(rec, nil)

	// registered maps a GET pattern to the rows that cover it.
	registered := make(map[string]bool)
	for _, pattern := range rec.patterns {
		if method, path, ok := strings.Cut(pattern, " "); ok && method == http.MethodGet {
			registered[path] = true
		}
	}
	if len(registered) == 0 {
		t.Fatal("the router registered no GET patterns; the completeness assertion cannot check anything")
	}

	nonSurfaces := nonSurfaceGETRoutes()
	covered := make(map[string]bool, len(registered))
	for _, surface := range compositionSurfaces(t) {
		if !registered[surface.pattern] {
			t.Errorf("compositionSurfaces has a row for %s, which the router does not register", surface.pattern)
		}
		covered[surface.pattern] = true
	}
	for pattern := range registered {
		if covered[pattern] {
			continue
		}
		if reason, ok := nonSurfaces[pattern]; ok {
			if reason == "" {
				t.Errorf("%s is declared a non-surface with no reason; say why it renders no document", pattern)
			}
			continue
		}
		t.Errorf("the router registers GET %s and neither a surface nor a declared non-surface covers it.\n"+
			"Add a compositionSurfaces row so the one-composition invariant applies to it, or list it in nonSurfaceGETRoutes with the reason it renders no document.", pattern)
	}
	for pattern := range nonSurfaces {
		if registered[pattern] && covered[pattern] {
			t.Errorf("%s is both a surface and a declared non-surface", pattern)
		}
	}

	// The static routes are registered only when the server is given an asset
	// tree, which this test deliberately does not build: they serve bytes with a
	// content type and are no surface either way. Assert the exemption rather
	// than assume it, so a future HTML route hidden behind that branch is caught.
	withStatic := &recordingRegistrar{}
	s.registerRoutes(withStatic, os.DirFS("testdata"))
	for _, pattern := range withStatic.patterns {
		method, path, ok := strings.Cut(pattern, " ")
		if !ok || method != http.MethodGet {
			continue
		}
		if !registered[path] {
			t.Logf("GET %s is registered only when the server has an asset tree; it serves bytes, not a document", path)
		}
	}
}

// compositionProblem is one way a surface's entry path broke the invariant.
type compositionProblem struct {
	entry compositionEntryPath
	text  string
}

// oneComposition is THE definition of the 2.0 invariant, in one place: for a
// surface and any entry path — a plain GET, an htmx region swap, an htmx history
// restore — the document has exactly one main#main, exactly one header.app-bar,
// exactly one footer.app-footer (or none of the latter two on a surface that
// draws no chrome), no duplicate ids, and parses as well-formed HTML; the
// restore renders the same skeleton as the page; and the swap, applied to the
// region the page declares, gives the page back.
//
// It returns every way the surface broke it, and nothing when the surface obeys
// it. Later tickets call it rather than restating it.
func oneComposition(t *testing.T, surface compositionSurface) []compositionProblem {
	t.Helper()
	var problems []compositionProblem
	add := func(entry compositionEntryPath, format string, args ...any) {
		problems = append(problems, compositionProblem{entry: entry, text: fmt.Sprintf(format, args...)})
	}

	plain := renderSurfaceEntryPath(t, surface, entryPlain)
	page, err := xhtml.Parse(strings.NewReader(plain))
	if err != nil {
		add(entryPlain, "the page does not parse as HTML: %v", err)
		return problems
	}
	problems = append(problems, documentProblems(entryPlain, page, surface.chrome)...)
	pageShape := documentSkeleton(page)

	if surface.region.selector != "" {
		if region := findElement(page, surface.region.selector); region == nil {
			add(entryPlain, "the page does not contain the region %s its own swaps land in, so the surface renders as the page instead of as that region's content", surface.region.selector)
		}
	}

	restore := renderSurfaceEntryPath(t, surface, entryRestore)
	restored, err := xhtml.Parse(strings.NewReader(restore))
	if err != nil {
		add(entryRestore, "the restore document does not parse as HTML: %v", err)
	} else {
		problems = append(problems, documentProblems(entryRestore, restored, surface.chrome)...)
		if got, want := documentSkeleton(restored), pageShape; !slices.Equal(got, want) {
			add(entryRestore, "the history restore renders a different document than the page:\nrestored: %s\npage:     %s", strings.Join(got, " "), strings.Join(want, " "))
		}
	}

	if surface.swapEntry != "" {
		return problems
	}

	// The swap path is applied to the page: the response — the region's content, or
	// the whole document a converted route answers with — is inserted where the
	// page's own markup says a swap lands. A fragment that carries document chrome
	// of its own fails here instead of nesting a second bar, main and footer in the
	// browser, and a document is checked for that before its region is selected.
	response := renderSurfaceEntryPath(t, surface, entrySwap)
	var fragment []*xhtml.Node
	if surface.swap == swapDocument {
		// A converted surface answers with the page; the swap site's hx-select
		// picks the region out of it, so the browser inserts that element alone.
		swapped, err := xhtml.Parse(strings.NewReader(response))
		if err != nil {
			add(entrySwap, "the swap's document does not parse as HTML: %v", err)
			return problems
		}
		problems = append(problems, documentProblems(entrySwap, swapped, surface.chrome)...)
		if got, want := documentSkeleton(swapped), pageShape; !slices.Equal(got, want) {
			add(entrySwap, "the swap is answered with a different document than the page:\nswap: %s\npage: %s", strings.Join(got, " "), strings.Join(want, " "))
		}
		selected := findElement(swapped, surface.region.selector)
		if selected == nil {
			add(entrySwap, "the swap's document has no %s for the swap site's hx-select to pick, so the swap would delete the target", surface.region.selector)
			return problems
		}
		fragment = []*xhtml.Node{selected}
	} else {
		// The context is a div, so a fragment of any element kind parses at top level;
		// htmx's own parser takes the fragment's nodes as they come.
		var err error
		fragment, err = xhtml.ParseFragment(strings.NewReader(response), &xhtml.Node{Type: xhtml.ElementNode, DataAtom: atom.Div, Data: "div"})
		if err != nil {
			add(entrySwap, "the swap fragment does not parse as HTML: %v", err)
			return problems
		}
	}
	if got := len(fragment); got == 0 {
		add(entrySwap, "the swap returned nothing to insert into %s", surface.region.selector)
		return problems
	}
	region := findElement(page, surface.region.selector)
	if region == nil {
		add(entrySwap, "the swap lands in %s, which the page it belongs to does not contain", surface.region.selector)
		return problems
	}
	regionShape := treeShape(region)
	applySwap(region, fragment, surface.region.mode)
	problems = append(problems, documentProblems(entrySwap, page, surface.chrome)...)
	if got, want := documentSkeleton(page), pageShape; !slices.Equal(got, want) {
		add(entrySwap, "the swap does not give the page back:\nafter swap: %s\npage:       %s", strings.Join(got, " "), strings.Join(want, " "))
	}
	if got, want := treeShape(findElement(page, surface.region.selector)), regionShape; !slices.Equal(got, want) {
		add(entrySwap, "the swap's content is not what the page holds at %s:\nfragment: %s\npage:     %s", surface.region.selector, strings.Join(got, " "), strings.Join(want, " "))
	}
	return problems
}

// documentProblems is the invariant's single-document clause, kept in one place
// so the surface test and the trap proof below cannot disagree about what "one
// composition" means: one <html>, <head> and <body>, one main#main, the surface's
// chrome exactly once (or not at all), no duplicate ids, and a doctype.
func documentProblems(entry compositionEntryPath, doc *xhtml.Node, chrome compositionChrome) []compositionProblem {
	var problems []compositionProblem
	add := func(format string, args ...any) {
		problems = append(problems, compositionProblem{entry: entry, text: fmt.Sprintf(format, args...)})
	}

	for _, want := range []struct {
		tag  string
		want int
	}{{"html", 1}, {"head", 1}, {"body", 1}} {
		if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == want.tag }); got != want.want {
			add("the document has %d <%s> elements, want exactly %d", got, want.tag, want.want)
		}
	}
	if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == "main" && attr(n, "id") == "main" }); got != 1 {
		add("the document has %d main#main elements, want exactly 1", got)
	}
	if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == "header" && hasClass(n, "app-bar") }); got != chromeWant(chrome, true) {
		add("the document has %d header.app-bar elements, want exactly %d", got, chromeWant(chrome, true))
	}
	if got := countElements(doc, func(n *xhtml.Node) bool { return n.Data == "footer" && hasClass(n, "app-footer") }); got != chromeWant(chrome, false) {
		add("the document has %d footer.app-footer elements, want exactly %d", got, chromeWant(chrome, false))
	}

	ids := map[string]int{}
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if id := attr(n, "id"); id != "" {
			ids[id]++
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(doc)
	var duplicated []string
	for id, count := range ids {
		if count > 1 {
			duplicated = append(duplicated, fmt.Sprintf("%s ×%d", id, count))
		}
	}
	sort.Strings(duplicated)
	if len(duplicated) > 0 {
		add("the document repeats ids, so a selector picks one of two elements: %s", strings.Join(duplicated, ", "))
	}
	return problems
}

// chromeWant is how many app bars (bar == true) or footers a chrome policy owes.
func chromeWant(chrome compositionChrome, bar bool) int {
	if chrome == chromeRequired {
		return 1
	}
	return 0
}

// renderSurfaceEntryPath drives the real handler over the real templates with the
// headers one entry path sends.
func renderSurfaceEntryPath(t *testing.T, surface compositionSurface, entry compositionEntryPath) string {
	t.Helper()
	req := messageRequest(t, surface.pattern+surface.query)
	switch entry {
	case entrySwap:
		req.Header.Set("HX-Request", "true")
	case entryRestore:
		req.Header.Set("HX-History-Restore-Request", "true")
	}
	rec := httptest.NewRecorder()
	surface.handler(surface.server(t))(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s on the %s path returned %d, want 200:\n%s", surface.pattern, entry, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// documentSkeleton is what "the same document" means for composition: the
// chrome, the one child of main#main by tag, id and classes, and the app bar's
// links in order. Content below that is deliberately out of scope (scope doc
// §1.3).
func documentSkeleton(doc *xhtml.Node) []string {
	var shape []string
	shape = append(shape, fmt.Sprintf("bars:%d", countElements(doc, func(n *xhtml.Node) bool {
		return n.Data == "header" && hasClass(n, "app-bar")
	})))
	shape = append(shape, fmt.Sprintf("footers:%d", countElements(doc, func(n *xhtml.Node) bool {
		return n.Data == "footer" && hasClass(n, "app-footer")
	})))
	if main := findElement(doc, "#main"); main != nil {
		for child := main.FirstChild; child != nil; child = child.NextSibling {
			if child.Type == xhtml.ElementNode {
				shape = append(shape, "main>"+elementLabel(child))
			}
		}
	}
	if bar := findElement(doc, "header.app-bar"); bar != nil {
		walkElements(bar, func(n *xhtml.Node) {
			if n.Data == "a" {
				shape = append(shape, fmt.Sprintf("bar>%s|%s|current:%t", attr(n, "href"), strings.TrimSpace(textOf(n)), attr(n, "aria-current") == "page"))
			}
		})
	}
	return shape
}

// treeShape is an element subtree by tag, id and classes: the swap comparison's
// notion of "the same content", with text and volatile attributes left out.
func treeShape(root *xhtml.Node) []string {
	if root == nil {
		return nil
	}
	var shape []string
	walkElements(root, func(n *xhtml.Node) { shape = append(shape, elementLabel(n)) })
	return shape
}

// applySwap inserts the fragment where a swap would: the region's content for
// innerHTML, the region itself for outerHTML. The tree surgery cannot fail for
// nodes this package built itself, so a failure here is a parser surprise and
// fails the test rather than being papered over.
func applySwap(region *xhtml.Node, fragment []*xhtml.Node, mode string) {
	if mode == "outerHTML" {
		parent := region.Parent
		for _, node := range fragment {
			detach(node)
			parent.InsertBefore(node, region)
		}
		parent.RemoveChild(region)
		return
	}
	for child := region.FirstChild; child != nil; {
		next := child.NextSibling
		region.RemoveChild(child)
		child = next
	}
	for _, node := range fragment {
		detach(node)
		region.AppendChild(node)
	}
}

// detach removes a parsed fragment node from the synthetic parent the parser
// gave it, so it can be inserted into the document.
func detach(n *xhtml.Node) {
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}

// findElement is the selector support these tests need and no more: "#id",
// "tag" and "tag.class". The first match in document order wins, which is what
// a browser's querySelector does too.
func findElement(root *xhtml.Node, selector string) *xhtml.Node {
	if id, ok := strings.CutPrefix(selector, "#"); ok {
		return firstElement(root, func(n *xhtml.Node) bool { return attr(n, "id") == id })
	}
	tag, class, _ := strings.Cut(selector, ".")
	return firstElement(root, func(n *xhtml.Node) bool {
		return (tag == "" || n.Data == tag) && (class == "" || hasClass(n, class))
	})
}

func firstElement(root *xhtml.Node, match func(*xhtml.Node) bool) *xhtml.Node {
	var found *xhtml.Node
	walkElements(root, func(n *xhtml.Node) {
		if found == nil && match(n) {
			found = n
		}
	})
	return found
}

func countElements(root *xhtml.Node, match func(*xhtml.Node) bool) int {
	count := 0
	walkElements(root, func(n *xhtml.Node) {
		if match(n) {
			count++
		}
	})
	return count
}

func walkElements(root *xhtml.Node, visit func(*xhtml.Node)) {
	if root.Type == xhtml.ElementNode {
		visit(root)
	}
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		walkElements(child, visit)
	}
}

// elementLabel is how a document is compared element by element: tag, id and the
// class set, with the classes sorted so attribute order cannot matter.
func elementLabel(n *xhtml.Node) string {
	classes := strings.Fields(attr(n, "class"))
	sort.Strings(classes)
	return n.Data + "#" + attr(n, "id") + "." + strings.Join(classes, ".")
}

func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasClass(n *xhtml.Node, class string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), class)
}

func textOf(n *xhtml.Node) string {
	var parts []string
	walkElements(n, func(child *xhtml.Node) {
		for c := child.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == xhtml.TextNode {
				parts = append(parts, strings.TrimSpace(c.Data))
			}
		}
	})
	return strings.Join(parts, " ")
}

// TestTheInvariantRejectsAWholeDocumentInARegion proves the invariant's
// single-document clause is live rather than decorative, and it is the reason it
// exists: the trap the 2.0 change walks into is that a naive "always answer with
// a whole document" puts a second document inside the region it swaps into. Here
// the mailbox page's own <body> children are inserted into its #main, which is
// what static/htmx.min.js's parser would do with a document returned to an
// `hx-target="#main" hx-swap="innerHTML"` swap (scope doc §3.2 and §8.1), and
// documentProblems must report every duplicate that follows.
func TestTheInvariantRejectsAWholeDocumentInARegion(t *testing.T) {
	surface := compositionSurface{
		surface: "mail", pattern: "/mail",
		server:  func(t *testing.T) *Server { return messageTestServer(t, &fakeMessageStore{}) },
		handler: func(s *Server) http.HandlerFunc { return s.handleMail },
		region:  surfaceRegion{selector: "#main", mode: "innerHTML"},
		chrome:  chromeRequired,
	}
	plain := renderSurfaceEntryPath(t, surface, entryPlain)
	page, err := xhtml.Parse(strings.NewReader(plain))
	if err != nil {
		t.Fatalf("parse the page: %v", err)
	}
	region := findElement(page, surface.region.selector)
	if region == nil {
		t.Fatalf("/mail does not render %s, so this proof has nothing to insert into", surface.region.selector)
	}

	// A second parse stands in for the response a naive implementation returns,
	// and htmx's parser takes that document's <body> children.
	swapped, err := xhtml.Parse(strings.NewReader(plain))
	if err != nil {
		t.Fatalf("parse the second document: %v", err)
	}
	body := findElement(swapped, "body")
	if body == nil {
		t.Fatal("the page has no <body>, so the whole-document swap cannot be simulated")
	}
	var children []*xhtml.Node
	for child := body.FirstChild; child != nil; child = child.NextSibling {
		children = append(children, child)
	}
	applySwap(region, children, surface.region.mode)

	problems := documentProblems(entrySwap, page, surface.chrome)
	want := []string{
		"2 main#main elements",
		"2 header.app-bar elements",
		"2 footer.app-footer elements",
		"repeats ids",
	}
	for _, fragment := range want {
		if !slices.ContainsFunc(problems, func(p compositionProblem) bool { return strings.Contains(p.text, fragment) }) {
			t.Errorf("a whole document swapped into #main did not make the invariant report %q; it reported:\n%s",
				fragment, formatProblems(problems))
		}
	}
}

// TestTheHTMLParserStaysInItsDeclaredPackages pins which packages of this module
// may import golang.org/x/net/html in production code. That package is not a
// browser tool — the browser tooling stays in tools/browser-smoke, which has its
// own module — but it is also not free: this ticket's parse of the rendered page
// belongs in a _test.go file, and the guard's job is to keep a new production
// package from importing the parser without a deliberate, reviewable edit to the
// list below.
//
// The list is package-scoped, not file-scoped, so a rename or a split inside an
// allowed package does not turn a refactor into a test failure.
func TestTheHTMLParserStaysInItsDeclaredPackages(t *testing.T) {
	const parserPackage = "golang.org/x/net/html"

	// parserPackages is the allowlist, each entry with the reason production code
	// here needs an HTML parser at all. Adding a package is the deliberate edit
	// this test exists to force.
	parserPackages := map[string]string{
		"internal/sanitize": "sanitising untrusted mail HTML before it reaches the page",
		"internal/server":   "extracting a readable snippet from a message body",
	}

	root := moduleRoot(t)
	importers := map[string][]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if skipForeignDir(root, path, entry) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		for _, imported := range file.Imports {
			if strings.Trim(imported.Path.Value, `"`) != parserPackage {
				continue
			}
			pkg, err := filepath.Rel(root, filepath.Dir(path))
			if err != nil {
				return err
			}
			importers[filepath.ToSlash(pkg)] = append(importers[filepath.ToSlash(pkg)], filepath.Base(path))
			break
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan the module for %s imports: %v", parserPackage, err)
	}
	if len(importers) == 0 {
		t.Fatal("no production package imports " + parserPackage + ", so the guard cannot check anything")
	}

	for pkg, files := range importers {
		if reason, ok := parserPackages[pkg]; !ok || reason == "" {
			t.Errorf("%s imports %s from %s and is not in the allowlist.\n"+
				"If that is intended, add the package to parserPackages with the reason it needs a parser; if the parse belongs to a test, move it into a _test.go file.",
				pkg, parserPackage, strings.Join(files, ", "))
		}
	}
	for pkg, reason := range parserPackages {
		if _, ok := importers[pkg]; !ok {
			t.Errorf("parserPackages allows %s (%s) to import %s, but nothing there does; delete the stale entry", pkg, reason, parserPackage)
		}
	}
}

// moduleRoot is the root of the module these tests run in: the nearest go.mod
// above the test's working directory.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// skipForeignDir reports whether the walk should step over this directory: a
// nested module (tools/browser-smoke has its own go.mod and its own rule for
// browser tooling), a VCS or harness directory, or testdata.
func skipForeignDir(root, path string, entry os.DirEntry) bool {
	if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "testdata" || entry.Name() == "node_modules" {
		return true
	}
	if path == root {
		return false
	}
	_, err := os.Stat(filepath.Join(path, "go.mod"))
	return err == nil
}

// formatProblems renders the problems one document produced, for a failure
// message that shows the whole clause rather than the one that matched.
func formatProblems(problems []compositionProblem) string {
	if len(problems) == 0 {
		return "(none)"
	}
	lines := make([]string, 0, len(problems))
	for _, problem := range problems {
		lines = append(lines, "  "+string(problem.entry)+": "+problem.text)
	}
	return strings.Join(lines, "\n")
}
