package server_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The swap rule this census guards:
//
//	A swap updates the smallest region that remains correct. A request that is
//	answered with a whole page is carved down to the region it replaces, by
//	hx-select naming that region in the page; a request answered with a fragment
//	is swapped as it comes, and a fragment never names a region with hx-select.
//	Navigation between pages is a plain link or a whole-page swap — never a
//	fragment pretending to be a page.
//
// The history rule the push column guards (found three times in the wild before
// it was written down: the calendar toolbar, the mail pane's message-open swap,
// and the calendar event links):
//
//	A GET swap that replaces a page-level surface — the content a URL names —
//	must push a history entry, so the address bar names the page the user is
//	looking at and Back lands on it instead of popping past it. A swap that
//	replaces a sub-region inside the current page must not push: the bar already
//	names the page. POSTs are outside the static rule — their responses name the
//	resulting page with the HX-Push-Url header, which only a handler test can
//	pin (see the calendar save/delete tests).
//
// The census is the guard that keeps both: every htmx site in the templates is
// listed with the target it names, the swap it asks for, whether the route
// behind it answers a fragment or a page, and what it pushes. A new site, a
// retargeted site, a route that changes its answer shape, or a page swap that
// loses its push fails here until it is declared.

// censusSite is one htmx swap site as the templates spell it.
type censusSite struct {
	template string
	method   string
	target   string
	swap     string
	selectOn string
	push     string
}

