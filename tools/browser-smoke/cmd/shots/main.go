// Command shots captures full-page PNG screenshots of the app's main
// surfaces for visual review. It is an agent-run, on-demand diagnostic like
// its siblings smoke and diag: deliberately not wired into go test or CI.
//
// It addresses the app at WEBMAIL_SMOKE_BASE (default http://127.0.0.1:8080),
// logs in with the test credentials from /home/claude/webmail-dev/dev.env,
// and renders each surface at the widths the v1.7 grammar acceptance names
// (1440×900, 390×844, 3072×1728), the 820×1180 band and the 2560×1440 large
// display, in both colour schemes (the app follows prefers-color-scheme; the
// media feature is emulated per pass).
//
// Usage:
//
//	go run ./cmd/shots [-out DIR] [-base URL] [-pages login,mail,compose,...]
//
// Pages: login mail message compose calendar settings contacts filters, plus
// calendar-week, calendar-day and calendar-agenda (the calendar's other three
// views), message-row1/message-row2 (the second and
// third messages in the reader) and message-toggle (the reader after the
// per-message dark-mail control is clicked).
// Each capture is written as DIR/<page>-<width>x<height>-<scheme>.png, plus
// a DIR/index.md listing them. The login page is captured before signing in;
// every other page is captured with a session, one browser context per
// (width, scheme) pass. `message` opens the newest message in the list and
// photographs the reader, so a return affordance that lives at the top of the
// view (aerion ticket 12) is in the image at every width it is declared for,
// and the line beside the capture says whether it was painted.
//
// A capture is the whole document, not the window: the emulated viewport is
// grown to the document's height for the shot and restored afterwards, so the
// sticky status footer is photographed at the page's foot instead of stuck
// across the middle at the window's height.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.assilvestrar.club/lourenco/webmail/tools/browser-smoke/probe"
	"github.com/chromedp/chromedp"
)

const (
	appBase     = "http://127.0.0.1:8080"
	appBaseEnv  = "WEBMAIL_SMOKE_BASE"
	overallTime = 300 * time.Second
)

// The probe rows shots creates carry the prefixes cmd/smoke/sweep.go deletes
// (see ../README.md, "Probe rows are prefix-namespaced"): a shots run leaves a
// contact, a Sieve script and a settings identity behind, and a row without a
// prefix is invisible to the sweep that exists to clean up after an interrupted
// run.
const (
	contactRowPrefix  = "spike-contact-shots-"
	filterRowPrefix   = "spike-filter-shots-"
	identityRowPrefix = "spike-identity-shots-"
)

// shotsRun tags the rows one run creates, so two runs never collide while both
// stay sweepable. The process id keeps two runs in the same second apart.
var shotsRun = fmt.Sprintf("%s-%d", time.Now().Format("20060102-150405"), os.Getpid())

var (
	shotsContactName  = contactRowPrefix + shotsRun
	shotsContactEmail = contactRowPrefix + shotsRun + "@example.test"
	shotsFilterName   = filterRowPrefix + shotsRun
	shotsIdentityName = identityRowPrefix + shotsRun
)

// page is one captured surface. login is anonymous; the rest assume the
// session established by signIn.
type page struct {
	name        string
	path        string
	anonymous   bool
	send        bool
	reply       bool
	addIdentity bool
	addContact  bool
	addFilter   bool
	editSel     string
	selectFirst string
	confirmSel  string
	confirmWait string
	// openReader opens a message into #mail-pane and photographs the reader
	// rather than the list, so a surface that only exists inside the message
	// view (its leading return link, its headers, its dark-mail control) is
	// captured.
	openReader bool
	// row is the list index openReader clicks, 0 being the newest message. The
	// dark-mail cases are three crafted messages in list order, so a capture
	// has to name which of them it photographs.
	row int
	// darkToggle clicks the per-message dark-mail control (ticket 18) after the
	// reader opens and waits for the pane to re-render, so the capture shows the
	// override's result rather than the setting's.
	darkToggle bool
}

