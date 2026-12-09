// Command composition-diag measures what the bundled htmx
// (static/htmx.min.js, this.version="4.0.2") actually does in a real browser
// when a swap response is a whole document.
//
// It serves one fixed page and answers each swap with either a whole document
// (the shape ticket 03 will make every route render) or a bare fragment (the
// shape routes render today), drives the page with real hit-tested input
// through chromedp in chrome-headless-shell, and prints two things per case:
// the request headers the fixture server actually received, and the DOM after
// the swap settles. Nothing here asserts anything about the webmail app: the
// app is not launched, no app route is fetched, and the root module never
// depends on this package. The output is the evidence behind
// .scratch/webmail-v2.0/issues/02-swap-mechanism.md.
//
// Run it from this module:
//
//	go run ./cmd/composition-diag
//
// It binds 127.0.0.1:8083 only, and each run is bounded by -budget.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"

	"git.assilvestrar.club/lourenco/squaresphere/tools/browser-smoke/probe"
)

const (
	// htmxPath is the bundle under measurement, read from the repo rather than
	// copied, so the probe measures exactly what ships.
	htmxPath = "/home/claude/webmail/static/htmx.min.js"
	// listenAddr is one of this repo's assigned probe ports (8083/8090/8091).
	listenAddr = "127.0.0.1:8083"
)

// probeCase is one swap contract under measurement.
type probeCase struct {
	name    string
	goAttrs string // attributes on #go, the button the probe clicks
	qAttrs  string // attributes on #q, the text field the probe types into
	drive   string // "click" (default), "type", "history", "retarget-twice"
	// dialog renders an open <dialog> in the page's body (as the app's keyboard
	// help and compose dialogs do), so a whole-document swap or a body morph can
	// be checked for what it does to a live dialog.
	dialog bool
}

