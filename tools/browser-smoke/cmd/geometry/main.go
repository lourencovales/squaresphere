// Command geometry guards the app's rendered geometry: it measures chrome
// heights, row pitches, lane widths, alignment edges and horizontal overflow in
// a real Blink engine, compares them with a committed baseline, and exits
// non-zero when any number moves past its tolerance.
//
// It is the answer to "every rendered number in this phase was checked by hand":
// a stylesheet edit that moves the phone chrome or a panel edge now fails a
// command instead of being found by someone squinting at a PNG. Like its
// siblings smoke, diag and shots it is an agent-run, on-demand tool in the
// nested browser module — deliberately not in go test or CI, whose runners have
// no Chrome.
//
// Usage:
//
//	go build -o /tmp/geometry ./cmd/geometry && /tmp/geometry -check   # the guard
//	/tmp/geometry -update                                             # regenerate
//
// Both modes address the app at WEBMAIL_SMOKE_BASE (default
// http://127.0.0.1:8080) and log in with the test credentials from
// /home/claude/webmail-dev/dev.env.
//
// -update is a deliberate act, reviewed in the diff: it rewrites the baseline.
// Regenerating is never how a failure is silenced — a number that moved is
// either a regression to fix or a change to accept on purpose, with the new
// baseline carrying the provenance that says when and against what it was
// captured.
//
// Measured at 390×844, 768×900 and 1440×900, in both colour schemes, on the five
// whole-page routes below.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/webmail/tools/browser-smoke/probe"
	"github.com/chromedp/chromedp"
)

const (
	appBase         = "http://127.0.0.1:8080"
	appBaseEnv      = "WEBMAIL_SMOKE_BASE"
	defaultBaseline = "geometry-baseline.json"

	// overallBudget caps the whole run: a capture that hangs must cost one
	// bounded command, not an afternoon.
	overallBudget = 900 * time.Second
	// browserBudget is one browser's life, covering login and at most two
	// routes.
	browserBudget = 120 * time.Second
	// stepBudget bounds a single navigation or settle step inside chromedp, so
	// a page that never settles names itself instead of running out the
	// browser's budget.
	stepBudget = 25 * time.Second
	// settle is what a rendered page gets after its ready selector matches:
	// fonts and the sticky footer land well inside it, and it is not a wait for
	// anything that could hang.
	settle = 400 * time.Millisecond
)

// Tolerances, in CSS pixels. Edges and pitches get 2px because subpixel layout
// (font metrics, baseline centring, fractional rems) puts a few tenths between
// runs of the same stylesheet, and 2px is still finer than any deliberate
// spacing change on the ladder — the smallest rung above zero is 4px. Overflow
// gets exactly zero: the grammar forbids a page that scrolls horizontally, so
// the only correct value is none at all, not "none within 2px".
const (
	tolEdge     = 2.0
	tolPitch    = 2.0
	tolOverflow = 0.0
)

// stackedWidth is the one breakpoint the stylesheet has: `max-width: 48rem`, so
// a viewport wider than 768px gets the wide (fixed-pitch) grid.
const stackedWidth = 768

type viewport struct{ w, h int }

func (v viewport) String() string { return fmt.Sprintf("%dx%d", v.w, v.h) }

// The three widths the phone, tablet and desktop grammars are declared at.
var viewports = []viewport{{390, 844}, {768, 900}, {1440, 900}}

var themes = []string{"light", "dark"}

// sample is one measured number with the provenance of the page it came from.
// It is both the baseline entry and the shape the check compares.
type sample struct {
	Metric    string  `json:"metric"`
	Page      string  `json:"page"`
	Viewport  string  `json:"viewport"`
	Theme     string  `json:"theme"`
	Value     float64 `json:"value"`
	Tolerance float64 `json:"tolerance"`
	Unit      string  `json:"unit"`
	Note      string  `json:"note,omitempty"`
}

// key identifies a metric's place on a page: the same number on another page,
// viewport or scheme is a different baseline entry.
func (s sample) key() string {
	return strings.Join([]string{s.Metric, s.Page, s.Viewport, s.Theme}, " ")
}

// provenance is what makes a baseline a measurement instead of an opinion.
type provenance struct {
	Captured string `json:"captured"`
	Chrome   string `json:"chrome"`
	Base     string `json:"base"`
	Fixture  string `json:"fixture"`
	Commit   string `json:"commit"`
	Command  string `json:"command"`
}