var pages = []page{
	{name: "login", path: "/login", anonymous: true},
	{name: "mail", path: "/mail"},
	{name: "message", path: "/mail", openReader: true},
	{name: "message-toggle", path: "/mail", openReader: true, darkToggle: true},
	{name: "message-row1", path: "/mail", openReader: true, row: 1},
	{name: "message-row2", path: "/mail", openReader: true, row: 2},
	{name: "search", path: "/mail/search?folder=INBOX&scope=all"},
	// search-results runs a real query, so the capture shows the stacked
	// results list rather than the criteria form's empty page: the shape ticket
	// 17 moved the results into is the subject lane and the window it takes.
	{name: "search-results", path: "/mail/search?folder=INBOX&subject=Fixture&scope=all"},
	{name: "compose", path: "/compose"},
	{name: "calendar", path: "/calendar"},
	{name: "calendar-week", path: "/calendar?view=week"},
	// The day and agenda views are the calendar's other two pages: the day view
	// is one measured column of 24 timed hours, and the agenda is a measured
	// column of lists, so both were invisible to a harness that photographed the
	// month grid and the week grid only.
	{name: "calendar-day", path: "/calendar?view=day"},
	{name: "calendar-agenda", path: "/calendar?view=agenda"},
	{name: "settings", path: "/settings"},
	{name: "contacts", path: "/contacts"},
	{name: "filters", path: "/filters"},
	{name: "compose-sent", path: "/compose", send: true},
	{name: "compose-reply", path: "/mail", reply: true},
	{name: "settings-confirm", path: "/settings", addIdentity: true, confirmSel: ".identity-delete", confirmWait: ".settings.confirm-delete"},
	{name: "contacts-confirm", path: "/contacts", addContact: true, editSel: ".contact-row button", confirmSel: ".contact-delete", confirmWait: ".contacts.confirm-delete"},
	{name: "filters-confirm", path: "/filters", addFilter: true, selectFirst: "#filters-script-select", confirmSel: ".filters-delete", confirmWait: ".filters.confirm-delete"},
}

type viewport struct {
	w, h int
	tag  string
}

// skipCapture marks a capture whose page rendered a one-state view the shot has
// no subject for — nothing is broken, there is simply nothing to photograph. A
// skipped page is reported and left out of the run's failures, so a page that
// cannot render in this environment does not turn the batch red.
type skipCapture struct{ why string }

func (s skipCapture) Error() string { return s.why }

// filtersState is what the /filters page shows before the script is
// interacted with: the editor and its delete link when a Sieve store answered,
// and the notice it rendered instead when none did.
type filtersState struct {
	Editor bool   `json:"editor"`
	Delete bool   `json:"delete"`
	Notice string `json:"notice"`
}

const filtersStateJS = `(() => ({
	editor: !!document.querySelector('#filters-content'),
	delete: !!document.querySelector('.filters-delete'),
	notice: ((document.querySelector('.filters-unavailable, .filters-error') || {}).textContent || '').trim(),
}))()`

// The widths the v1.7 acceptance names: desktop, phone, and 4K at 1.25
// scaling (3072×1728 CSS viewport). The 820×1180 "band" width is extra:
// it sits between the 48rem width query and the search grid's old ~900px
// floor, the range a review found overflowing before the form track was
// made shrinkable.
// The 2560×1440 "wide" viewport is the large display the geometry baseline
// measures (ticket 13) and the size the aerion-lessons visual passes are
// asked for, so a capture can be shown beside the numbers it is checked by.
var viewports = []viewport{
	{1440, 900, "desktop"},
	{390, 844, "phone"},
	{3072, 1728, "4k"},
	{820, 1180, "band"},
	{2560, 1440, "wide"},
}

