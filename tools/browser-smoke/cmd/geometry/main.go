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
//	go build -o /tmp/geometry ./cmd/geometry
//	/tmp/geometry -base http://127.0.0.1:8081 -check   # the guard
//	/tmp/geometry -base http://127.0.0.1:8081 -update  # regenerate
//
// Both modes require an explicit target (-base, else SQUARESPHERE_SMOKE_BASE): there
// is no default, because a pass/fail guard that guesses a server can return
// green against a binary built from another tree. The summary always prints the
// base it measured and warns when that is not the base the baseline was
// captured against. Credentials come from /home/claude/webmail-dev/dev.env.
//
// -update is a deliberate act, reviewed in the diff: it rewrites the baseline.
// Regenerating is never how a failure is silenced — a number that moved is
// either a regression to fix or a change to accept on purpose, with the new
// baseline carrying the provenance that says when and against what it was
// captured.
//
// Measured at 390×844, 768×900, 1440×900 and 2560×1440, in both colour schemes, on
// the whole-page routes below. The large viewport is there because the sheet's
// caps are invisible at 1440 — a page measure tuned at one window can be twice the
// size it should be at another, and no absolute edge or pitch notices.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/tools/browser-smoke/probe"
	"github.com/chromedp/chromedp"
)

const (
	appBaseEnv = "SQUARESPHERE_SMOKE_BASE"
	// smokeBase is the port the README tells an agent to start the app on. It
	// appears in the no-target guidance only, never as a default.
	smokeBase       = "http://127.0.0.1:8081"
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
	// settle is what a rendered page gets after its ready selector matches and
	// document.fonts.ready has resolved: layout and the sticky footer land well
	// inside it, and it is not a wait for anything that could hang.
	settle = 400 * time.Millisecond
	// searchPath is a search that returns the fixture corpus's rows: the page is
	// only a workspace with results in it, and an empty result set renders no
	// .message-row for the ready selector to wait on. It searches all folders so
	// each row carries its folder label in front of the time — the wider time
	// track the result row exists for — even though the corpus sits in INBOX.
	searchPath = "/mail/search?folder=INBOX&subject=Fixture&scope=all"
	// mailScroll is how far down /mail is scrolled before its boxes are read.
	// The list is taller than every viewport, so this puts the footer's sticky
	// edge under load: unsticking it drops the footer far below the fold, while
	// 600px is far short of the document bottom where a static footer would
	// coincidentally sit at the viewport bottom again and pass.
	mailScroll = 600
)

// Tolerances, in CSS pixels. Edges and pitches get 2px because subpixel layout
// (font metrics, baseline centring, fractional rems) puts a few tenths between
// runs of the same stylesheet, and 2px is still finer than any deliberate
// spacing change on the ladder — the smallest rung above zero is 4px. Overflow
// gets exactly zero: the grammar forbids a page that scrolls horizontally, so
// the only correct value is none at all, not "none within 2px".
// A content-fill proportion gets 2 percentage points, which is 51px of a 2560
// window: the same argument as the 2px edge tolerance, expressed in the metric's own
// unit — finer than any deliberate change to a cap, and wide enough to absorb the
// subpixel layout that never quite repeats.
const (
	tolEdge     = 2.0
	tolPitch    = 2.0
	tolOverflow = 0.0
	tolFill     = 2.0
)

// stackedWidth is the one breakpoint the stylesheet has: `max-width: 48rem`, so
// a viewport wider than 768px gets the wide (fixed-pitch) grid.
const stackedWidth = 768

type viewport struct{ w, h int }

func (v viewport) String() string { return fmt.Sprintf("%dx%d", v.w, v.h) }

// The widths the phone, tablet, desktop and large-display grammars are declared at.
// 1440 is where a page cap is nearly invisible (84rem leaves 48px gutters) and 2560
// is where the same cap turns two-thirds of the window into margin, so a guard with
// only the first cannot tell a workspace that fills from one that does not.
var viewports = []viewport{{390, 844}, {768, 900}, {1440, 900}, {2560, 1440}}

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
	unit  string // empty means px, the unit every edge, pitch and height is read in
	note  string
}

// route is one whole page the harness measures. ready is the selector that must
// be visible before anything is read; section is that route's own root section,
// the element contentLeft is read from, so the number cannot silently re-point at
// a different section; scroll is how far the page is scrolled down first (0 for
// no scroll); probe turns the page's boxes into metrics.
type route struct {
	path    string
	section string
	ready   string
	scroll  int
	probe   func(vp viewport, r raw) ([]found, error)
}

