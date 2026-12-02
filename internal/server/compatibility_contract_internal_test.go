package server

import (
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

// This file gives docs/compatibility.md teeth (v2.0 ticket 09). Until it existed
// nothing read the document: its frozen route table and its 2.0 one-document
// promise were prose a reader had to take on trust. Two assertions close that
// gap, and neither restates a rule that lives somewhere else:
//
//  1. Every route the document's tables freeze is registered on the router, read
//     through recordingRegistrar — the same seam the CSRF route table and the
//     surface inventory use, so nothing here reads routes.go's source.
//  2. The four selectors the document promises exist exactly once on a rendered
//     page, for a representative surface each, decided by documentProblems —
//     ticket 01's single definition of the invariant, called rather than copied.

// compatibilityDocPath is the document under guard, relative to the module root.
const compatibilityDocPath = "docs/compatibility.md"

// frozenRoute is one method and path the document freezes.
type frozenRoute struct {
	method string
	path   string
	line   int // the document's line the row is on, for a failure a reader can find
}

// routeMethods are the method words a frozen route row may begin with. A token
// outside this set is not read as a route, so prose about a `<form>` cannot be
// mistaken for one.
var routeMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}

// documentedRoutes parses the frozen route tables out of docs/compatibility.md.
//
// The parser is deliberately narrow, because a markdown parser nobody can
// maintain is a guard nobody updates. It understands exactly the shape these
// tables have, and fails loudly instead of guessing elsewhere:
//
//   - a route row is a markdown table row whose FIRST cell holds backticked
//     tokens and at least one of them begins with a method word. No other table
//     in the document (configuration, migrations, support envelope) has that
//     shape, so they are ignored without being listed;
//   - a backticked token is either "METHOD /path" (`GET /mail/message`), or, for
//     a row that abbreviates its siblings, a bare "/leaf" that inherits the
//     method and the directory of the token before it — `POST /filters/save`,
//     `/check` reads as `POST /filters/check`. A bare token with no token before
//     it is a parse failure, not a silent skip.
//
// The rule that follows for whoever edits the tables: keep the method and path
// in backticks inside the first cell, and spell a path out in full rather than
// inventing a new shorthand. Then nothing here has to change.
func documentedRoutes(t *testing.T, doc string) []frozenRoute {
	t.Helper()
	var (
		routes []frozenRoute
		last   frozenRoute
	)
	for i, line := range strings.Split(doc, "\n") {
		first, _, ok := strings.Cut(strings.TrimPrefix(line, "|"), "|")
		if !ok || !strings.HasPrefix(line, "|") {
			continue
		}
		for _, token := range backtickedTokens(first) {
			if method, route, found := strings.Cut(token, " "); found && slices.Contains(routeMethods, method) {
				last = frozenRoute{method: method, path: strings.TrimSpace(route), line: i + 1}
				routes = append(routes, last)
				continue
			}
			if !strings.HasPrefix(token, "/") {
				continue
			}
			if last.path == "" {
				t.Fatalf("%s line %d abbreviates %q with no route before it; spell the path out in full",
					compatibilityDocPath, i+1, token)
			}
			last = frozenRoute{method: last.method, path: path.Dir(last.path) + "/" + strings.TrimPrefix(token, "/"), line: i + 1}
			routes = append(routes, last)
		}
	}
	return routes
}

// backtickedTokens returns the contents of every `code span` in s.
func backtickedTokens(s string) []string {
	var tokens []string
	for {
		_, after, ok := strings.Cut(s, "`")
		if !ok {
			return tokens
		}
		token, rest, ok := strings.Cut(after, "`")
		if !ok {
			return tokens
		}
		tokens = append(tokens, token)
		s = rest
	}
}

// TestEveryFrozenRouteIsRegistered is the document's route table against the
// router. A row naming a route the router does not register fails — the document
// would otherwise promise something that 404s. The other direction is reported
// rather than failed: the tables freeze the routes we promise to keep, they were
// never an inventory of every route, so a registered route the document does not
// name is listed for a reader and left alone.
func TestEveryFrozenRouteIsRegistered(t *testing.T) {
	routes := documentedRoutes(t, readCompatibilityDoc(t))
	// A parser that quietly matched nothing would make this test vacuous.
	if len(routes) < 30 {
		t.Fatalf("%s parsed as %d frozen routes, which is too few to be the route tables; "+
			"the parser expects a method and path in backticks inside a table row's first cell", compatibilityDocPath, len(routes))
	}

	s := settingsTestServer(t, nil)
	rec := &recordingRegistrar{}
	s.registerRoutes(rec, os.DirFS("testdata"))
	registered := make(map[string]bool, len(rec.patterns))
	for _, pattern := range rec.patterns {
		method, route, ok := strings.Cut(pattern, " ")
		if !ok {
			t.Fatalf("the router registered %q, which carries no method; the mux patterns are method+path", pattern)
		}
		registered[method+" "+normalizeRoutePath(route)] = true
	}
	if len(registered) == 0 {
		t.Fatal("the router registered no patterns; the guard cannot check anything")
	}

	documented := make(map[string]bool, len(routes))
	for _, route := range routes {
		key := route.method + " " + normalizeRoutePath(route.path)
		documented[key] = true
		if !registered[key] {
			t.Errorf("%s line %d freezes %s %s, which the router does not register.\n"+
				"Either the row is stale and belongs out of the document, or the route was removed or renamed without the decision being recorded.",
				compatibilityDocPath, route.line, route.method, route.path)
		}
	}

	var undocumented []string
	for key := range registered {
		if !documented[key] {
			undocumented = append(undocumented, key)
		}
	}
	sort.Strings(undocumented)
	if len(undocumented) > 0 {
		t.Logf("registered and not frozen by %s (reported, not failed — the tables promise a floor, not an inventory): %s",
			compatibilityDocPath, strings.Join(undocumented, ", "))
	}
}