func main() {
	baseFlag := flag.String("base", "", "app base URL (default WEBMAIL_SMOKE_BASE or "+appBase+")")
	outDir := flag.String("out", "shots", "output directory for PNGs")
	pagesFlag := flag.String("pages", "", "comma-separated subset of pages (default all)")
	flag.Parse()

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
		fmt.Fprintln(os.Stderr, "cannot load dev credentials:", err)
		os.Exit(2)
	}

	want := map[string]bool{}
	for _, p := range pages {
		want[p.name] = true
	}
	if *pagesFlag != "" {
		want = map[string]bool{}
		for _, n := range strings.Split(*pagesFlag, ",") {
			want[strings.TrimSpace(n)] = true
		}
	}

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "cannot create output dir:", err)
		os.Exit(2)
	}

	watchdog := time.AfterFunc(overallTime, func() {
		fmt.Fprintln(os.Stderr, "watchdog: shots exceeded overall time budget")
		os.Exit(4)
	})
	defer watchdog.Stop()

	// A failed capture is recorded and the run carries on: one broken page must
	// not cost every later image in the same batch. The exit code still reports
	// the failure once all images have been attempted.
	var files, failed []string
	for _, vp := range viewports {
		for _, scheme := range []string{"light", "dark"} {
			for _, p := range pages {
				if !want[p.name] {
					continue
				}
				name := fmt.Sprintf("%s-%dx%d-%s.png", p.name, vp.w, vp.h, scheme)
				dst := filepath.Join(*outDir, name)
				if err := capture(base, user, pass, p, vp, scheme, dst); err != nil {
					var skip skipCapture
					if errors.As(err, &skip) {
						fmt.Printf("SKIP %s: %v\n", name, err)
						continue
					}
					fmt.Fprintf(os.Stderr, "FAIL %s: %v\n", name, err)
					failed = append(failed, name)
					continue
				}
				files = append(files, name)
				fmt.Println("shot", name)
			}
		}
	}

	index := "# Captured screenshots\n\n"
	for _, f := range files {
		index += fmt.Sprintf("- ![%s](%s)\n", f, f)
	}
	if err := os.WriteFile(filepath.Join(*outDir, "index.md"), []byte(index), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "cannot write index:", err)
		os.Exit(2)
	}

	fmt.Printf("captured %d images, %d failed\n", len(files), len(failed))
	for _, f := range failed {
		fmt.Println("failed: " + f)
	}
	if len(failed) > 0 {
		os.Exit(3)
	}
}