type baseline struct {
	Provenance provenance `json:"provenance"`
	Metrics    []sample   `json:"metrics"`
}

// found is one number a route's probe extracted, before it is bound to a page,
// viewport and scheme.
type found struct {
	name  string
	value float64
	tol   float64
	note  string
}

// route is one whole page the harness measures. ready is the selector that must
// be visible before anything is read; probe turns the page's boxes into metrics.
type route struct {
	path  string
	ready string
	probe func(vp viewport, r raw) ([]found, error)
}

// groups partition the routes into browser invocations of at most three pages
// each (the sign-in page included): three pages per launch is the ceiling, and
// the destructive flows shots visits (compose-sent, the delete confirmations)
// are never measured here.
var groups = [][]route{
	{
		{path: "/mail", ready: ".message-row", probe: mailMetrics},
		{path: "/calendar", ready: ".calendar-grid", probe: calendarMetrics},
	},
	{
		{path: "/contacts", ready: ".contacts", probe: pageMetrics},
		{path: "/settings", ready: ".settings", probe: pageMetrics},
	},
	{
		{path: "/compose", ready: "#compose-to", probe: composeMetrics},
	},
}

func main() {
	baseFlag := flag.String("base", "", "app base URL (default WEBMAIL_SMOKE_BASE or "+appBase+")")
	baselineFlag := flag.String("baseline", defaultBaseline, "baseline file to read (-check) or write (-update)")
	checkFlag := flag.Bool("check", false, "measure, compare with the baseline, and exit non-zero on drift")
	updateFlag := flag.Bool("update", false, "regenerate the baseline from a live capture (a deliberate, reviewable act)")
	flag.Parse()

	switch {
	case *checkFlag && *updateFlag:
		fail(2, "-check and -update are alternatives, not a combination")
	case !*checkFlag && !*updateFlag:
		fail(2, "one of -check or -update is required")
	case *updateFlag:
		fmt.Println("geometry: -update rewrites the baseline; the drift it absorbs must be reviewed in the diff")
	}

	base := *baseFlag
	if base == "" {
		base = os.Getenv(appBaseEnv)
	}
	if base == "" {
		base = appBase
	}
	base = strings.TrimRight(base, "/")

	user, pass, err := probe.Credentials()
	if err != nil {
		fail(2, "cannot load dev credentials: "+err.Error())
	}

	watchdog := time.AfterFunc(overallBudget, func() {
		fmt.Fprintf(os.Stderr, "geometry: watchdog: run exceeded %s\n", overallBudget)
		os.Exit(4)
	})
	defer watchdog.Stop()

	got, err := capture(base, user, pass)
	if err != nil {
		fail(2, "measurement failed: "+err.Error())
	}

	if *updateFlag {
		bl := baseline{
			Provenance: provenanceOf(base),
			Metrics:    got,
		}
		if err := writeBaseline(*baselineFlag, bl); err != nil {
			fail(2, err.Error())
		}
		fmt.Printf("geometry: wrote %d metrics to %s\n", len(bl.Metrics), *baselineFlag)
		return
	}

	want, err := readBaseline(*baselineFlag)
	if err != nil {
		fail(2, err.Error())
	}
	os.Exit(compare(os.Stdout, want, got))
}

// capture measures every route at every viewport in both schemes.
func capture(base, user, pass string) ([]sample, error) {
	var out []sample
	for _, group := range groups {
		for _, vp := range viewports {
			for _, theme := range themes {
				samples, err := captureGroup(base, user, pass, vp, theme, group)
				if err != nil {
					return nil, fmt.Errorf("%s %s: %w", group[0].path, vp, err)
				}
				out = append(out, samples...)
			}
		}
	}
	slices.SortFunc(out, func(a, b sample) int { return cmp.Compare(a.key(), b.key()) })
	return out, nil
}