// normalizeRoutePath makes the two spellings of the root agree: the router
// registers `GET /{$}`, the document says `GET /`, and both mean the same route.
func normalizeRoutePath(route string) string {
	if route == "/{$}" {
		return "/"
	}
	return route
}

// contractDocumentSelectors are the four selectors docs/compatibility.md freezes
// in its one-document promise. The first three are selector strings the document
// names and documentProblems counts; the fourth is the duplicate-id clause, which
// the document states in words.
var contractDocumentSelectors = []string{"main#main", "header.app-bar", "footer.app-footer"}

// contractUniqueIDsClause is how the document states the duplicate-id half of the
// promise. It is one phrase, checked the same way, so the promise and the guard
// name the same rule.
const contractUniqueIDsClause = "no id appears twice"

// contractSample is one surface the guard reads the promise off: the route whose
// page is rendered, and the contract regions that page must hold.
type contractSample struct {
	pattern string
	holds   []string
}

// contractSamples is a representative surface per document skeleton rather than
// the whole inventory: the inventory is already checked by
// TestEverySurfaceRendersOneComposition, and this test's job is the document's
// promise, not a second full sweep. Every contract region appears at least once.
var contractSamples = []contractSample{
	{pattern: "/mail", holds: []string{"#mail-pane"}},
	{pattern: "/mail/messages", holds: []string{"#message-list"}},
	{pattern: "/mail/message", holds: []string{"#mail-pane"}},
	{pattern: "/mail/search", holds: []string{"#mail-pane"}},
	{pattern: "/compose", holds: []string{"#mail-pane"}},
	{pattern: "/contacts/list", holds: []string{"#contacts-list"}},
	{pattern: "/calendar"},
	{pattern: "/settings"},
	{pattern: "/filters"},
	// The one stated exemption: no bar and no footer, still one main#main.
	{pattern: "/login"},
}

// TestTheContractSelectorsAreRenderedExactlyOnce reads the promise in
// docs/compatibility.md back off a rendered page. The document must name each
// selector, and the page must hold each exactly once — counted by
// documentProblems, ticket 01's one definition of the invariant, so this cannot
// drift from the test the structure is held to.
func TestTheContractSelectorsAreRenderedExactlyOnce(t *testing.T) {
	doc := readCompatibilityDoc(t)
	named := slices.Clone(contractDocumentSelectors)
	for _, sample := range contractSamples {
		named = append(named, sample.holds...)
	}
	slices.Sort(named)
	for _, selector := range slices.Compact(named) {
		if !strings.Contains(doc, selector) {
			t.Errorf("%s no longer names %s, which the one-document promise is stated in.\n"+
				"If that selector is no longer contract, say so in the document and delete it here; if it still is, put it back.",
				compatibilityDocPath, selector)
		}
	}
	if !strings.Contains(doc, contractUniqueIDsClause) {
		t.Errorf("%s no longer states %q, which is half of the one-document promise", compatibilityDocPath, contractUniqueIDsClause)
	}

	surfaces := compositionSurfaces(t)
	byPattern := make(map[string]compositionSurface, len(surfaces))
	for _, surface := range surfaces {
		byPattern[surface.pattern] = surface
	}
	for _, sample := range contractSamples {
		surface, ok := byPattern[sample.pattern]
		if !ok {
			t.Fatalf("compositionSurfaces has no row for %s, so the document's promise cannot be read off it", sample.pattern)
		}
		page := renderSurfaceEntryPath(t, surface, entryPlain)
		document, err := xhtml.Parse(strings.NewReader(page))
		if err != nil {
			t.Errorf("%s does not render parseable HTML: %v", sample.pattern, err)
			continue
		}
		for _, problem := range documentProblems(entryPlain, document, surface.chrome) {
			t.Errorf("%s breaks the one-document promise %s makes: %s", sample.pattern, compatibilityDocPath, problem.text)
		}
		for _, selector := range sample.holds {
			if findElement(document, selector) == nil {
				t.Errorf("%s does not render %s, the region the document names as contract", sample.pattern, selector)
			}
		}
	}
}

// readCompatibilityDoc reads the document under guard from the module root, so
// the test finds it whatever directory `go test` runs in.
func readCompatibilityDoc(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(path.Join(moduleRoot(t), compatibilityDocPath))
	if err != nil {
		t.Fatalf("read %s: %v", compatibilityDocPath, err)
	}
	return string(data)
}