// groups partition the routes into browser invocations of at most three pages
// each (the sign-in page included): three pages per launch is the ceiling, and
// the destructive flows shots visits (compose-sent, the delete confirmations)
// are never measured here.
var groups = [][]route{
	{
		{path: "/mail", section: "#main > section.mail", ready: ".message-row", scroll: mailScroll, probe: mailMetrics},
		{path: "/calendar", section: "#main > section.calendar", ready: ".calendar-grid", probe: calendarMetrics},
		// The event form is the calendar's other whole page, and the one nothing
		// measured: /calendar/new needs no fixture of its own (the fixture calendar
		// the agenda route already requires supplies the selects), and until it was
		// a route here a stylesheet change could un-centre every form in the app
		// with the guard green — the grid metrics describe grids, not the form.
		{path: "/calendar/new", section: "#main > section.calendar", ready: ".calendar-form", probe: calendarFormMetrics},
	},
	{
		// The week view is its own route because it is the other sizing rule on the
		// same surface (ticket 15): the month grid's rows and the hour grid's day
		// column both follow the window's height, and a guard that measured only one
		// of them would pass while the other kept its fixed pitch.
		{path: "/calendar?view=week", section: "#main > section.calendar", ready: ".calendar-hourgrid", probe: calendarWeekMetrics},
		// The search results are the list the search route exists for, and ticket 17
		// made the surface a workspace: a page-column cap here read as a 460px
		// results pane on a 2560 display. Since v2.0 ticket 06 the route renders the
		// mailbox page, so the section is the search surface inside the mailbox's
		// pane (#mail-pane) rather than a child of #main; the results column is the
		// surface the content-fill proportion measures.
		{path: searchPath, section: ".mail-pane > section.search-page", ready: ".search-results .message-row", probe: searchMetrics},
	},
	{
		// The day view and the agenda are the calendar's other two whole pages, and
		// they were the two nobody measured: both cap their content at a reading
		// measure, and a cap with no margin leaves the content against the page's
		// left inset with the window's remainder empty beside it. The day view's
		// hour row is also where a grid that compressed to fit a short window showed
		// (22px an hour at 1440x900), so both numbers are pinned here.
		{path: "/calendar?view=day", section: "#main > section.calendar", ready: ".hourgrid-hours", probe: calendarDayMetrics},
		{path: "/calendar?view=agenda", section: "#main > section.calendar", ready: ".calendar-day", probe: calendarAgendaMetrics},
	},
	{
		{path: "/contacts", section: "#main > section.contacts", ready: ".contacts", probe: contactsMetrics},
		{path: "/settings", section: "#main > section.settings", ready: ".settings", probe: pageMetrics},
	},
	{
		{path: "/compose", section: "#mail-pane > section.compose", ready: "#compose-to", probe: composeMetrics},
	},
}

func main() {
	baseFlag := flag.String("base", "", "app base URL to measure (required; else "+appBaseEnv+")")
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

	base, err := target(*baseFlag)
	if err != nil {
		fail(2, err.Error())
	}

	user, pass, err := probe.Credentials()
	if err != nil {
		fail(2, "cannot load dev credentials: "+err.Error())
	}

	watchdog := time.AfterFunc(overallBudget, func() {
		fmt.Fprintf(os.Stderr, "geometry: watchdog: run exceeded %s\n", overallBudget)
		os.Exit(4)
	})
	defer watchdog.Stop()

	// The agenda route measures a day heading, and the app renders one only for a
	// day with an event, so the run puts its own event in the window and removes
	// it before it answers. A hand-made fixture used to stand in for this and
	// aged out of the window overnight, which took the whole run down with it.
	release, err := provisionAgendaFixture(base, user, pass)
	if err != nil {
		fail(2, "cannot put the agenda's fixture event in place: "+err.Error())
	}
	got, err := capture(base, user, pass)
	release()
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
	os.Exit(compare(os.Stdout, want, got, base))
}