// captureGroup measures one group of routes in one browser, at one viewport and
// one colour scheme. Signing in counts as one of the group's pages.
func captureGroup(base, user, pass string, vp viewport, theme string, group []route) ([]sample, error) {
	ctx, cancel := probe.Launch(vp.w, vp.h, browserBudget)
	defer cancel()

	// The first action allocates the browser; the context carries the timeout
	// itself, so it is run without a derived deadline (chromedp: a timeout on
	// the allocating call stops the whole browser).
	if err := chromedp.Do(ctx, probe.SetColorScheme(theme),
		chromedp.Navigate(base+"/login"),
		chromedp.WaitVisible(chromedp.CSS("#login input[name=username]")),
	); err != nil {
		return nil, fmt.Errorf("sign-in page: %w", err)
	}
	if err := step(ctx, "sign in",
		chromedp.SendKeys(chromedp.CSS("#login input[name=username]"), user),
		chromedp.SendKeys(chromedp.CSS("#login input[name=password]"), pass),
		chromedp.Click(chromedp.CSS("#login button[type=submit]")),
		chromedp.WaitVisible(chromedp.CSS("#folder-list, .folder-list")),
	); err != nil {
		return nil, err
	}

	var out []sample
	for _, rt := range group {
		if err := step(ctx, "load "+rt.path,
			chromedp.Navigate(base+rt.path),
			chromedp.WaitVisible(chromedp.CSS(rt.ready)),
			chromedp.Sleep(settle),
		); err != nil {
			return nil, err
		}
		raw, err := chromedp.Run(ctx, chromedp.Evaluate[raw](metricsJS))
		if err != nil {
			return nil, fmt.Errorf("measure %s: %w", rt.path, err)
		}
		found, err := rt.probe(vp, raw)
		if err != nil {
			return nil, fmt.Errorf("%s at %s %s: %w", rt.path, vp, theme, err)
		}
		for _, f := range found {
			out = append(out, sample{
				Metric:    f.name,
				Page:      rt.path,
				Viewport:  vp.String(),
				Theme:     theme,
				Value:     round(f.value),
				Tolerance: f.tol,
				Unit:      "px",
				Note:      f.note,
			})
		}
	}
	return out, nil
}