// capture renders one page at one viewport/scheme into dst. A fresh browser
// is started per capture so media emulation and viewport cannot leak between
// shots; the cost is acceptable for a couple of dozen images.
func capture(base, user, pass string, p page, vp viewport, scheme, dst string) error {
	// A fresh browser per capture, so media emulation and viewport cannot leak
	// between shots; the cost is acceptable for a couple of dozen images.
	ctx, cancel := probe.Launch(vp.w, vp.h, 60*time.Second)
	defer cancel()

	// Emulate the colour scheme BEFORE any navigation so the first paint and
	// the color-scheme meta both resolve to it.
	steps := []chromedp.Action[chromedp.Void]{
		probe.SetColorScheme(scheme),
		chromedp.Navigate(base + p.path),
	}

	if p.anonymous {
		// The login page: make sure a stray session from the profile is gone
		// by first visiting /logout.
		steps = append([]chromedp.Action[chromedp.Void]{chromedp.Navigate(base + "/logout")}, steps...)
	} else {
		steps = append([]chromedp.Action[chromedp.Void]{chromedp.Navigate(base + "/logout"),
			chromedp.Navigate(base + "/login"),
			chromedp.WaitVisible(chromedp.CSS("#login input[name=username]")),
			chromedp.SendKeys(chromedp.CSS("#login input[name=username]"), user),
			chromedp.SendKeys(chromedp.CSS("#login input[name=password]"), pass),
			chromedp.Click(chromedp.CSS("#login button[type=submit]")),
			chromedp.WaitVisible(chromedp.CSS("#folder-list, .folder-list")),
		}, steps...)
	}

	if p.reply {
		// Open the newest message and reply, so the compose form renders in
		// the mail pane rather than as a whole page.
		steps = append(steps, ensureRowStep(),
			openReaderStep(p.row),
			chromedp.Sleep(500*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".message-reply")),
			chromedp.Click(chromedp.CSS(".message-reply")),
			chromedp.WaitVisible(chromedp.CSS("#compose-to")),
		)
	}

	if p.openReader {
		// Photograph the reader itself: row p.row opened into #mail-pane, settled
		// on the view's own headers. The return link the ticket 12 change leads
		// with is the first thing above them, so a shot that waits for the
		// headers contains it (or shows it is not painted at this width).
		steps = append(steps, ensureRowStep(),
			openReaderStep(p.row),
			chromedp.Sleep(500*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".message-headers")),
		)
		if p.darkToggle {
			steps = append(steps, darkToggleStep(), chromedp.Sleep(500*time.Millisecond))
		}
	}

	if p.addFilter {
		// The test account has no Sieve script: create a throwaway one so the
		// delete-confirmation flow can be captured. It is prefix-namespaced, so
		// an interrupted run leaves a row the smoke sweep removes.
		// The page renders its one-state notice instead of the editor when no
		// Sieve store is configured or the load failed, and then there is no
		// script to create and no delete link to click: the capture is skipped
		// here rather than waiting out the browser budget for a control that
		// will never render.
		steps = append(steps,
			chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
				st, err := chromedp.Run(ctx, chromedp.Evaluate[filtersState](filtersStateJS))
				if err != nil {
					return err
				}
				if st.Editor || st.Delete {
					return nil
				}
				return skipCapture{why: fmt.Sprintf("/filters rendered its one-state notice (editor=%v delete=%v): %q", st.Editor, st.Delete, st.Notice)}
			}),
			chromedp.WaitVisible(chromedp.CSS("#filters-content")),
			chromedp.SendKeys(chromedp.CSS("#filters-name"), shotsFilterName),
			chromedp.SendKeys(chromedp.CSS("#filters-content"), "require \"fileinto\";\nif header :contains \"subject\" \""+shotsFilterName+"\" { fileinto \"INBOX\"; }\n"),
			chromedp.Click(chromedp.CSS(".filters-save")),
			chromedp.Sleep(1500*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".filters-delete")),
		)
	}
	if p.selectFirst != "" {
		// Pick the first real option of a <select> and fire its change event
		// so the htmx-driven swap runs (filters script picker).
		selectJS := `(() => {
			const s = document.querySelector(` + "`" + p.selectFirst + "`" + `);
			if (!s) throw new Error('select not found: ` + p.selectFirst + `');
			for (const o of s.options) {
				if (o.value) { s.value = o.value; s.dispatchEvent(new Event('change', {bubbles: true})); return o.value; }
			}
			throw new Error('no selectable option in ` + p.selectFirst + `');
		})()`
		steps = append(steps, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := chromedp.Run(ctx, chromedp.Evaluate[any](selectJS))
			return err
		}))
	}

	if p.addContact {
		// The test address book may be empty: add a throwaway contact so the
		// edit/delete flow can be captured. Tolerates reruns: if a contact row
		// already exists (a previous probe run), the create is skipped. The row is
		// prefix-namespaced, so the smoke sweep can remove it.
		addContactJS := `(() => {
			if (document.querySelector('.contact-row')) return 'exists';
			const f = document.querySelector('#contact-form');
			if (!f) throw new Error('contact form not found');
			f.querySelector('#contact-name').value = '` + shotsContactName + `';
			f.querySelector('#contact-emails').value = '` + shotsContactEmail + `';
			f.requestSubmit();
			return 'submitted';
		})()`
		steps = append(steps,
			chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
				_, err := chromedp.Run(ctx, chromedp.Evaluate[any](addContactJS))
				return err
			}),
			chromedp.Sleep(600*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".contact-row")),
		)
	}

	if p.editSel != "" {
		// Select the first list item (contacts Edit) so the owning form and
		// its delete link render.
		steps = append(steps,
			chromedp.WaitVisible(chromedp.CSS(p.editSel)),
			chromedp.Click(chromedp.CSS(p.editSel)),
			chromedp.Sleep(300*time.Millisecond),
		)
	}

	if p.addIdentity {
		// The test account has no send-as identity: add a throwaway one so the
		// delete-confirmation flow can be captured. Tolerates reruns: if an
		// identity delete link already exists, the create is skipped.
		addIdentityJS := `(() => {
			if (document.querySelector('.identity-delete')) return 'exists';
			const f = document.querySelector('.identity-new');
			if (!f) throw new Error('identity form not found');
			f.querySelector('#identity-new-display-name').value = '` + shotsIdentityName + `';
			f.querySelector('#identity-new-address').value = '` + shotsIdentityName + `@example.test';
			f.requestSubmit();
			return 'submitted';
		})()`
		steps = append(steps,
			chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
				_, err := chromedp.Run(ctx, chromedp.Evaluate[any](addIdentityJS))
				return err
			}),
			chromedp.Sleep(600*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".identity-delete")),
		)
	}

	if p.confirmSel != "" {
		// Swap in the delete-confirmation fragment (htmx replaces the page's
		// root section) so the dialog-in-page can be captured.
		steps = append(steps,
			chromedp.WaitVisible(chromedp.CSS(p.confirmSel)),
			chromedp.Click(chromedp.CSS(p.confirmSel)),
			chromedp.WaitVisible(chromedp.CSS(p.confirmWait)),
			chromedp.Sleep(300*time.Millisecond),
		)
	}

	if p.send {
		// Drive a real send to the probe's own mailbox so the sent-completion
		// view renders (same shape as the smoke probe's COMPOSE-SEND check).
		steps = append(steps,
			chromedp.WaitVisible(chromedp.CSS("#compose-to")),
			chromedp.SendKeys(chromedp.CSS("#compose-to"), user),
			chromedp.SendKeys(chromedp.CSS("#compose-subject"), "shots sent-view probe "+time.Now().Format("150405")),
			chromedp.SendKeys(chromedp.CSS("#compose-body"), "screenshot probe; safe to ignore"),
			chromedp.Click(chromedp.CSS(`#compose button[formaction="/compose/send"]`)),
			chromedp.WaitVisible(chromedp.CSS("#compose-sent")),
		)
	}

	steps = append(steps,
		chromedp.Sleep(500*time.Millisecond), // fonts/images settle
	)

	if err := chromedp.Do(ctx, steps...); err != nil {
		return err
	}

	// Report document overflow next to every capture, at the nominal viewport:
	// scrollWidth beyond the viewport means the page scrolls horizontally, which
	// the grammar forbids. It is read before the expansion below, so the number
	// describes the viewport the grammar is declared at.
	m, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]any](`(() => ({
		scrollWidth: document.documentElement.scrollWidth,
		innerWidth: window.innerWidth,
	}))()`))
	if err == nil {
		sw, _ := m["scrollWidth"].(float64)
		iw, _ := m["innerWidth"].(float64)
		overflow := sw - iw
		note := "no horizontal overflow"
		if overflow > 0.5 {
			note = fmt.Sprintf("HORIZONTAL OVERFLOW: scrollWidth %v > viewport %v", sw, iw)
		}
		fmt.Printf("     %s\n", note)
	}

	// The reader's return affordances, reported beside the capture: a shot shows
	// whether a link was painted, this line names which one and where, so a
	// reader of the run does not have to squint at the PNG to tell the leading
	// link (below 48rem) from the foot one (every width).
	if p.openReader {
		st, err := chromedp.Run(ctx, chromedp.Evaluate[readerLinks](readerLinksJS))
		if err != nil {
			return err
		}
		fmt.Printf("     return links at %dx%d: leading %s; headers y=%v; leading precedes headers=%v; foot %s\n",
			vp.w, vp.h, st.Top, st.HeadersTop, st.Precedes, st.Foot)

		// The dark-mail state beside the capture, so a reader of the run can
		// tell a message the filter left alone from one it darkened without
		// opening the PNG.
		dm, derr := chromedp.Run(ctx, chromedp.Evaluate[darkMailState](darkMailStateJS))
		if derr == nil {
			fmt.Printf("     dark-mail at %dx%d: frame marked=%v; control %q -> %q; url %s\n",
				vp.w, vp.h, dm.Marked, dm.Label, dm.Href, dm.URL)
		}
	}

	// A full-page capture needs the layout viewport to be as tall as the
	// document. `.app-footer` is `position: sticky; bottom: 0`, so with the
	// viewport left at vp.H Chrome paints it stuck at y = vp.H — across the
	// middle of every page taller than the window — and a reader of the PNG
	// cannot tell a footer from a section. Expanding the emulated viewport to
	// the document height puts the footer at the page's foot, where the page
	// draws it.
	if err := expandToDocument(ctx, vp); err != nil {
		return err
	}

	buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
	if err != nil {
		return err
	}

	// Restore the nominal viewport, so anything measured after a capture reads
	// the window the grammar is declared at rather than the expanded one.
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(int64(vp.w), int64(vp.h))); err != nil {
		return err
	}

	return os.WriteFile(dst, buf, 0o644)
}