// line is the site as the census file spells it, one site per line.
func (s censusSite) line(answer string) string {
	fields := []string{s.template, s.method, "target=" + dash(s.target), "swap=" + dash(s.swap), "select=" + dash(s.selectOn), "push=" + dash(s.push)}
	if answer != "" {
		fields = append(fields, "answer="+answer)
	}
	return strings.Join(fields, " ")
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// The two census tests read the same three inputs: every template's swap sites,
// the URL each site requests, and the set of handlers that answer a page. Reading
// them is the most expensive thing in this package — the source scan regexes 16k
// lines of handlers, and under -race a regexp is instrumented per byte — so the
// census is built once per test process and both tests read the same result.
var (
	censusOnce sync.Once
	censusSeen censusInputs
	censusErr  error

	pagesOnce sync.Once
	pagesSeen map[string]string
	pagesErr  error
)

// censusInputs is one reading of the templates: the sites in file order and, per
// site, the URL it requests. Callers must not modify the slices.
type censusInputs struct {
	sites []censusSite
	urls  []string
}

// pageAnswerRoutes derives, from the handlers themselves, the routes that answer
// an htmx request with a whole page rather than a fragment: the handler renders
// through RenderPage (or a funnel that does), so what the swap site receives is
// the document a reader loads. A route absent from the set answers a fragment.
//
// It is read from the source rather than listed by hand so a route that converts
// (or unconverts) changes the census by itself: a converted route whose swap site
// carries no hx-select then fails the rule below instead of nesting a second bar
// in the page it lands in.
func pageAnswerRoutes(t *testing.T) map[string]string {
	t.Helper()
	pagesOnce.Do(func() { pagesSeen, pagesErr = buildPageAnswerRoutes() })
	if pagesErr != nil {
		t.Fatalf("%v", pagesErr)
	}
	return pagesSeen
}

func buildPageAnswerRoutes() (map[string]string, error) {
	sources, err := filepath.Glob("*.go")
	if err != nil {
		return nil, fmt.Errorf("glob handlers: %w", err)
	}
	var src strings.Builder
	for _, path := range sources {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		src.Write(body)
		src.WriteString("\n")
	}
	text := src.String()

	// handlerBodies: each handler's text, from its definition to the next one.
	handlerBodies := map[string]string{}
	defs := regexp.MustCompile(`(?m)^func \(s \*Server\) (handle\w+)\(`).FindAllStringSubmatchIndex(text, -1)
	for i, def := range defs {
		end := len(text)
		if i+1 < len(defs) {
			end = defs[i+1][0]
		}
		handlerBodies[text[def[2]:def[3]]] = text[def[0]:end]
	}

	// pageFunnels render the one document on every entry path, htmx included.
	pageFunnels := []string{"RenderPage(", "RenderStatusPage(", "renderCompose(", "renderComposePane(", "renderComposeDraft(", "renderComposeDraftError("}
	route := regexp.MustCompile(`reg\.Handle\("(?:GET|POST) ([^"]+)", s\.requireAuth\(http\.HandlerFunc\(s\.(handle\w+)\)`)
	pages := map[string]string{}
	for _, m := range route.FindAllStringSubmatch(text, -1) {
		path, handler := m[1], m[2]
		body, ok := handlerBodies[handler]
		if !ok {
			return nil, fmt.Errorf("route %s names handler %s, which has no definition to read", path, handler)
		}
		if slices.ContainsFunc(pageFunnels, func(funnel string) bool { return strings.Contains(body, funnel) }) {
			pages[path] = handler
		}
	}
	return pages, nil
}

var (
	// censusTag finds one tag that makes a request: htmx's own attributes, plus
	// the :inherited spelling the filters builder relies on.
	censusTag    = regexp.MustCompile(`(?s)<[a-zA-Z][^>]*hx-(?:get|post)[^>]*>`)
	censusMethod = regexp.MustCompile(`hx-(get|post)="([^"]*)"`)
	censusAttr   = regexp.MustCompile(`hx-(target|swap|select|push-url)(?::inherited)?="([^"]*)"`)
)

// censusInputsFor builds the template census once and hands it to each caller.
func censusInputsFor(t *testing.T) censusInputs {
	t.Helper()
	censusOnce.Do(func() { censusSeen, censusErr = buildCensus() })
	if censusErr != nil {
		t.Fatalf("%v", censusErr)
	}
	return censusSeen
}

func buildCensus() (censusInputs, error) {
	matches, err := filepath.Glob("../../templates/partials/*.html")
	if err != nil {
		return censusInputs{}, fmt.Errorf("glob templates: %w", err)
	}
	base, err := os.ReadFile("../../templates/base.html")
	if err != nil {
		return censusInputs{}, fmt.Errorf("read base template: %w", err)
	}

	var out censusInputs
	collect := func(name, src string) {
		for _, tag := range censusTag.FindAllString(src, -1) {
			m := censusMethod.FindStringSubmatch(tag)
			if m == nil {
				continue
			}
			out.urls = append(out.urls, m[2])
			site := censusSite{template: name, method: strings.ToUpper(m[1])}
			for _, attr := range censusAttr.FindAllStringSubmatch(tag, -1) {
				switch attr[1] {
				case "target":
					site.target = attr[2]
				case "swap":
					site.swap = attr[2]
				case "select":
					site.selectOn = attr[2]
				case "push-url":
					site.push = attr[2]
				}
			}
			out.sites = append(out.sites, site)
		}
	}
	collect("base.html", string(base))
	for _, path := range matches {
		src, err := os.ReadFile(path)
		if err != nil {
			return censusInputs{}, fmt.Errorf("read %s: %w", path, err)
		}
		collect(filepath.Base(path), string(src))
	}
	return out, nil
}

// censusSites returns the swap sites in file order. The slice is shared between
// tests and must not be modified.
func censusSites(t *testing.T) []censusSite {
	t.Helper()
	return censusInputsFor(t).sites
}

// siteAnswer reports whether the route this site requests answers a page: the
// route of a literal URL is looked up, and a templated URL leaves the shape
// unstated here (the census still lists the site, and its target is checked
// against the fragment rule alone).
func siteAnswer(pages map[string]string, url string) (string, bool) {
	if !strings.HasPrefix(url, "/") {
		return "", false
	}
	path, _, _ := strings.Cut(url, "?")
	path, _, _ = strings.Cut(path, "#")
	if handler, ok := pages[path]; ok {
		return "page: " + handler, true
	}
	return "fragment", true
}

// censusURLs returns, per site in censusSites order, the URL it requests. The
// slice is shared between tests and must not be modified.
func censusURLs(t *testing.T) []string {
	t.Helper()
	return censusInputsFor(t).urls
}

// TestTheSwapSitesAreCensused locks the census: a site added, retargeted or
// re-spelled fails, and the rule below then has to be satisfied by it.
func TestTheSwapSitesAreCensused(t *testing.T) {
	sites := censusSites(t)
	urls := censusURLs(t)
	if len(sites) != len(urls) {
		t.Fatalf("census found %d sites but %d URLs", len(sites), len(urls))
	}
	lines := make([]string, 0, len(sites))
	for i, site := range sites {
		answer, _ := siteAnswer(pageAnswerRoutes(t), urls[i])
		lines = append(lines, site.line(answer))
	}
	got := strings.Join(lines, "\n") + "\n"

	const golden = "testdata/swap-census.txt"
	if os.Getenv("UPDATE_SWAP_CENSUS") != "" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatalf("create testdata: %v", err)
		}
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatalf("write census: %v", err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("read census %s (regenerate with UPDATE_SWAP_CENSUS=1): %v", golden, err)
	}
	if string(want) == got {
		return
	}
	wantLines := strings.Split(strings.TrimRight(string(want), "\n"), "\n")
	gotLines := strings.Split(strings.TrimRight(got, "\n"), "\n")
	for _, line := range gotLines {
		if !slices.Contains(wantLines, line) {
			t.Errorf("swap site not in the census: %s", line)
		}
	}
	for _, line := range wantLines {
		if !slices.Contains(gotLines, line) {
			t.Errorf("census lists a swap site the templates no longer have: %s", line)
		}
	}
	t.Log("the census changed; state each new site's target and answer shape in testdata/swap-census.txt")
}

