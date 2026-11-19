// Command shots captures full-page PNG screenshots of the app's main
// surfaces for visual review. It is an agent-run, on-demand diagnostic like
// its siblings smoke and diag: deliberately not wired into go test or CI.
//
// It addresses the app at WEBMAIL_SMOKE_BASE (default http://127.0.0.1:8080),
// logs in with the test credentials from /home/claude/webmail-dev/dev.env,
// and renders each surface at the widths the v1.7 grammar acceptance names
// (1440×900, 390×844, 3072×1728) in both colour schemes (the app follows
// prefers-color-scheme; the media feature is emulated per pass).
//
// Usage:
//
//	go run ./cmd/shots [-out DIR] [-base URL] [-pages login,mail,compose,...]
//
// Pages: login mail compose calendar settings contacts filters.
// Each capture is written as DIR/<page>-<width>x<height>-<scheme>.png, plus
// a DIR/index.md listing them. The login page is captured before signing in;
// every other page is captured with a session, one browser context per
// (width, scheme) pass.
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

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
)

const (
	appBase     = "http://127.0.0.1:8080"
	appBaseEnv  = "WEBMAIL_SMOKE_BASE"
	chromePath  = "/home/claude/.cache/chrome-headless-shell/chrome-headless-shell-linux64/chrome-headless-shell"
	devEnvPath  = "/home/claude/webmail-dev/dev.env"
	overallTime = 300 * time.Second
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
}

var pages = []page{
	{name: "login", path: "/login", anonymous: true},
	{name: "mail", path: "/mail"},
	{name: "search", path: "/mail/search?folder=INBOX&scope=all"},
	{name: "compose", path: "/compose"},
	{name: "calendar", path: "/calendar"},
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

// The widths the v1.7 acceptance names: desktop, phone, and 4K at 1.25
// scaling (3072×1728 CSS viewport). The 820×1180 "band" width is extra:
// it sits between the 48rem width query and the search grid's old ~900px
// floor, the range a review found overflowing before the form track was
// made shrinkable.
var viewports = []viewport{
	{1440, 900, "desktop"},
	{390, 844, "phone"},
	{3072, 1728, "4k"},
	{820, 1180, "band"},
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

	env, err := loadDevEnv(devEnvPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cannot load dev credentials:", err)
		os.Exit(2)
	}
	user, pass := env["WEBMAIL_TEST1_USER"], env["WEBMAIL_TEST1_PASS"]
	if user == "" || pass == "" {
		fmt.Fprintln(os.Stderr, "WEBMAIL_TEST1_USER/PASS missing from", devEnvPath)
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
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.NoSandbox,
		chromedp.DisableGPU,
		chromedp.Flag("headless", false),
		chromedp.WindowSize(vp.w, vp.h),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer allocCancel()

	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()
	ctx, cancel = context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	// Emulate the colour scheme BEFORE any navigation so the first paint and
	// the color-scheme meta both resolve to it. The emulation domain needs the
	// tab, so it runs as a first step on the already-navigated blank tab.
	media := "light"
	if scheme == "dark" {
		media = "dark"
	}
	setScheme := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := chromedp.Call(ctx, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
			Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: media}},
		})
		return err
	})

	steps := []chromedp.Action[chromedp.Void]{
		setScheme,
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
		// the mail pane rather than as a whole page. A freshly delivered probe
		// message can take a moment to reach the cached list, so reload a few
		// times while no row is present.
		steps = append(steps, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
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
		}),
			openReaderStep(),
			chromedp.Sleep(500*time.Millisecond),
			chromedp.WaitVisible(chromedp.CSS(".message-reply")),
			chromedp.Click(chromedp.CSS(".message-reply")),
			chromedp.WaitVisible(chromedp.CSS("#compose-to")),
		)
	}

	if p.addFilter {
		// The test account has no Sieve script: create a throwaway one so the
		// delete-confirmation flow can be captured (safe to delete or ignore).
		steps = append(steps,
			chromedp.WaitVisible(chromedp.CSS("#filters-content")),
			chromedp.SendKeys(chromedp.CSS("#filters-name"), "shots-probe"),
			chromedp.SendKeys(chromedp.CSS("#filters-content"), "require \"fileinto\";\nif header :contains \"subject\" \"shots-probe\" { fileinto \"INBOX\"; }\n"),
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
		// already exists (a previous probe run), the create is skipped.
		addContactJS := `(() => {
			if (document.querySelector('.contact-row')) return 'exists';
			const f = document.querySelector('#contact-form');
			if (!f) throw new Error('contact form not found');
			f.querySelector('#contact-name').value = 'Shots Probe';
			f.querySelector('#contact-emails').value = 'shots-probe@example.test';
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
			f.querySelector('#identity-new-display-name').value = 'shots probe';
			f.querySelector('#identity-new-address').value = 'shots-probe@example.test';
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

	buf, err := chromedp.Run(ctx, chromedp.FullScreenshot(100))
	if err != nil {
		return err
	}

	// Report document overflow next to every capture: scrollWidth beyond the
	// viewport means the page scrolls horizontally, which the grammar forbids.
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

	return os.WriteFile(dst, buf, 0o644)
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

// readerStateJS reports the list's state. htmx 4 marks every element whose
// trigger it has attached with data-htmx-powered, so a row that carries it is
// one whose click will issue a request rather than fall through to a plain
// navigation.
const readerStateJS = `(() => ({
	href: (document.querySelector('.message-link')?.getAttribute('href')) || '',
	links: document.querySelectorAll('.message-link').length,
	powered: document.querySelectorAll('.message-link[data-htmx-powered]').length,
	reader: !!document.querySelector('.message-reply'),
	pane: document.querySelector('#mail-pane')?.innerHTML.length || 0,
	ready: document.readyState,
	htmx: !!window.htmx,
}))()`

// clickReaderJS clicks a message row from inside the page. chromedp.Click
// synthesises a mouse event from the node's box model, and for a tight inline
// box like .message-link that event lands just outside the anchor — measured
// at 1px left and 2px above its top-left corner, on the row's
// .message-subject span, which matches no trigger and follows no href, so the
// reader never opened and the wait for .message-reply ran out the whole 60s
// capture budget. Dispatching from the page targets the anchor itself.
const clickReaderJS = `(() => {
	const link = document.querySelector('.message-link[data-htmx-powered]') || document.querySelector('.message-link');
	if (!link) return '';
	const href = link.getAttribute('href') || '';
	link.click();
	return href;
})()`

// openReaderStep opens the newest message in the list into #mail-pane. It
// clicks at most three times, waiting for the reader between attempts, and its
// error names the state it last saw so a failure says more than "context
// deadline exceeded".
func openReaderStep() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		var last readerState
		clicks := 0
		deadline := time.Now().Add(20 * time.Second)
		for {
			st, err := chromedp.Run(ctx, chromedp.Evaluate[readerState](readerStateJS))
			if err != nil {
				return err
			}
			last = st
			if st.Reader {
				return nil
			}
			if st.Links > 0 && clicks < 3 {
				clicks++
				href, err := chromedp.Run(ctx, chromedp.Evaluate[string](clickReaderJS))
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

// loadDevEnv parses the source-style dev.env into a key/value map. Values are
// never printed.
func loadDevEnv(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	vals := map[string]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
	}
	if len(vals) == 0 {
		return nil, errors.New("no key/value lines found")
	}
	return vals, nil
}