// probeCases is the matrix. Each row varies one knob of the swap contract:
// whether hx-select is present, which selector it names, and the swap style.
var probeCases = []probeCase{
	{name: "fragment-control", goAttrs: `hx-get="/fragment?v=swap" hx-target="#region" hx-swap="innerHTML"`},
	{name: "innerhtml-noselect", goAttrs: `hx-get="/full?v=swap" hx-target="#region" hx-swap="innerHTML"`},
	{name: "default-swap-noselect", goAttrs: `hx-get="/full?v=swap" hx-target="#region"`},
	{name: "outerhtml-noselect", goAttrs: `hx-get="/full?v=swap" hx-target="#region" hx-swap="outerHTML"`},
	{name: "select-region-innerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="innerHTML"`},
	{name: "select-region-outerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="outerHTML"`},
	{name: "select-region-default-swap", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region"`},
	{name: "select-region-innerMorph", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="innerMorph"`},
	{name: "select-other-innerMorph", goAttrs: `hx-get="/full?v=swap" hx-select="#list" hx-target="#region" hx-swap="innerMorph"`},
	{name: "innerMorph-loose", goAttrs: `hx-get="/fragment?v=swap&shape=loose" hx-target="#region" hx-swap="innerMorph"`},
	{name: "innerMorph-noselect", goAttrs: `hx-get="/fragment?v=swap" hx-target="#region" hx-swap="innerMorph"`},
	{name: "select-region-outerMorph", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="outerMorph"`},
	{name: "select-region-outerSync", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="outerSync"`},
	{name: "select-main-innerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#main" hx-target="#main" hx-swap="innerHTML"`},
	{name: "select-main-outerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#main" hx-target="#main" hx-swap="outerHTML"`},
	{name: "select-list-innerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#list" hx-target="#list" hx-swap="innerHTML"`},
	{name: "select-list-outerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#list" hx-target="#list" hx-swap="outerHTML"`},
	{name: "body-outerSync", goAttrs: `hx-get="/full?v=swap" hx-target="body" hx-swap="outerSync"`},
	{name: "retarget-twice", goAttrs: `hx-get="/full?v=swap&retarget=%23list&reswap=innerHTML" hx-select="#region" hx-target="#region" hx-swap="innerHTML"`, drive: "retarget-twice"},
	{name: "retarget-noselect-twice", goAttrs: `hx-get="/full?v=swap&retarget=%23list&reswap=outerHTML" hx-target="#region" hx-swap="outerHTML"`, drive: "retarget-twice"},
	{name: "dialog-body-outerSync", goAttrs: `hx-get="/full?v=swap" hx-target="body" hx-swap="outerSync"`, dialog: true},
	{name: "dialog-select-region-outerhtml", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="outerHTML"`, dialog: true},
	{name: "body-outerSync-focus", qAttrs: `hx-get="/full?v=swap" hx-target="body" hx-swap="outerSync" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "class-target", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target=".region-target" hx-swap="outerHTML"`},
	{name: "select-missing", goAttrs: `hx-get="/full?v=swap&drop=region" hx-select="#region" hx-target="#region" hx-swap="outerHTML"`},
	{name: "caret-select-outerhtml", qAttrs: `hx-get="/full?v=swap" hx-select="#list" hx-target="#list" hx-swap="outerHTML" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "caret-select", qAttrs: `hx-get="/full?v=swap" hx-select="#list" hx-target="#list" hx-swap="innerHTML" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "caret-noselect", qAttrs: `hx-get="/full?v=swap" hx-target="#list" hx-swap="innerHTML" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "caret-select-main", qAttrs: `hx-get="/full?v=swap" hx-select="#main" hx-target="#main" hx-swap="innerHTML" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "caret-select-main-outerhtml", qAttrs: `hx-get="/full?v=swap" hx-select="#main" hx-target="#main" hx-swap="outerHTML" hx-trigger="keyup changed delay:120ms"`, drive: "type"},
	{name: "history-js-back", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="innerHTML" hx-push-url="/pushed"`, drive: "history-js"},
	{name: "history", goAttrs: `hx-get="/full?v=swap" hx-select="#region" hx-target="#region" hx-swap="innerHTML" hx-push-url="/pushed"`, drive: "history"},
}

// requestRecord is what the fixture server saw for one swap request: the htmx
// headers the contract depends on, plus the path that was asked for.
type requestRecord struct {
	Path     string
	Method   string
	Headers  map[string]string
	AtMillis int64
}

// fixture is the probe server. It renders one composition (the same skeleton as
// the page and as the whole-document response, because ticket 03 will render
// exactly that shape) and records every request it receives.
type fixture struct {
	htmxPath string

	mu      sync.Mutex
	reqs    []requestRecord
	started time.Time
}

func (f *fixture) record(r *http.Request) requestRecord {
	h := make(map[string]string, len(r.Header))
	for k, v := range r.Header {
		if len(k) > 3 && strings.EqualFold(k[:3], "hx-") {
			h[k] = strings.Join(v, ",")
		}
	}
	rec := requestRecord{Path: r.URL.RequestURI(), Method: r.Method, Headers: h, AtMillis: time.Since(f.started).Milliseconds()}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	f.mu.Unlock()
	return rec
}

func (f *fixture) reset() {
	f.mu.Lock()
	f.reqs = nil
	f.mu.Unlock()
}

func (f *fixture) recorded() []requestRecord {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reqs)
}

func (f *fixture) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/htmx.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		http.ServeFile(w, r, f.htmxPath)
	})
	// /full answers every swap with a complete document: the same skeleton as
	// the page, only the region content differs. retarget/reswap/push let a case
	// ask the server to answer with those response headers.
	mux.HandleFunc("/full", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		if v := r.URL.Query().Get("retarget"); v != "" {
			w.Header().Set("HX-Retarget", v)
		}
		if v := r.URL.Query().Get("reswap"); v != "" {
			w.Header().Set("HX-Reswap", v)
		}
		body := shell("swap", "", "", true)
		if r.URL.Query().Get("drop") == "region" {
			body = strings.Replace(body, regionFrag("swap"), "", 1)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	})
	// /fragment answers with a bare region, the shape routes render today.
	mux.HandleFunc("/fragment", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		// shape=loose answers with a fragment whose root is not the target, so a
		// morph style can be measured without the self-nesting trap.
		body := regionFrag("swap")
		if r.URL.Query().Get("shape") == "loose" {
			body = `<div id="loose-root"><p id="loose-inner">region-swap</p></div>`
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(body))
	})
	// /pushed is the URL the history case pushes, and what a restore refetches.
	// A whole document, like every route will render.
	mux.HandleFunc("/pushed", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(shell("pushed", "", "", false)))
	})
	// The root handler records too: a history restore refetches the document
	// URL, so if it reaches the network at all it arrives here.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.record(r)
		name := r.URL.Query().Get("case")
		var c *probeCase
		if i := slices.IndexFunc(probeCases, func(p probeCase) bool { return p.name == name }); i >= 0 {
			c = &probeCases[i]
		}
		if c == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(shell("old", c.goAttrs, c.qAttrs, c.dialog)))
	})
	return mux
}

// regionFrag is the bare region fragment the /fragment route answers with.
func regionFrag(v string) string {
	return fmt.Sprintf(`<section id="region" class="region-target"><h2 id="region-title">region</h2><p class="region-content">region-%s</p></section>`, v)
}

// shell renders the probe's one composition. variant changes only the content
// inside the regions; goAttrs/qAttrs carry the swap contract under test and are
// empty on the response document (it carries the same skeleton, as every route
// will).
//
// The head script records htmx's event names into sessionStorage as well as
// window, because a history restore may reload the document and a reload would
// otherwise erase the evidence. It is guarded so that a document inserted into
// the page cannot re-register listeners or reset the counters, which would
// corrupt the measurement it is meant to take.
func shell(variant, goAttrs, qAttrs string, dialog bool) string {
	return fmt.Sprintf(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>probe-%[1]s</title>
<script src="/htmx.js"></script>
<script>
if (!window.__probeInit) {
  window.__probeInit = true;
  window.__probe = {settles: 0};
  const push = (s) => {
    try {
      const a = JSON.parse(sessionStorage.getItem('probe-events') || '[]');
      a.push(s);
      sessionStorage.setItem('probe-events', JSON.stringify(a.slice(-40)));
    } catch (e) {}
  };
  for (const n of ['htmx:before:request','htmx:after:request','htmx:before:swap','htmx:after:swap',
                   'htmx:after:settle','htmx:error','htmx:before:history:restore','htmx:before:history:update',
                   'htmx:after:history:update','htmx:before:morph:node','htmx:before:morph:attr']) {
    document.addEventListener(n, (e) => {
      if (n === 'htmx:after:settle') window.__probe.settles++;
      let s = n;
      if (n === 'htmx:error') { try { s += ':' + (e.detail.error.message || e.detail.error); } catch (err) { s += ':?'; } }
      push(s);
    });
  }
  window.addEventListener('popstate', () => push('popstate'));
  if (window.navigation) {
    window.navigation.addEventListener('navigate', (e) => push('navigate:' + e.navigationType));
  }
}
</script>
</head>
<body>
<header class="app-bar" id="app-bar">app bar</header>
<main id="main">
<p id="main-lead">main lead</p>
<section id="region" class="region-target"><h2 id="region-title">region</h2><p class="region-content">region-%[1]s</p></section>
<section id="list"><ul id="message-list"><li class="msg">list-%[1]s</li></ul></section>
<section id="compose"><textarea id="compose-draft">draft-%[1]s</textarea></section>
<div id="controls"><button id="go" type="button" %[2]s>go</button><input id="q" name="q" autocomplete="off" %[3]s></div>
</main>
<footer class="app-footer" id="app-footer">app footer</footer>
<dialog id="keyboard-help"%[5]s><h2 id="keyboard-help-title">help</h2><button id="dialog-close" type="button">close</button></dialog>
</body>
</html>`, variant, goAttrs, qAttrs, "", openAttr(variant, dialog))
}

// openAttr renders the page's dialog open and the response document's dialog
// closed: a server cannot know a dialog is open, so a whole-document response
// always carries it closed. That difference is the measurement.
func openAttr(variant string, dialog bool) string {
	if dialog && variant == "old" {
		return " open"
	}
	return ""
}

// domState is the snapshot read out of the page after a swap settles.
type domState struct {
	Path            string   `json:"path"`
	Title           string   `json:"title"`
	Mains           int      `json:"mains"`
	Bars            int      `json:"bars"`
	Footers         int      `json:"footers"`
	Regions         int      `json:"regions"`
	NestedDocument  int      `json:"nestedDocument"`
	Duplicates      []string `json:"duplicates"`
	RegionText      string   `json:"regionText"`
	RegionHead      string   `json:"regionHead"`
	RegionIDs       []string `json:"regionIDs"`
	ListText        string   `json:"listText"`
	MainChildren    []string `json:"mainChildren"`
	BodyChildren    []string `json:"bodyChildren"`
	Dialog          int      `json:"dialog"`
	DialogOpen      int      `json:"dialogOpen"`
	Marked          []string `json:"marked"`
	Active          string   `json:"active"`
	QValue          string   `json:"qValue"`
	QSelectionStart int      `json:"qSelectionStart"`
	Events          []string `json:"events"`
	Settles         int      `json:"settles"`
}

// measureScript reads the settled DOM. Everything it returns is a fact about
// the page, not an inference about the bundle.
const measureScript = `(() => {
  const count = (sel) => document.querySelectorAll(sel).length;
  const ids = {};
  document.querySelectorAll('[id]').forEach((e) => { ids[e.id] = (ids[e.id] || 0) + 1; });
  const duplicates = Object.entries(ids).filter(([, n]) => n > 1).map(([k, n]) => k + '×' + n).sort();
  const text = (sel) => { const e = document.querySelector(sel); return e ? (e.textContent || '').trim().replace(/\s+/g, ' ') : '<missing>'; };
  const region = document.querySelector('#region');
  const ae = document.activeElement;
  const q = document.querySelector('#q');
  let events = [];
  try { events = JSON.parse(sessionStorage.getItem('probe-events') || '[]'); } catch (e) {}
  return {
    path: location.pathname + location.search,
    title: document.title,
    mains: count('main#main'),
    bars: count('header.app-bar'),
    footers: count('footer.app-footer'),
    regions: count('#region'),
    nestedDocument: document.querySelectorAll('#main > html, #main > body, #main > head, #region > html, #region > body, #region > head, main main').length,
    duplicates: duplicates,
    regionText: text('#region'),
    regionHead: region ? region.outerHTML.slice(0, 140).replace(/\s+/g, ' ') : '<missing>',
    regionIDs: region ? [...region.querySelectorAll('[id]')].map((e) => e.id) : [],
    listText: text('#list'),
    mainChildren: [...document.querySelectorAll('#main > *')].map((e) => e.tagName.toLowerCase() + (e.id ? '#' + e.id : '')),
    bodyChildren: [...document.body.children].map((e) => e.tagName.toLowerCase() + (e.id ? '#' + e.id : '')),
    dialog: count('dialog#keyboard-help'),
    dialogOpen: count('dialog#keyboard-help[open]'),
    marked: [...document.querySelectorAll('[data-probe-node]')].map((e) => e.id || e.tagName.toLowerCase()),
    active: ae ? (ae.id || ae.tagName.toLowerCase()) : '',
    qValue: q ? q.value : '',
    qSelectionStart: q && typeof q.selectionStart === 'number' ? q.selectionStart : -1,
    events: events.slice(-12),
    settles: (window.__probe && window.__probe.settles) || 0,
  };
})()`

// caseResult is one row of evidence: what the server saw, what the page became.
type caseResult struct {
	Case     probeCase
	Requests []requestRecord
	Before   domState
	After    domState
	Notes    []string
	Err      error
}

func main() {
	htmxFile := flag.String("htmx", htmxPath, "path to the bundled htmx under measurement")
	addr := flag.String("addr", listenAddr, "listen address (8083, 8090 or 8091 only)")
	only := flag.String("only", "", "comma-separated case names; empty runs all")
	budget := flag.Duration("budget", 120*time.Second, "wall-clock budget for the whole run")
	flag.Parse()

	if err := run(*htmxFile, *addr, *only, *budget); err != nil {
		fmt.Fprintln(os.Stderr, "composition-diag:", err)
		os.Exit(1)
	}
}

func run(htmxFile, addr, only string, budget time.Duration) error {
	cases := probeCases
	if only != "" {
		want := strings.Split(only, ",")
		var sel []probeCase
		for _, c := range cases {
			if slices.Contains(want, c.name) {
				sel = append(sel, c)
			}
		}
		if len(sel) == 0 {
			return fmt.Errorf("no case matched %q", only)
		}
		cases = sel
	}

	f := &fixture{htmxPath: htmxFile, started: time.Now()}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: f.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()
	base := "http://" + addr

	ctx, cancel := probe.Launch(1280, 900, budget)
	defer cancel()
	// A first blank navigation gives chromedp a live target to work with.
	if err := chromedp.Do(ctx, chromedp.Navigate("about:blank")); err != nil {
		return fmt.Errorf("launch browser: %w", err)
	}

	fmt.Printf("composition-diag: htmx=%s listen=%s cases=%d budget=%s\n\n", htmxFile, addr, len(cases), budget)
	results := make([]caseResult, 0, len(cases))
	for _, c := range cases {
		res, err := runCase(ctx, base, f, c)
		if err != nil {
			return fmt.Errorf("case %s: %w", c.name, err)
		}
		results = append(results, res)
		printCase(res)
	}
	printTable(results)
	if errs := runErrCount(results); errs > 0 {
		return fmt.Errorf("%d case(s) hit a driver or measurement error; see the per-case output", errs)
	}
	return nil
}

func runErrCount(results []caseResult) int {
	n := 0
	for _, r := range results {
		if r.Err != nil {
			n++
		}
	}
	return n
}

// runCase loads the fixture for one case, drives it with real input, and reads
// back both sides of the exchange.
func runCase(ctx context.Context, base string, f *fixture, c probeCase) (caseResult, error) {
	res := caseResult{Case: c}
	f.reset()
	if err := chromedp.Do(ctx, chromedp.Navigate(base+"/?case="+c.name)); err != nil {
		return res, fmt.Errorf("navigate: %w", err)
	}
	if err := waitFor(ctx, `window.htmx !== undefined`, 5*time.Second); err != nil {
		return res, fmt.Errorf("htmx did not initialise: %w", err)
	}
	// The event log lives in sessionStorage so it survives a history-restore
	// reload; clear what the previous case left and reset the settle counter.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(sessionStorage.clear(), window.__probe.settles = 0, true)`)); err != nil {
		return res, fmt.Errorf("reset event log: %w", err)
	}
	if err := readState(ctx, &res.Before); err != nil {
		return res, fmt.Errorf("read before: %w", err)
	}

	// Mark the nodes whose identity the swap must preserve: a morph reuses
	// matching nodes, an innerHTML insert destroys them, and the marker is what
	// tells the two apart in the settled DOM.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`[...document.querySelectorAll('#main, #q, #keyboard-help, #region, #list')].map((e) => (e.dataset.probeNode = '1', true)).length > 0`)); err != nil {
		return res, fmt.Errorf("mark nodes: %w", err)
	}

	drive := c.drive
	if drive == "" {
		drive = "click"
	}
	var driveErr error
	switch drive {
	case "click":
		driveErr = chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#go")), chromedp.Sleep(60*time.Millisecond))
		if err := waitSettle(ctx, 1); err != nil {
			res.Notes = append(res.Notes, "no settle observed: "+err.Error())
		}
	case "retarget-twice":
		for i := range 2 {
			if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#go")), chromedp.Sleep(60*time.Millisecond)); err != nil {
				return res, fmt.Errorf("click %d: %w", i+1, err)
			}
			if err := waitSettle(ctx, i+1); err != nil {
				res.Notes = append(res.Notes, fmt.Sprintf("click %d: no settle observed: %v", i+1, err))
			}
		}
	case "type":
		// Real keystrokes: chromedp focuses #q by clicking it, then sends key
		// events, so keyup (the trigger) fires as a user would produce it.
		driveErr = chromedp.Do(ctx,
			chromedp.Click(chromedp.CSS("#q")),
			chromedp.SendKeys(chromedp.CSS("#q"), "hel"),
			chromedp.Sleep(80*time.Millisecond),
		)
		if err := waitSettle(ctx, 1); err != nil {
			res.Notes = append(res.Notes, "no settle observed: "+err.Error())
		}
	case "history":
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#go")), chromedp.Sleep(60*time.Millisecond)); err != nil {
			return res, fmt.Errorf("click: %w", err)
		}
		if err := waitSettle(ctx, 1); err != nil {
			res.Notes = append(res.Notes, "swap: no settle observed: "+err.Error())
		}
		res.Notes = append(res.Notes, "after push: location="+mustLocation(ctx))
		// Real browser Back: Page.navigateToHistoryEntry over CDP, not an
		// in-page history.back() call.
		if err := chromedp.Do(ctx, chromedp.NavigateBack()); err != nil {
			return res, fmt.Errorf("navigate back: %w", err)
		}
		// A restore may fetch and then reload; give it room, then record what
		// the server saw and what the document became.
		_ = chromedp.Do(ctx, chromedp.Sleep(1500*time.Millisecond))
		res.Notes = append(res.Notes, "after back: location="+mustLocation(ctx))
	case "history-js":
		// The same Back the smoke probe's HISTORY check drives: history.back()
		// from page script rather than the CDP history entry call, so the two
		// can be compared.
		if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS("#go")), chromedp.Sleep(60*time.Millisecond)); err != nil {
			return res, fmt.Errorf("click: %w", err)
		}
		if err := waitSettle(ctx, 1); err != nil {
			res.Notes = append(res.Notes, "swap: no settle observed: "+err.Error())
		}
		res.Notes = append(res.Notes, "after push: location="+mustLocation(ctx))
		if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(history.back(), true)`)); err != nil {
			return res, fmt.Errorf("history.back: %w", err)
		}
		_ = chromedp.Do(ctx, chromedp.Sleep(1500*time.Millisecond))
		res.Notes = append(res.Notes, "after back: location="+mustLocation(ctx))
	default:
		return res, fmt.Errorf("unknown drive %q", drive)
	}
	if driveErr != nil {
		return res, fmt.Errorf("drive: %w", driveErr)
	}

	if err := readState(ctx, &res.After); err != nil {
		return res, fmt.Errorf("read after: %w", err)
	}
	res.Requests = f.recorded()
	return res, nil
}

func mustLocation(ctx context.Context) string {
	v, err := chromedp.Run(ctx, chromedp.Evaluate[string](`location.pathname + location.search`))
	if err != nil {
		return "error: " + err.Error()
	}
	return v
}

func waitFor(ctx context.Context, expr string, timeout time.Duration) error {
	pollCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	_, err := chromedp.Run(pollCtx, chromedp.Poll[bool](expr, chromedp.WithPollingTimeout(timeout)))
	return err
}

// waitSettle waits until at least n htmx:after:settle events have fired. A
// swap that errors never settles, so the caller records that as a finding.
func waitSettle(ctx context.Context, n int) error {
	expr := fmt.Sprintf(`(window.__probe && window.__probe.settles) >= %d`, n)
	return waitFor(ctx, expr, 6*time.Second)
}

func readState(ctx context.Context, dst *domState) error {
	st, err := chromedp.Run(ctx, chromedp.Evaluate[domState](measureScript))
	*dst = st
	return err
}

func printCase(res caseResult) {
	c := res.Case
	fmt.Printf("=== %s\n", c.name)
	for _, n := range res.Notes {
		fmt.Printf("    note: %s\n", n)
	}
	if len(res.Requests) == 0 {
		fmt.Printf("    server saw: NO REQUEST\n")
	}
	for i, r := range res.Requests {
		keys := make([]string, 0, len(r.Headers))
		for k := range r.Headers {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var parts []string
		for _, k := range keys {
			parts = append(parts, k+"="+r.Headers[k])
		}
		fmt.Printf("    server saw #%d: %s %s | %s\n", i+1, r.Method, r.Path, strings.Join(parts, " | "))
	}
	b, a := res.Before, res.After
	fmt.Printf("    before: region=%q list=%q draft-q=%q active=%q\n", b.RegionText, b.ListText, b.QValue, b.Active)
	fmt.Printf("    after : region=%q list=%q dup=%v nestedDocument=%d\n", a.RegionText, a.ListText, a.Duplicates, a.NestedDocument)
	fmt.Printf("    after : mains=%d bars=%d footers=%d regions=%d title=%q\n", a.Mains, a.Bars, a.Footers, a.Regions, a.Title)
	fmt.Printf("    after : mainChildren=%v bodyChildren=%v\n", a.MainChildren, a.BodyChildren)
	fmt.Printf("    after : dialog=%d dialogOpen=%d marked=%v\n", a.Dialog, a.DialogOpen, a.Marked)
	fmt.Printf("    after : active=%q qValue=%q caret=%d\n", a.Active, a.QValue, a.QSelectionStart)
	fmt.Printf("    after : events=%v settles=%d\n\n", a.Events, a.Settles)
}

// printTable is the matrix the issue doc cites: attribute combination against
// the DOM it left behind. requestType is what the server actually received.
func printTable(results []caseResult) {
	fmt.Println("--- matrix (case | request-type | post-settle DOM) ---")
	fmt.Printf("%-26s %-9s %-7s %-46s %s\n", "case", "req-type", "mains", "region-after", "dups/nested")
	for _, r := range results {
		reqType := "<none>"
		if len(r.Requests) > 0 {
			// The header of the LAST request is the one under measurement for
			// the retarget-twice case.
			last := r.Requests[len(r.Requests)-1]
			if v, ok := last.Headers["Hx-Request-Type"]; ok {
				reqType = v
			} else if v, ok := last.Headers["HX-Request-Type"]; ok {
				reqType = v
			} else {
				reqType = "<absent>"
			}
		}
		fmt.Printf("%-26s %-9s main=%d %-40s dup=%v nested=%d\n",
			r.Case.name, reqType, r.After.Mains, fmt.Sprintf("region=%.28q", r.After.RegionText), r.After.Duplicates, r.After.NestedDocument)
	}
	fmt.Println()
}