// readerLinks is what the reader reports about its two return affordances: how
// each one is painted (display plus box height), where the headers start, and
// whether the leading link really precedes them in the document.
type readerLinks struct {
	Top        string  `json:"top"`
	Foot       string  `json:"foot"`
	HeadersTop float64 `json:"headersTop"`
	Precedes   bool    `json:"precedes"`
}

const readerLinksJS = `(() => {
	const painted = el => {
		if (!el) return 'absent';
		const s = getComputedStyle(el);
		const r = el.getBoundingClientRect();
		return s.display + ' ' + Math.round(r.width) + 'x' + Math.round(r.height) + 'px at y=' + Math.round(r.top + window.scrollY);
	};
	const top = document.querySelector('.message-back-top');
	const foot = document.querySelector('.message-nav .message-back');
	const headers = document.querySelector('.message-headers');
	const headerTop = headers ? headers.getBoundingClientRect().top + window.scrollY : -1;
	return {
		top: painted(top),
		foot: painted(foot),
		headersTop: Math.round(headerTop),
		precedes: !!(top && headers && (top.getBoundingClientRect().top + window.scrollY) < headerTop),
	};
})()`

// pinHeightsJS freezes the boxes the sheet sizes in viewport units at the size
// the nominal viewport gives them, then reports the document height. Without the
// pin the expansion would feed itself: compose's message box is floored at 40vh
// and the reader's HTML body is 70vh, so a taller capture viewport makes a
// taller page, and the shot would show a message box two-thirds taller than the
// one a reader at vp.H is given.
const pinHeightsJS = `(() => {
	for (const el of document.querySelectorAll('.compose textarea, .message-body.message-html')) {
		el.style.height = el.getBoundingClientRect().height + 'px';
		el.style.minHeight = '0';
	}
	return Math.max(document.documentElement.scrollHeight, document.body.scrollHeight);
})()`