// step runs one navigation or settle sequence under its own deadline, so a page
// that never settles is reported by name rather than as a browser-wide timeout.
func step(ctx context.Context, what string, actions ...chromedp.Action[chromedp.Void]) error {
	sctx, cancel := context.WithTimeout(ctx, stepBudget)
	defer cancel()
	if err := chromedp.Do(sctx, actions...); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// box is a bounding rect in document coordinates.
type box struct {
	Top    float64 `json:"top"`
	Left   float64 `json:"left"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// raw is everything one page reports in a single evaluation. The boxes a route
// does not use stay empty.
type raw struct {
	ScrollWidth float64  `json:"scrollWidth"`
	InnerWidth  float64  `json:"innerWidth"`
	ContentLeft *float64 `json:"contentLeft"`
	Rows        []box    `json:"rows"`
	Toolbar     *box     `json:"toolbar"`
	ModeBar     *box     `json:"modeBar"`
	Footer      *box     `json:"footer"`
	Subject     *box     `json:"subject"`
	WeekRows    []box    `json:"weekRows"`
	Fields      []box    `json:"fields"`
}

// metricsJS reads the page's boxes once. contentLeft is the content edge of the
// route's root section — its border box plus the border and padding it carries —
// which is the edge ticket 01 made stop moving between routes.
const metricsJS = `(() => {
	const rect = (el) => {
		const r = el.getBoundingClientRect();
		return {top: r.top + window.scrollY, left: r.left + window.scrollX, width: r.width, height: r.height};
	};
	const one = (sel) => {
		const el = document.querySelector(sel);
		return el ? rect(el) : null;
	};
	const all = (sel) => Array.from(document.querySelectorAll(sel)).map(rect);
	const section = document.querySelector('#main > section');
	let contentLeft = null;
	if (section) {
		const cs = getComputedStyle(section);
		contentLeft = section.getBoundingClientRect().left +
			parseFloat(cs.borderLeftWidth) + parseFloat(cs.paddingLeft);
	}
	return {
		scrollWidth: document.documentElement.scrollWidth,
		innerWidth: window.innerWidth,
		contentLeft: contentLeft,
		rows: all('.message-row'),
		toolbar: one('.mail-toolbar'),
		modeBar: one('.mode-bar'),
		footer: one('.app-footer'),
		subject: one('.message-row .message-subject'),
		weekRows: all('.calendar-grid tbody tr'),
		fields: all('.compose-grid > .field'),
	};
})()`

// mailMetrics reads the mailbox: the chrome above the list, the row pitch, the
// subject lane, the page's content edge and horizontal overflow. Every message
// row in the fixture carries no flag and no attachment, so the subject lane is
// the no-glyph lane; the flag/attachment drift is a recorded open debt
// (.scratch/webmail-v1.10/backlog.md item 5) and is not pinned here.
func mailMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.Rows) < 2 {
		return nil, fmt.Errorf("want at least 2 message rows, got %d", len(r.Rows))
	}
	if r.Toolbar == nil || r.ModeBar == nil || r.Footer == nil || r.Subject == nil || r.ContentLeft == nil {
		return nil, errors.New("a mail shell element is missing (.mail-toolbar, .mode-bar, .app-footer, .message-subject, #main > section)")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{"mail.chrome-above", r.Rows[0].Top, tolPitch, "top of the first message row: all the chrome above the list (toolbar, folder pane, filter, list header)"},
		{"mail.toolbar-height", r.Toolbar.Height, tolEdge, "the mail toolbar card"},
		{"mail.modebar-height", r.ModeBar.Height, tolEdge, "the keymap line in the footer, revealed by keyboard.js"},
		{"mail.footer-height", r.Footer.Height, tolEdge, "the sticky footer (mode bar plus connectivity line)"},
		{"mail.row-pitch", r.Rows[1].Top - r.Rows[0].Top, tolPitch, "first row top to second row top"},
		{"mail.subject-lane", r.Subject.Width, tolEdge, "the subject cell of the first row (the fixture rows carry no glyph)"},
		{"mail.content-left", *r.ContentLeft, tolEdge, "content edge of #main > section.mail"},
		overflow,
	}, nil
}

// calendarMetrics reads the month grid's week-row height. Ticket 09 took it from
// 3850px — one busy day stretching the whole row — to the cell's own 5rem pitch;
// the tallest row is the metric because that is the row a regression returns
// through.
//
// Only the wide grid is pinned. Below 48rem the month stacks: `.calendar-cell`
// is `height: auto` there, so a week row's height follows the fixture's events
// rather than the stylesheet, and pinning it would make the guard flap the next
// time a probe event lands in that week. A number that cannot be re-derived
// from the stylesheet does not belong in a geometry baseline.
func calendarMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.WeekRows) == 0 {
		return nil, errors.New("no week rows in the month grid (.calendar-grid tbody tr)")
	}
	if r.ContentLeft == nil {
		return nil, errors.New("missing #main > section")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	out := []found{
		{"calendar.content-left", *r.ContentLeft, tolEdge, "content edge of #main > section.calendar"},
		overflow,
	}
	if vp.w > stackedWidth {
		tallest := 0.0
		for _, row := range r.WeekRows {
			tallest = max(tallest, row.Height)
		}
		out = append(out, found{"calendar.week-row-height", tallest, tolPitch,
			fmt.Sprintf("the tallest of %d month-grid week rows (the wide grid's 5rem cell pitch)", len(r.WeekRows))})
	}
	return out, nil
}

// pageMetrics reads the content edge and the overflow of a section page.
func pageMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, errors.New("missing #main > section")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{"page.content-left", *r.ContentLeft, tolEdge, "content edge of the route's #main > section"},
		overflow,
	}, nil
}

// composeMetrics reads the compose field pitch (ticket 02's 82 → 74px at 1440).
func composeMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.Fields) < 2 {
		return nil, fmt.Errorf("want at least 2 compose fields, got %d", len(r.Fields))
	}
	if r.ContentLeft == nil {
		return nil, errors.New("missing #main > section")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{"compose.field-pitch", r.Fields[1].Top - r.Fields[0].Top, tolPitch, "first compose field top to second field top"},
		{"compose.content-left", *r.ContentLeft, tolEdge, "content edge of #main > section.compose"},
		overflow,
	}, nil
}

// overflow is reported as the horizontal excess the document scrolls by, which
// must be exactly zero.
func overflowOf(r raw) (found, error) {
	if r.InnerWidth == 0 {
		return found{}, errors.New("window.innerWidth is 0")
	}
	return found{
		name:  "overflow.horizontal",
		value: r.ScrollWidth - r.InnerWidth,
		tol:   tolOverflow,
		note:  "scrollWidth - innerWidth: must be exactly 0, a page here never scrolls sideways",
	}, nil
}

// round trims layout noise below a tenth of a pixel, so a baseline diff shows a
// change and not float drift.
func round(v float64) float64 {
	return float64(int64(v*10+0.5*sign(v))) / 10
}

func sign(v float64) float64 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}

// compare prints one line per metric and returns the exit code: 0 when every
// metric is inside its tolerance, 1 on any drift, and 1 on a baseline that does
// not cover the measurement (a metric added since the baseline was captured is
// drift too: the baseline owes a number for it).
func compare(w *os.File, want baseline, got []sample) int {
	index := map[string]sample{}
	for _, s := range want.Metrics {
		index[s.key()] = s
	}
	failures := 0
	for _, g := range got {
		base, ok := index[g.key()]
		if !ok {
			failures++
			fmt.Fprintf(w, "FAIL %-26s %-10s %-8s %-5s  got %6.1fpx  no baseline entry (re-run with -update and review the number)\n",
				g.Metric, g.Page, g.Viewport, g.Theme, g.Value)
			continue
		}
		drift := g.Value - base.Value
		if abs(drift) > base.Tolerance {
			failures++
			fmt.Fprintf(w, "FAIL %-26s %-10s %-8s %-5s  got %6.1fpx  want %6.1f ±%.0f  (drift %+.1f)\n",
				g.Metric, g.Page, g.Viewport, g.Theme, g.Value, base.Value, base.Tolerance, drift)
			continue
		}
		fmt.Fprintf(w, "✓    %-26s %-10s %-8s %-5s  got %6.1fpx  want %6.1f ±%.0f\n",
			g.Metric, g.Page, g.Viewport, g.Theme, g.Value, base.Value, base.Tolerance)
	}
	// A baseline entry no longer measured is stale in the other direction: the
	// metric vanished from the harness, so the guard stopped covering it.
	measured := map[string]bool{}
	for _, g := range got {
		measured[g.key()] = true
	}
	for _, s := range want.Metrics {
		if !measured[s.key()] {
			failures++
			fmt.Fprintf(w, "FAIL %-26s %-10s %-8s %-5s  baseline entry not measured\n", s.Metric, s.Page, s.Viewport, s.Theme)
		}
	}

	status := "ok"
	code := 0
	if failures > 0 {
		status = "FAILED"
		code = 1
	}
	fmt.Printf("geometry: %d metrics against %s (%s, captured %s) — %d pass, %d fail — %s\n",
		len(got), "the committed baseline", want.Provenance.Chrome, want.Provenance.Captured,
		len(got)-failures, failures, status)
	return code
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// readBaseline loads and validates the committed baseline.
func readBaseline(path string) (baseline, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return baseline{}, fmt.Errorf("cannot read the baseline: %w (capture one with -update)", err)
	}
	var bl baseline
	if err := json.Unmarshal(data, &bl); err != nil {
		return baseline{}, fmt.Errorf("%s is not a geometry baseline: %w", path, err)
	}
	if len(bl.Metrics) == 0 {
		return baseline{}, fmt.Errorf("%s carries no metrics", path)
	}
	if bl.Provenance.Chrome == "" || bl.Provenance.Captured == "" {
		return baseline{}, fmt.Errorf("%s carries no provenance (chrome, captured): a number without provenance is an opinion", path)
	}
	return bl, nil
}

// writeBaseline writes the baseline with a two-space indent and one entry per
// line, so a changed number is a one-line diff a reviewer can read.
func writeBaseline(path string, bl baseline) error {
	data, err := json.MarshalIndent(bl, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("cannot write the baseline: %w", err)
	}
	return nil
}

// provenanceOf records what the numbers were captured against. A number without
// it cannot be re-derived later.
func provenanceOf(base string) provenance {
	return provenance{
		Captured: time.Now().Format(time.RFC3339),
		Chrome:   chromeVersion(),
		Base:     base,
		Fixture:  "test1 INBOX seeded by scripts/seed-mail.sh test1 (50 fixture messages), app built from this tree",
		Commit:   gitCommit(),
		Command:  "cd tools/browser-smoke && ./geometry -update",
	}
}

// chromeVersion asks the binary itself, so the baseline names the engine that
// produced the pixels.
func chromeVersion() string {
	out, err := exec.Command(probe.ChromePath, "--version").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

// gitCommit is the tree the capture ran from, best-effort: a baseline captured
// outside a checkout says so instead of guessing.
func gitCommit() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func fail(code int, msg string) {
	fmt.Fprintln(os.Stderr, "geometry: "+msg)
	os.Exit(code)
}