// target resolves the app this run measures. There is deliberately no default: a
// pass/fail guard that guesses a server can return green against a binary built
// from another tree — a stale process, a colleague's port, the maintainer's dev
// server — and the wrong-build failure is the quiet one, green on the wrong thing.
func target(flagValue string) (string, error) {
	if base := strings.TrimRight(flagValue, "/"); base != "" {
		return base, nil
	}
	if base := strings.TrimRight(baseEnvFallback(), "/"); base != "" {
		return base, nil
	}
	return "", fmt.Errorf("no target: pass -base or set %s, naming the server you started from this tree\n"+
		"  e.g.  geometry -base %s -check     (after building and starting the app on :8081)\n"+
		"  there is no default: static/ is go:embed'ed, so each process serves the sheet it was\n"+
		"  built with, and measuring the wrong build is a green run about the wrong tree",
		appBaseEnv, smokeBase)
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
		if err := step(ctx, fmt.Sprintf("load %s (waiting for %s)", rt.path, rt.ready),
			chromedp.Navigate(base+rt.path),
			chromedp.WaitVisible(chromedp.CSS(rt.ready)),
			// The sheet declares no @font-face, so this resolves at once — but it is
			// the honest wait, and it is bounded by stepBudget.
			chromedp.Evaluate[chromedp.Void]("document.fonts.ready.then(() => true)", chromedp.EvalAwaitPromise),
			chromedp.Sleep(settle),
		); err != nil {
			return nil, err
		}
		if rt.scroll > 0 {
			if err := step(ctx, "scroll "+rt.path,
				chromedp.Evaluate[chromedp.Void](fmt.Sprintf("window.scrollTo(0, %d)", rt.scroll)),
				chromedp.Sleep(settle),
			); err != nil {
				return nil, err
			}
		}
		raw, err := chromedp.Run(ctx, chromedp.Evaluate[raw](metricsJS(rt.section)))
		if err != nil {
			return nil, fmt.Errorf("measure %s: %w", rt.path, err)
		}
		found, err := rt.probe(vp, raw)
		if err != nil {
			return nil, fmt.Errorf("%s at %s %s: %w", rt.path, vp, theme, err)
		}
		for _, f := range found {
			unit := f.unit
			if unit == "" {
				unit = "px"
			}
			out = append(out, sample{
				Metric:    f.name,
				Page:      rt.path,
				Viewport:  vp.String(),
				Theme:     theme,
				Value:     round(f.value),
				Tolerance: f.tol,
				Unit:      unit,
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
	Section     string   `json:"section"`
	ScrollY     float64  `json:"scrollY"`
	ScrollWidth float64  `json:"scrollWidth"`
	InnerWidth  float64  `json:"innerWidth"`
	InnerHeight float64  `json:"innerHeight"`
	ContentLeft *float64 `json:"contentLeft"`
	Rows        []box    `json:"rows"`
	SectionBox  *box     `json:"sectionBox"`
	Body        *box     `json:"body"`
	// CalendarToolbar is the month view's own toolbar, the box the grid sits
	// under: its bottom edge is where the grid's top must start.
	CalendarToolbar *box `json:"calendarToolbar"`
	ModeBar         *box `json:"modeBar"`
	Footer          *box `json:"footer"`
	Subject         *box `json:"subject"`
	// SubjectNoGlyph is the subject cell of the first `.message-row` that holds
	// no `.message-glyph` child. The glyph cell is a fixed --glyph-cell since v2.0
	// ticket 03, so the lane no longer follows the fixture; this field is kept
	// because the lane's own width is still worth pinning, and because a bare row
	// is the shape the audit measured.
	SubjectNoGlyph *box `json:"subjectNoGlyph"`
	// SubjectsByGlyph is the first row's subject box for each state-glyph count
	// (0, 1, 2), keyed by the count. The phone row's subject origin must not move
	// with the fixture, so the guard compares the origins across the shapes.
	SubjectsByGlyph map[string]*box `json:"subjectsByGlyph"`
	SearchResults   *box            `json:"searchResults"`
	WeekRows        []box           `json:"weekRows"`
	Grid            *box            `json:"grid"`
	HourGrid        *box            `json:"hourGrid"`
	HourDay         *box            `json:"hourDay"`
	HoursRow        *box            `json:"hoursRow"`
	CalendarDay     *box            `json:"calendarDay"`
	Fields          []box           `json:"fields"`
	// ContentRight is the section's content-box right edge, the sibling of
	// ContentLeft: a form's two insets are what "centred" is made of, and
	// neither edge on its own can say whether they are equal.
	ContentRight *float64 `json:"contentRight"`
	// Form is the calendar's event form (.calendar-form).
	Form *box `json:"form"`
	// ContactForm and ContactList are the contacts page's two columns: the
	// form and the address-book list beside it (stacked below the breakpoint).
	ContactForm *box `json:"contactForm"`
	ContactList *box `json:"contactList"`
}

// metricsJS reads the page's boxes once. section is the route's own root section
// selector, spliced in rather than discovered: contentLeft is the content edge of
// that element — its border box plus the border and padding it carries — which is
// the edge ticket 01 made stop moving between routes, and naming it per route
// means the measured element cannot drift to a different section while the note
// keeps naming the one that was never read.
func metricsJS(section string) string {
	return `(() => {
	const sectionSel = ` + strconv.Quote(section) + `;
	const rect = (el) => {
		const r = el.getBoundingClientRect();
		return {top: r.top + window.scrollY, left: r.left + window.scrollX, width: r.width, height: r.height};
	};
	const one = (sel) => {
		const el = document.querySelector(sel);
		return el ? rect(el) : null;
	};
	const all = (sel) => Array.from(document.querySelectorAll(sel)).map(rect);
	const section = document.querySelector(sectionSel);
	let contentLeft = null;
	let contentRight = null;
	if (section) {
		const cs = getComputedStyle(section);
		const sr = section.getBoundingClientRect();
		contentLeft = sr.left + parseFloat(cs.borderLeftWidth) + parseFloat(cs.paddingLeft);
		contentRight = sr.right - parseFloat(cs.borderRightWidth) - parseFloat(cs.paddingRight);
	}
	return {
		section: sectionSel,
		scrollY: window.scrollY,
		scrollWidth: document.documentElement.scrollWidth,
		innerWidth: window.innerWidth,
		innerHeight: window.innerHeight,
		contentLeft: contentLeft,
		contentRight: contentRight,
		sectionBox: section ? rect(section) : null,
		body: one('.mail-body'),
		rows: all('.message-row'),
		calendarToolbar: one('.calendar-toolbar'),
		modeBar: one('.mode-bar'),
		footer: one('.app-footer'),
		subject: one('.message-row .message-subject'),
		subjectNoGlyph: (() => {
			const row = Array.from(document.querySelectorAll('.message-row'))
				.find((el) => !el.querySelector('.message-glyph'));
			const subject = row ? row.querySelector('.message-subject') : null;
			return subject ? rect(subject) : null;
		})(),
		subjectsByGlyph: (() => {
			const out = {};
			for (const row of document.querySelectorAll('.message-row')) {
				const count = row.querySelectorAll('.message-glyph').length;
				if (count > 2 || out[count]) continue;
				const subject = row.querySelector('.message-subject');
				if (subject) out[count] = rect(subject);
			}
			return out;
		})(),
		searchResults: one('.search-page .search-results'),
		weekRows: all('.calendar-grid tbody tr'),
		grid: one('.calendar-grid'),
		hourGrid: one('.calendar-hourgrid'),
		hourDay: one('.hourgrid-day'),
		hoursRow: one('.hourgrid-hours'),
		calendarDay: one('.calendar-day'),
		fields: all('.compose-grid > .field'),
		form: one('.calendar-form'),
		contactForm: one('#contact-form'),
		contactList: one('#contacts-list'),
	};
})()`
}

// mailMetrics reads the mailbox: the chrome above the list, the row pitch, the
// subject lane, the footer's stickiness, the page's content edge and horizontal
// overflow. The subject lane is measured on the first row that carries no
// `.message-glyph`, because the glyph cell is content-sized: at 390px the same
// row reads 156px with no glyph, 140px with one and 120px with both. Measuring
// row 0 would make the metric follow the fixture — a smoke run that appends an
// iMIP invite to the top of INBOX moves it by 16px — so the drift is a property
// of the stylesheet (still open, recorded in `.scratch/webmail-v1.10/record.md`) and
// the lane that gets pinned is the glyph-free one.
func mailMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.Rows) < 2 {
		return nil, fmt.Errorf("want at least 2 message rows, got %d", len(r.Rows))
	}
	if r.ModeBar == nil || r.Footer == nil || r.ContentLeft == nil {
		return nil, fmt.Errorf("a mail shell element is missing (.mode-bar, .app-footer, %s)", r.Section)
	}
	if r.SubjectNoGlyph == nil {
		return nil, errors.New("no message row without a .message-glyph to measure the subject lane on, so mail.subject-lane would follow the fixture's flags instead of the stylesheet")
	}
	if r.ScrollY <= 0 {
		return nil, fmt.Errorf("the page did not scroll (scrollY=%.0f), so mail.footer-gap would measure an unscrolled footer", r.ScrollY)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	// The footer's bottom edge in viewport coordinates: its box is in document
	// coordinates, so subtract the scroll offset. With `.app-footer` sticky at
	// `bottom: 0` this is 0; a footer that lost its stickiness scrolls away with
	// the document and reads far below the fold.
	footerGap := r.InnerHeight - (r.Footer.Top + r.Footer.Height - r.ScrollY)
	out := []found{
		{name: "mail.chrome-above", value: r.Rows[0].Top, tol: tolPitch, note: "top of the first message row: all the chrome above the list (app bar, folder pane, the list's control row, list header)"},
		{name: "mail.modebar-height", value: r.ModeBar.Height, tol: tolEdge, note: "the keymap line in the footer, revealed by keyboard.js"},
		{name: "mail.footer-height", value: r.Footer.Height, tol: tolEdge, note: "the sticky footer (mode bar plus connectivity line)"},
		{name: "mail.footer-gap", value: footerGap, tol: tolEdge, note: fmt.Sprintf("gap from the footer's bottom edge to the viewport bottom, scrolled %dpx down: 0 while .app-footer sticks, strongly negative once it scrolls away", mailScroll)},
		{name: "mail.row-pitch", value: r.Rows[1].Top - r.Rows[0].Top, tol: tolPitch, note: "first row top to second row top"},
		{name: "mail.subject-lane", value: r.SubjectNoGlyph.Width, tol: tolEdge, note: "the subject cell of the first row that carries no glyph: the lane itself, without a content-sized glyph cell in front of it"},
		{name: "mail.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}
	fill, ok, err := contentFill("mail.content-fill", r.Body, "the mailbox grid (.mail-body)", vp, r)
	if err != nil {
		return nil, err
	}
	if ok {
		out = append(out, fill)
	}
	// The phone grid owns the only place where a row's subject origin could move
	// with the fixture, so the drift is measured only where that grid applies.
	if vp.w <= phoneBreakpointPx {
		drift, err := subjectOriginDrift(r.SubjectsByGlyph)
		if err != nil {
			return nil, err
		}
		out = append(out, found{
			name:  "mail.phone-subject-drift",
			value: drift,
			tol:   tolEdge,
			note:  "how far the subject's left edge moves between a row with no state glyph, one glyph and both: 0 when the glyph cell is a fixed track, and 16 or 36px when it is content-sized and the list's left edge is ragged",
		})
	}
	return out, nil
}

// phoneBreakpointPx is the stylesheet's one width query (max-width: 48rem).
const phoneBreakpointPx = 768

// subjectOriginDrift is the spread of subject left edges across the rows the
// fixture supplies, by state-glyph count. It needs a bare row and a both-glyph
// row: measuring one shape alone is what let the drift stay invisible, and a
// fixture without them is reported rather than measured around.
func subjectOriginDrift(byGlyph map[string]*box) (float64, error) {
	bare, ok := byGlyph["0"]
	if !ok || bare == nil {
		return 0, errors.New("no message row without a state glyph, so mail.phone-subject-drift has no bare row to compare against; seed the fixture with a bare row, a one-glyph row and a flag-and-attachment row")
	}
	both, ok := byGlyph["2"]
	if !ok || both == nil {
		return 0, errors.New("no message row carrying both a flag and an attachment, so mail.phone-subject-drift cannot see the shape the drift was measured on; seed the fixture with a flag-and-attachment row")
	}
	drift := math.Abs(both.Left - bare.Left)
	if one, ok := byGlyph["1"]; ok && one != nil {
		drift = math.Max(drift, math.Abs(one.Left-bare.Left))
	}
	return drift, nil
}

// calendarMetrics reads the month grid's week-row height and the height the grid
// takes in the window. Ticket 09 took the row from 3850px — one busy day stretching
// the whole row — to the cell's 5rem floor; ticket 15 then made the grid share the
// window's height, so a wide window makes the rows taller rather than leaving empty
// page under the last one. Both numbers are pinned because the second is what keeps
// the first honest: a grid that stopped at its 5rem pitch again would show up as a
// row back at 80px and a gap back at 659px.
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
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	out := []found{
		{name: "calendar.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}
	if vp.w > stackedWidth {
		tallest := 0.0
		for _, row := range r.WeekRows {
			tallest = max(tallest, row.Height)
		}
		out = append(out, found{name: "calendar.week-row-height", value: tallest, tol: tolPitch,
			note: fmt.Sprintf("the tallest of %d month-grid week rows: the 5rem cell floor grown to its share of the window", len(r.WeekRows))})
		gridHeight, err := contentHeight("calendar.grid-height", r.Grid, "the month grid", vp)
		if err != nil {
			return nil, err
		}
		out = append(out, gridHeight)
		gap, err := bottomGap("calendar.grid-gap", r.Grid, "the month grid", vp, r)
		if err != nil {
			return nil, err
		}
		out = append(out, gap)
		above, err := topGap("calendar.grid-above", r.Grid, r.CalendarToolbar)
		if err != nil {
			return nil, err
		}
		out = append(out, above)
	}
	fill, ok, err := contentFill("calendar.content-fill", r.SectionBox, "the calendar page section", vp, r)
	if err != nil {
		return nil, err
	}
	if ok {
		out = append(out, fill)
	}
	return out, nil
}

// calendarWeekMetrics reads the day/week view's hour column and the height it takes
// in the window. The hour grid's own sizing rule is `height: 24rem` on the timed row
// (ticket 15 made it a floor), so the column is where a week view that stopped
// filling the window would show — a 384px column under 719px of empty page at
// 2560x1440. The all-day band is deliberately not pinned: its height follows the
// fixture's all-day events, not the stylesheet, and the rule that keeps it out of the
// surplus is asserted in TestAppCSSCalendarFillsThePageHeight instead.
func calendarWeekMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	out := []found{
		{name: "calendar.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}
	if vp.w > stackedWidth {
		column, err := contentHeight("calendar.week-column-height", r.HourDay, "the hour grid's day column", vp)
		if err != nil {
			return nil, err
		}
		out = append(out, column)
		gap, err := bottomGap("calendar.week-gap", r.HourGrid, "the hour grid", vp, r)
		if err != nil {
			return nil, err
		}
		out = append(out, gap)
	}
	return out, nil
}

// searchMetrics reads the search page's results column: how much of the window
// the column takes, the subject lane in its first row, the page's content edge
// and the overflow. Ticket 17 made the results list a workspace, so the
// proportion was the number that caught a page cap reasserting itself: before,
// the results pane was 456px of a 2560 window and the subject lane was 80px at
// every width above the phone. The column is bounded on purpose now — the page
// measure, centred, the same whether the window is 1440 or 2560 — so the
// proportion records that bound (67.5% at 1440, 38% at 2560) instead of the
// workspace's share, and the subject lane stays the number that catches the
// rows being squeezed by their own panel.
func searchMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.Rows) == 0 {
		return nil, errors.New("no result rows in the search results (.search-results .message-row)")
	}
	if r.Subject == nil {
		return nil, errors.New("the first result row has no .message-subject cell")
	}
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	out := []found{
		{name: "search.subject-lane", value: r.Subject.Width, tol: tolEdge, note: "the subject cell of the first result row: the lane a folder-labelled row leaves for the text"},
		{name: "search.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}
	fill, ok, err := contentFill("search.results-fill", r.SearchResults, "the search page's results column (.search-page .search-results)", vp, r)
	if err != nil {
		return nil, err
	}
	if ok {
		out = append(out, fill)
	}
	return out, nil
}

// calendarDayMetrics reads the day view: the pitch one hour gets, and the grid's
// width and placement. The day view is one column capped at the reading measure,
// so its three numbers are the whole of the rule — a row that compressed to fit
// a short window reads as a pitch under the floor, a grid with no auto inline
// margin reads as a left inset of zero, and a grid that lost its cap reads as the
// window's width. The surplus a tall window gives the hour column is the same
// floor grown, which is why the pitch is pinned per viewport rather than as one
// number.
func calendarDayMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	if r.HourGrid == nil || r.HoursRow == nil {
		return nil, errors.New("the day view rendered no hour grid (.calendar-hourgrid, .hourgrid-hours)")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{name: "calendar.hour-row-height", value: r.HoursRow.Height / 24, tol: tolPitch,
			note: fmt.Sprintf("the %.1fpx row that carries the day's 24 hours ÷ 24: the pitch one hour gets, floored by calc(24 * --hour-row-min) so a short window scrolls the page instead of compressing the grid", r.HoursRow.Height)},
		{name: "calendar.day-grid-width", value: r.HourGrid.Width, tol: tolEdge,
			note: "the day view's hour grid: one day reads at --measure-prose, so the grid takes the reading measure and not the window"},
		{name: "calendar.day-grid-left", value: r.HourGrid.Left - *r.ContentLeft, tol: tolEdge,
			note: "the day grid's inset from the section's content edge: half the content width less the grid while the reading measure is centred in it, and 0 while it is pinned to the leading edge"},
		overflow,
	}, nil
}

// calendarAgendaMetrics reads the agenda's day heading: the reading measure it
// keeps and where it sits in the section. The heading and the rows under it are
// the section's own children, so this one box answers for the column: it is a
// flex item in a column flex container, which is why a cap alone left it at the
// leading edge and why centring it needed a width to centre.
//
// It requires a day heading, which the agenda renders only for a day that has an
// event: the fixture calendar needs one event in the next 30 days, the same way
// the mailbox route needs seeded mail and the search route a corpus that matches.
func calendarAgendaMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	if r.CalendarDay == nil {
		return nil, errors.New("the agenda rendered no day heading (.calendar-day): the fixture calendar needs at least one event in its 30-day window")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{name: "calendar.agenda-width", value: r.CalendarDay.Width, tol: tolEdge,
			note: "the agenda's day heading: the reading measure a heading and its rows keep in a workspace-wide section"},
		{name: "calendar.agenda-left", value: r.CalendarDay.Left - *r.ContentLeft, tol: tolEdge,
			note: "the heading's inset from the section's content edge: half the content width less the column while it is centred, and 0 while it is pinned to the leading edge"},
		overflow,
	}, nil
}

// calendarFormMetrics reads the calendar's event form: the measure it takes, the
// inset it leaves on the left, and the difference between that inset and the one
// on the right. The three are one rule seen three ways, because no single number
// holds it: a form at the measure but pinned to the leading edge has the right
// width and a left inset of 0, and a form centred as a narrow box has both insets
// equal and the wrong width. The symmetry is the number "centred" means, and it
// is the one that reads −(the leftover) when `margin-inline: auto` goes away.
//
// It needs no fixture beyond the calendar the other routes already require:
// /calendar/new renders the form with the fixture calendar's single option in
// each select.
func calendarFormMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil || r.ContentRight == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	if r.Form == nil {
		return nil, errors.New("the calendar rendered no event form (.calendar-form): /calendar/new must open it")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	left := r.Form.Left - *r.ContentLeft
	right := *r.ContentRight - (r.Form.Left + r.Form.Width)
	return []found{
		{name: "calendar.form-width", value: r.Form.Width, tol: tolEdge,
			note: "the event form's width: --measure-form on a window wide enough to hold it, and the section's whole content width below that — a form that shrink-wrapped to its fields reads far narrower"},
		{name: "calendar.form-left", value: left, tol: tolEdge,
			note: "the form's inset from the section's content edge: half the leftover while it is centred, and 0 while it is pinned to the leading edge"},
		{name: "calendar.form-inset-delta", value: left - right, tol: tolEdge,
			note: "the form's left inset minus its right inset: 0 while the form is centred in the section, and minus the leftover while `margin-inline: auto` is gone"},
		overflow,
	}, nil
}

// contactsMetrics reads the contacts page's two columns: the form's left edge
// and width, the list's left edge and width, and the two deltas that say whether
// they sit side by side. The route contributed only a content edge and the
// overflow before, so the whole two-column layout could land with the guard green
// — which it did: a 304/304 pass reported the surface as unchanged while its shape
// had become a grid. The deltas are what a stacking rule cannot fake:
// contacts.list-form-x is the form's own width plus the column gap while the two
// share a row and exactly 0 when the page has stacked, and
// contacts.list-form-top is the strip's row plus its gap (< 0 would mean the list
// is drawn above the form it belongs to).
func contactsMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	if r.ContactForm == nil || r.ContactList == nil {
		return nil, errors.New("the contacts page is missing its form (#contact-form) or its list (#contacts-list), so the two-column shape cannot be measured")
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{name: "contacts.form-x", value: r.ContactForm.Left, tol: tolEdge, note: "the contact form's left edge in document coordinates (its x)"},
		{name: "contacts.form-width", value: r.ContactForm.Width, tol: tolEdge, note: "the contact form's border-box width: --measure-form above the breakpoint, the whole column below it"},
		{name: "contacts.list-x", value: r.ContactList.Left, tol: tolEdge, note: "the address-book list's left edge in document coordinates (its x)"},
		{name: "contacts.list-width", value: r.ContactList.Width, tol: tolEdge, note: "the address-book list's border-box width: the right column's share above the breakpoint, the whole column below it"},
		{name: "contacts.list-form-x", value: r.ContactList.Left - r.ContactForm.Left, tol: tolEdge, note: "the list's x minus the form's x: the form's width plus the column gap while the two share a row, 0 when the page has stacked"},
		{name: "contacts.list-form-top", value: r.ContactList.Top - r.ContactForm.Top, tol: tolEdge, note: "the list's top minus the form's top: the search strip's row plus its gap above the breakpoint, the form's whole height below it (negative would draw the list above the form)"},
		{name: "page.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}, nil
}

// pageMetrics reads the content edge and the overflow of a section page.
func pageMetrics(vp viewport, r raw) ([]found, error) {
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	return []found{
		{name: "page.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}, nil
}

// composeMetrics reads the compose field pitch (ticket 02's 82 → 74px at 1440).
func composeMetrics(vp viewport, r raw) ([]found, error) {
	if len(r.Fields) < 2 {
		return nil, fmt.Errorf("want at least 2 compose fields, got %d", len(r.Fields))
	}
	if r.ContentLeft == nil {
		return nil, fmt.Errorf("missing section %s", r.Section)
	}
	overflow, err := overflowOf(r)
	if err != nil {
		return nil, err
	}
	out := []found{
		{name: "compose.field-pitch", value: r.Fields[1].Top - r.Fields[0].Top, tol: tolPitch, note: "first compose field top to second field top"},
		{name: "compose.content-left", value: *r.ContentLeft, tol: tolEdge, note: "content edge of " + r.Section},
		overflow,
	}
	fill, ok, err := contentFill("compose.content-fill", r.SectionBox, "the compose section", vp, r)
	if err != nil {
		return nil, err
	}
	if ok {
		out = append(out, fill)
	}
	return out, nil
}

// contentFill is the share of the window a box takes, as a percentage. It is the
// one kind of number an edge or a pitch cannot express: every absolute metric in
// this file holds still while the content beside a growing gutter shrinks, so a
// page cap applied to a workspace reads green at 1440 and as two-thirds empty at
// 2560. Only wide viewports get one — below the sheet's one breakpoint the app is a
// single column whatever frame it is given, so the proportion decides nothing there
// — and the note says which element is measured, because "fill" means something
// different for a grid, a page section and a form.
func contentFill(name string, b *box, what string, vp viewport, r raw) (found, bool, error) {
	if vp.w <= stackedWidth {
		return found{}, false, nil
	}
	if b == nil {
		return found{}, false, fmt.Errorf("%s is missing, so %s cannot be read", what, name)
	}
	if r.InnerWidth == 0 {
		return found{}, false, errors.New("window.innerWidth is 0")
	}
	return found{
		name:  name,
		value: b.Width / r.InnerWidth * 100,
		tol:   tolFill,
		unit:  "%",
		note:  fmt.Sprintf("%s width ÷ window.innerWidth: how much of the window the surface takes", what),
	}, true, nil
}

// contentHeight is a box's rendered height in CSS pixels, for the vertical half of
// the same argument contentFill makes horizontally: a workspace takes the window on
// both axes, and a height that stops at its content is invisible to every edge and
// pitch in this file. Only wide viewports get one, because below the one breakpoint
// the app is a single scrolling column whose heights follow its content.
func contentHeight(name string, b *box, what string, vp viewport) (found, error) {
	if vp.w <= stackedWidth {
		return found{}, errors.New("contentHeight has no wide viewport to measure")
	}
	if b == nil {
		return found{}, fmt.Errorf("%s is missing, so %s cannot be read", what, name)
	}
	return found{
		name:  name,
		value: b.Height,
		tol:   tolPitch,
		note:  fmt.Sprintf("%s height: how much of the window's height the surface takes", what),
	}, nil
}

// bottomGap is the empty band between a page's content and the footer's top edge, in
// CSS pixels: what a workspace leaves unused at the foot of the window. It is the
// number the calendar's defect showed up in — 659px at 2560x1440 — and it is read in
// document coordinates, which is what a page that fits the window has.
func bottomGap(name string, b *box, what string, vp viewport, r raw) (found, error) {
	if vp.w <= stackedWidth {
		return found{}, errors.New("bottomGap has no wide viewport to measure")
	}
	if b == nil {
		return found{}, fmt.Errorf("%s is missing, so %s cannot be read", what, name)
	}
	if r.Footer == nil {
		return found{}, errors.New("the .app-footer is missing, so the gap below the content cannot be read")
	}
	return found{
		name:  name,
		value: r.Footer.Top - (b.Top + b.Height),
		tol:   tolEdge,
		note:  fmt.Sprintf("empty page between the bottom of %s and the footer's top edge: the two page insets when the surface fills the window", what),
	}, nil
}

// topGap is the empty page between the bottom of the month view's toolbar and the
// top of the grid it heads: the one part of the grid's vertical placement that
// nothing measured, because bottomGap only reads the page below the grid.
//
// What it detects, recorded so a future reader knows what a pass means: a month
// grid aligned to the BOTTOM of the window shows here as this gap GROWING, while
// calendar.grid-gap (below the grid) stays at the two page insets and
// calendar.week-row-height falls from its share of the window to the 5rem cell
// floor. A grid that grew upward would therefore fail on this line while the two
// metrics below it looked plausible. It is 8px when the grid sits directly under
// its toolbar, which is what the stylesheet's height chain intends.
func topGap(name string, grid, toolbar *box) (found, error) {
	if grid == nil {
		return found{}, fmt.Errorf("the month grid is missing, so %s cannot be read", name)
	}
	if toolbar == nil {
		return found{}, fmt.Errorf("the .calendar-toolbar is missing, so %s cannot be read", name)
	}
	return found{
		name:  name,
		value: grid.Top - (toolbar.Top + toolbar.Height),
		tol:   tolEdge,
		note:  "empty page between the month toolbar's bottom edge and the grid's top edge: the grid hangs directly under the toolbar it belongs to",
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
//
// base is the server this run actually measured. It is printed next to the
// baseline's own provenance, and a difference between the two is warned about:
// the one way this guard can be green about the wrong thing is measuring a build
// that is not the one in the baseline.
func compare(w io.Writer, want baseline, got []sample, base string) int {
	if proven := strings.TrimRight(want.Provenance.Base, "/"); proven != "" && proven != base {
		fmt.Fprintf(w, "\nWARN: measuring %s, but the baseline was captured against %s.\n"+
			"WARN: a different server is usually a different build (static/ is go:embed'ed, so each\n"+
			"WARN: process serves the sheet it was built with), so a green line below may describe a\n"+
			"WARN: tree you never edited. Re-capture with -update against the server you mean, or point\n"+
			"WARN: -base at the one the baseline names.\n\n", base, want.Provenance.Base)
	}
	index := map[string]sample{}
	for _, s := range want.Metrics {
		index[s.key()] = s
	}
	failures := 0
	for _, g := range got {
		base, ok := index[g.key()]
		if !ok {
			failures++
			fmt.Fprintf(w, "FAIL %-26s %-10s %-8s %-5s  got %6.1f%s  no baseline entry (re-run with -update and review the number)\n",
				g.Metric, g.Page, g.Viewport, g.Theme, g.Value, g.Unit)
			continue
		}
		drift := g.Value - base.Value
		if abs(drift) > base.Tolerance {
			failures++
			fmt.Fprintf(w, "FAIL %-26s %-10s %-8s %-5s  got %6.1f%s  want %6.1f%s ±%.0f  (drift %+.1f)\n",
				g.Metric, g.Page, g.Viewport, g.Theme, g.Value, g.Unit, base.Value, base.Unit, base.Tolerance, drift)
			continue
		}
		fmt.Fprintf(w, "✓    %-26s %-10s %-8s %-5s  got %6.1f%s  want %6.1f%s ±%.0f\n",
			g.Metric, g.Page, g.Viewport, g.Theme, g.Value, g.Unit, base.Value, base.Unit, base.Tolerance)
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
	fmt.Fprintf(w, "geometry: %d metrics measured against %s, compared with the committed baseline (%s, captured %s against %s) — %d pass, %d fail — %s\n",
		len(got), base, want.Provenance.Chrome, want.Provenance.Captured, want.Provenance.Base,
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
		Fixture:  "test1 INBOX seeded by scripts/seed-mail.sh test1 (50 fixture messages); the run puts its own " + agendaFixtureTitle + " event in the agenda's window and removes it again (the agenda renders no day heading for an empty day), app built from this tree",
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

// baseEnvFallback reads the app base URL override under its SQUARESPHERE_
// name, else the legacy WEBMAIL_ spelling the dev environment still carries
// (ADR-0034; the fallback goes at v2.1).
func baseEnvFallback() string {
	if v, ok := os.LookupEnv(appBaseEnv); ok {
		return v
	}
	return os.Getenv("WEBMAIL_SMOKE_BASE")
}