// expandToDocument grows the emulated viewport to the document's height so the
// sticky footer lands at the foot of the full-page capture. The height is read
// after the vh-sized boxes are pinned, so one pass is enough; the re-read only
// reports a page that grew anyway, and it does not retry, because a loop here
// would chase a number rather than photograph the page.
func expandToDocument(ctx context.Context, vp viewport) error {
	docH, err := chromedp.Run(ctx, chromedp.Evaluate[float64](pinHeightsJS))
	if err != nil {
		return err
	}
	if docH <= float64(vp.h) {
		return nil
	}
	if err := chromedp.Do(ctx, chromedp.EmulateViewport(int64(vp.w), int64(docH))); err != nil {
		return err
	}
	if err := chromedp.Do(ctx, chromedp.Sleep(100*time.Millisecond)); err != nil {
		return err
	}
	grown, err := chromedp.Run(ctx, chromedp.Evaluate[float64](
		`Math.max(document.documentElement.scrollHeight, document.body.scrollHeight)`))
	if err != nil {
		return err
	}
	if grown > docH+1 {
		fmt.Printf("     note: document grew from %v to %v px when the viewport expanded\n", docH, grown)
	}
	return nil
}

// readerState is what the reply interaction observes before it acts: the row's
// own href, how many rows exist, how many htmx has attached its click trigger
// to, and whether the reader has rendered into the pane.
type readerState struct {
	Href    string `json:"href"`
	Links   int    `json:"links"`
	Powered int    `json:"powered"`
	Reader  bool   `json:"reader"`
	Pane    int    `json:"pane"`
	Ready   string `json:"ready"`
	Htmx    bool   `json:"htmx"`
}