// TestEverySwapObeysTheSwapRule applies the rule to every site whose answer
// shape is knowable from the templates: a whole-page answer is carved to the
// region it replaces with hx-select, and a fragment is not carved at all.
func TestEverySwapObeysTheSwapRule(t *testing.T) {
	sites := censusSites(t)
	urls := censusURLs(t)
	if len(sites) != len(urls) {
		t.Fatalf("census found %d sites but %d URLs", len(sites), len(urls))
	}
	for i, site := range sites {
		answer, known := siteAnswer(pageAnswerRoutes(t), urls[i])
		if !known {
			continue
		}
		switch {
		case strings.HasPrefix(answer, "page:"):
			if site.selectOn == "" {
				t.Errorf("%s %s %s swaps %s into %q with no hx-select: a whole page inserted into a region nests a second bar and main in the page it lands in", site.template, site.method, urls[i], answer, dash(site.target))
			}
		default:
			if site.selectOn != "" {
				t.Errorf("%s %s %s is answered with a fragment but names hx-select=%q: a fragment has no region to carve", site.template, site.method, urls[i], site.selectOn)
			}
		}
	}
}

// pageSurfaceTargets names the swap targets that replace a page-level surface:
// the content a URL names. Anything else (#message-list, #compose-draft,
// #compose-status, a dialog, a row) is a region inside the page the bar already
// names, and must not push.
var pageSurfaceTargets = map[string]bool{
	"#main":              true,
	"#calendar":          true,
	"#contacts":          true,
	"#mail-pane":         true,
	"closest .mail-pane": true,
	"closest .settings":  true,
	"closest .contacts":  true,
}

// pushExceptions declares the page-surface GET swaps that legitimately push
// nothing, each with the reason a reviewer needs. Empty today: every page
// surface in the templates pushes, and the list exists so the next same-page
// re-render has a place to be declared instead of a reason to weaken the rule.
var pushExceptions = map[string]string{}

// TestEveryPageSurfaceSwapPushesItsPage applies the history rule: a GET swap
// whose target replaces a page-level surface carries hx-push-url, so the
// address bar names the page the swap rendered. Without the push, Back pops
// past the page the user is looking at — the bug class found three times in
// the wild before this rule was written down.
func TestEveryPageSurfaceSwapPushesItsPage(t *testing.T) {
	sites := censusSites(t)
	urls := censusURLs(t)
	for i, site := range sites {
		if site.method != http.MethodGet || !pageSurfaceTargets[site.target] {
			continue
		}
		if site.push != "" {
			continue
		}
		key := site.template + " " + urls[i]
		if reason, ok := pushExceptions[key]; ok {
			t.Logf("declared: %s pushes nothing: %s", key, reason)
			continue
		}
		t.Errorf("%s GET %s swaps a page surface (%s) with no hx-push-url: the address bar keeps naming the page the user came from, so Back pops past this page; push it or declare the exception", site.template, urls[i], site.target)
	}
}

// TestPageRootsMarkFocusAfterSwap guards the focus discipline on the surfaces
// whose swap replaces the control that opened it: their root carries
// data-focus-after-swap, so static/ui.js moves focus to its heading instead of
// dropping it to body. A fragment root that swaps itself whole and omits the
// marker is the bug this catches.
func TestPageRootsMarkFocusAfterSwap(t *testing.T) {
	for _, root := range []struct{ template, opening string }{
		{"settings.html", `<section class="settings page"`},
		{"calendar.html", `<section class="calendar" id="calendar"`},
		{"contacts.html", `<section class="contacts page" id="contacts"`},
		{"message.html", `<article class="message-view"`},
	} {
		src, err := os.ReadFile(filepath.Join("../../templates/partials", root.template))
		if err != nil {
			t.Fatalf("read %s: %v", root.template, err)
		}
		idx := strings.Index(string(src), root.opening)
		if idx < 0 {
			t.Errorf("%s: no root opening %q", root.template, root.opening)
			continue
		}
		tag := string(src)[idx:]
		tag, _, _ = strings.Cut(tag, ">")
		if !strings.Contains(tag, "data-focus-after-swap") {
			t.Errorf("%s: %s carries no data-focus-after-swap, so a swap that replaces the control that opened it drops focus to body", root.template, root.opening)
		}
	}
}