// readerStateJS reports the list's state, for the row the capture will open.
// htmx 4 marks every element whose trigger it has attached with
// data-htmx-powered, so a row that carries it is one whose click will issue a
// request rather than fall through to a plain navigation.
func readerStateJS(row int) string {
	return fmt.Sprintf(`(() => ({
	href: (document.querySelectorAll('.message-link')[%d]?.getAttribute('href')) || '',
	links: document.querySelectorAll('.message-link').length,
	powered: document.querySelectorAll('.message-link[data-htmx-powered]').length,
	reader: !!document.querySelector('.message-reply'),
	pane: document.querySelector('#mail-pane')?.innerHTML.length || 0,
	ready: document.readyState,
	htmx: !!window.htmx,
}))()`, row)
}

// clickReaderJS clicks message row `row` from inside the page. chromedp.Click
// synthesises a mouse event from the node's box model, and for a tight inline
// box like .message-link that event lands just outside the anchor — measured
// at 1px left and 2px above its top-left corner, on the row's
// .message-subject span, which matches no trigger and follows no href, so the
// reader never opened and the wait for .message-reply ran out the whole 60s
// capture budget. Dispatching from the page targets the anchor itself.
func clickReaderJS(row int) string {
	return fmt.Sprintf(`(() => {
	const link = document.querySelectorAll('.message-link[data-htmx-powered]')[%d] || document.querySelectorAll('.message-link')[%d];
	if (!link) return '';
	const href = link.getAttribute('href') || '';
	link.click();
	return href;
})()`, row, row)
}

// ensureRowStep makes sure the list has a row to open. A freshly delivered
// probe message can take a moment to reach the cached list, so it reloads a few
// times while no row is present rather than waiting out the capture budget on a
// list that rendered empty.
// darkMailState is the reader's dark-mail evidence (ticket 18): whether the
// frame document carries the marker that arms the filter, what the
// per-message control says, and the URL the reader is showing. The frame has an
// opaque origin, so the marker is read from the iframe's srcdoc attribute —
// the document the app handed the frame — rather than from inside it.
type darkMailState struct {
	Marked bool   `json:"marked"`
	Label  string `json:"label"`
	Href   string `json:"href"`
	URL    string `json:"url"`
}

const darkMailStateJS = `(() => {
	const frame = document.querySelector('iframe.message-body');
	// The marker is an attribute on the frame document's root element. It cannot
	// be a plain substring test on the srcdoc: the inlined stylesheet carries
	// the selector html[data-dark-mail] in every frame, marked or not.
	const doc = frame ? (frame.getAttribute('srcdoc') || '') : '';
	return {
		marked: /<html[^>]*\bdata-dark-mail\b/.test(doc),
		label: (document.querySelector('.message-dark-toggle')?.textContent || '').trim(),
		href: document.querySelector('.message-dark-toggle')?.getAttribute('href') || '',
		url: location.pathname + location.search,
	};
})()`

// darkToggleStep clicks the per-message dark-mail control and waits for the
// pane to re-render, which it reports by the control's label changing. It
// fails when the message offers no control, so a capture cannot silently claim
// the override was exercised on a plain-text message.
func darkToggleStep() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		before, err := chromedp.Run(ctx, chromedp.Evaluate[darkMailState](darkMailStateJS))
		if err != nil {
			return err
		}
		if before.Label == "" {
			return errors.New("the reader has no .message-dark-toggle: the message has no frame body")
		}
		clicked, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
	const el = document.querySelector('.message-dark-toggle');
	if (!el) return false;
	el.click();
	return true;
})()`))
		if err != nil {
			return err
		}
		if !clicked {
			return errors.New("the dark-mail control disappeared before it could be clicked")
		}
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			after, err := chromedp.Run(ctx, chromedp.Evaluate[darkMailState](darkMailStateJS))
			if err != nil {
				return err
			}
			if after.Label != before.Label {
				fmt.Printf("     dark-mail toggle at %s: %q -> %q; frame marked %v -> %v; url %s\n",
					before.URL, before.Label, after.Label, before.Marked, after.Marked, after.URL)
				return nil
			}
			if err := chromedp.Do(ctx, chromedp.Sleep(200*time.Millisecond)); err != nil {
				return err
			}
		}
		return fmt.Errorf("the dark-mail control did not re-render the reader (label still %q, href %q)", before.Label, before.Href)
	})
}

func ensureRowStep() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		for range 6 {
			found, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!!document.querySelector('.message-link')`))
			if err != nil {
				return err
			}
			if found {
				return nil
			}
			if err := chromedp.Do(ctx, chromedp.Reload()); err != nil {
				return err
			}
			if err := chromedp.Do(ctx, chromedp.Sleep(2*time.Second)); err != nil {
				return err
			}
		}
		return errors.New("no message row appeared in /mail after reloads")
	})
}

// openReaderStep opens the message at list index row into #mail-pane. It
// clicks at most three times, waiting for the reader between attempts, and its
// error names the state it last saw so a failure says more than "context
// deadline exceeded".
func openReaderStep(row int) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		var last readerState
		clicks := 0
		deadline := time.Now().Add(20 * time.Second)
		for {
			st, err := chromedp.Run(ctx, chromedp.Evaluate[readerState](readerStateJS(row)))
			if err != nil {
				return err
			}
			last = st
			if st.Reader {
				return nil
			}
			if st.Links > 0 && clicks < 3 {
				clicks++
				href, err := chromedp.Run(ctx, chromedp.Evaluate[string](clickReaderJS(row)))
				if err != nil {
					return err
				}
				fmt.Printf("     reader: click %d on %q (readyState=%s htmx=%v links=%d powered=%d pane=%d)\n",
					clicks, href, st.Ready, st.Htmx, st.Links, st.Powered, st.Pane)
				if found, err := waitForReader(ctx, 6*time.Second); err != nil {
					return err
				} else if found {
					return nil
				}
				continue
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("reader did not open: clicks=%d readyState=%s htmx=%v links=%d powered=%d pane=%d href=%q",
					clicks, last.Ready, last.Htmx, last.Links, last.Powered, last.Pane, last.Href)
			}
			if err := chromedp.Do(ctx, chromedp.Sleep(250*time.Millisecond)); err != nil {
				return err
			}
		}
	})
}

// waitForReader polls for the reader's own action row until the budget runs
// out, and reports whether it appeared.
func waitForReader(ctx context.Context, budget time.Duration) (bool, error) {
	deadline := time.Now().Add(budget)
	for {
		open, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`!!document.querySelector('.message-reply')`))
		if err != nil {
			return false, err
		}
		if open {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		if err := chromedp.Do(ctx, chromedp.Sleep(200*time.Millisecond)); err != nil {
			return false, err
		}
	}
}
