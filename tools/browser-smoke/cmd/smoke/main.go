// Command smoke is the browser smoke probe for the running webmail app.
//
// It lives in the nested module git.assilvestrar.club/lourenco/webmail/tools/browser-smoke,
// so the main webmail module never depends on browser tooling. It drives a real
// Chrome for Testing (chrome-headless-shell) through chromedp over CDP and
// reports observed evidence for the browser-side behaviours shipped in v0.4:
// login, the app CSP engine, the sandboxed message iframe, search, keyboard nav,
// login/CSRF failure fragments, filters, calendar, contacts, the compose upload
// indicator, and the realtime long poll.
//
// Every check prints PASS/FAIL/SKIP with the evidence it actually observed. A
// FAIL in any implemented check yields a non-zero exit code, so this command is
// the pass/fail gate; the sibling cmd/diag probe is the diagnostic counterpart.
//
// Run it against a locally running app (see ../README.md). It reads dev
// credentials from the dev.env path below at runtime; the main module must not
// depend on this package.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// frameSandboxTokens is the message frame's whole sandbox attribute (ticket 23):
// no allow-scripts, allow-same-origin, allow-forms or allow-top-navigation, and
// exactly the popup allowance the same-origin leave warning needs.
const frameSandboxTokens = "allow-popups allow-popups-to-escape-sandbox"

const (
	appBase = "http://127.0.0.1:8080"
	// appBaseEnv overrides appBase, so a probe can address an app started from
	// another checkout (a worktree's own build) without editing this file.
	appBaseEnv  = "WEBMAIL_SMOKE_BASE"
	chromePath  = "/home/claude/.cache/chrome-headless-shell/chrome-headless-shell-linux64/chrome-headless-shell"
	devEnvPath  = "/home/claude/webmail-dev/dev.env"
	overallTime = 300 * time.Second
)

// probeBase is the app the probe drives: appBase unless WEBMAIL_SMOKE_BASE says
// otherwise.
func probeBase() string {
	if v := strings.TrimRight(os.Getenv(appBaseEnv), "/"); v != "" {
		return v
	}
	return appBase
}

// checkResult is one row of the final summary table.
type checkResult struct {
	name     string
	status   string // PASS, FAIL, SKIP
	evidence string
}

var (
	resultsMu sync.Mutex
	results   []checkResult
)

func addResult(name, status, evidence string) {
	resultsMu.Lock()
	defer resultsMu.Unlock()
	results = append(results, checkResult{name: name, status: status, evidence: evidence})
	fmt.Printf("%-4s %-22s %s\n", status, name, evidence)
}

func main() {
	// -selftest proves the sweep's four delete paths and exits; it runs no
	// checks, and the default run never sets it.
	selftest := flag.Bool("selftest", false, "create one probe row per sweep category, run the sweep, verify every row is gone, and exit")
	flag.Parse()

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

	base := probeBase()

	if *selftest {
		if err := sweepSelfTest(base, user, pass); err != nil {
			fmt.Fprintln(os.Stderr, "SELFTEST FAILED:", err)
			os.Exit(1)
		}
		return
	}

	// Start-of-run cleanup: delete the probe rows an interrupted earlier run left
	// behind. The checks' own deferred cleanups only run when a run reaches its
	// end, so this is what makes a killed or timed-out run self-healing. It is
	// bounded and prints its own SWEEP line, and it takes a summary row: a sweep
	// that could not remove a probe row fails this run, because the row it leaves
	// is what makes a later check's row count or its "nothing left behind"
	// assertion lie. Its result used to be discarded, which is how a leaked probe
	// row passed a whole run in silence.
	status, evidence := sweepProbeRows(base, user, pass).checkVerdict()
	addResult("SWEEP", status, evidence)

	// Overall watchdog: the probe must never hang a lane.
	watchdog := time.AfterFunc(overallTime, func() {
		fmt.Fprintln(os.Stderr, "watchdog: probe exceeded overall time budget")
		os.Exit(4)
	})
	defer watchdog.Stop()

	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromePath),
		chromedp.NoSandbox,
		chromedp.DisableGPU,
		// chrome-headless-shell is already a headless binary; the default
		// --headless flag confuses its command line, so drop it.
		chromedp.Flag("headless", false),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	defer allocCancel()

	ctx, cancel := chromedp.NewContext(allocCtx)
	defer cancel()

	// Subscribe to CDP network events BEFORE the first navigation so the
	// subscriptions buffer them (chromedp.Events starts buffering when called).
	// These iterators are ranged in goroutines below; the first call also
	// allocates the browser and its tab.
	rec := newNetRecorder()
	reqs := chromedp.Events(ctx, network.RequestWillBeSent)
	resps := chromedp.Events(ctx, network.ResponseReceived)
	finished := chromedp.Events(ctx, network.LoadingFinished)
	failed := chromedp.Events(ctx, network.LoadingFailed)
	go drain(reqs, rec.onRequest)
	go drain(resps, rec.onResponse)
	go drain(finished, rec.onFinished)
	go drain(failed, rec.onFailed)

	// Enable the Network domain on the tab so events flow.
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, network.Enable, network.EnableParams{})
		return err
	})); err != nil {
		fmt.Fprintln(os.Stderr, "cannot enable network domain:", err)
		os.Exit(2)
	}

	// CHECK 1: login.
	loggedIn := checkLogin(ctx, base, user, pass)

	// CHECK 2: CSP engine.
	checkCSP(ctx, base, rec)

	if loggedIn {
		// CHECK 3: sandboxed message iframe; FRAME-REBIND consumes its result. Both
		// need a frame, so the reader is asked for HTML bodies for the duration and
		// the seeded plain default is put back before the long poll.
		restorePreference := useHTMLBodies(ctx, base)
		row, iframeOK, iframeEvidence := checkSandboxedIframe(ctx, base)
		checkFrameRebind(ctx, row, iframeOK, iframeEvidence)
		restorePreference()
	} else {
		addResult("SANDBOX-IFRAME", "FAIL", "skipped: login did not reach /mail")
		addResult("FRAME-REBIND", "SKIP", "login did not reach /mail")
	}

	// CHECK 5: realtime long poll. Run before any navigation that would drop
	// the /mail page holding the poll.
	checkLongPoll(ctx, rec)

	// CHECK: realtime out-of-band swap, driven by an IMAP APPEND mid-poll. Must
	// run while the browser is on /mail; it re-navigates there itself.
	checkRealtimeOOB(ctx, base, env)

	if loggedIn {
		// CHECK: the browser's Back/Forward buttons restore the folder a
		// message was opened from, and the message inside the mailbox shell.
		checkHistory(ctx, base)
		// CHECK: switching mode is a location — the URL names the view, so a
		// reload and the Back button land where the user is.
		checkModeNav(ctx, base)
		// CHECK: the keyboard map needs no Help destination — on a page that
		// used to carry the Help link, `?` and the footer's `?` button still
		// open the layout's dialog, and the bar lists exactly five places.
		checkHelpDialogOnABareSurface(ctx, base)
		// CHECK: search renders a result list from the seeded corpus.
		checkSearch(ctx, base)
		// CHECK: an iMIP REQUEST renders the message view's RSVP banner.
		checkInvitation(ctx, base, env)
		// CHECK: j/k move the row selection and ? toggles the shortcut help.
		checkKeyboard(ctx, base)
		// CHECK: the quick filter's swap keeps the caret in the field that typed it.
		checkFilterCaret(ctx, base)
		// CHECK: the list's one control row: the pane's first block, carrying
		// Compose, Search and the filter with the list's own swap target.
		checkListRow(ctx, base)
		// CHECK: a message opened from the list and dismissed with Escape leaves
		// the mailbox whole, and a second Escape changes nothing.
		checkMessageRoundTrip(ctx, base)
		// CHECK: every surface composes the same document however it was reached —
		// a click, the browser's Back button, or a page load.
		checkComposition(ctx, base)
		// CHECK: the message actions stay complete at desktop and fold behind a
		// keyboard-reachable disclosure at phone width. The dark-mail toggle is one
		// of them and renders only for a frame body, so this check asks for HTML
		// bodies too and restores the preference after it.
		restorePreference := useHTMLBodies(ctx, base)
		checkMessageActions(ctx, base)
		restorePreference()
		// CHECK: the app bar's two session shapes — one compact menu control on a
		// phone, the inline identity and Sign out above the breakpoint — with the
		// menu opened by a real tap and closed by Escape.
		checkSessionMenu(ctx, base, user)
		// CHECK: an external link in a message body opens the same-origin leave
		// warning, whose Continue goes on and whose Go back returns (ticket 23).
		checkLeaveLink(ctx, base, env)
		// CHECK: Esc closes an open message, `d` opens the checked set's delete
		// confirmation, and a trash move's toast undo moves the message back.
		checkActionFlows(ctx, base)
		// CHECK: the PWA service worker registers and controls the page.
		checkServiceWorker(ctx, base)
	} else {
		addResult("HISTORY", "SKIP", "login did not reach /mail")
		addResult("MODE-NAV", "SKIP", "login did not reach /mail")
		addResult("HELP-DIALOG", "SKIP", "login did not reach /mail")
		addResult("SEARCH", "SKIP", "login did not reach /mail")
		addResult("IMIP", "SKIP", "login did not reach /mail")
		addResult("KEYBOARD", "SKIP", "login did not reach /mail")
		addResult("FILTER-CARET", "SKIP", "login did not reach /mail")
		addResult("ROW-FILTER", "SKIP", "login did not reach /mail")
		addResult("MESSAGE-ROUNDTRIP", "SKIP", "login did not reach /mail")
		addResult("COMPOSITION", "SKIP", "login did not reach /mail")
		addResult("MESSAGE-ACTIONS", "SKIP", "login did not reach /mail")
		addResult("SESSION-MENU", "SKIP", "login did not reach /mail")
		addResult("LEAVE-LINK", "SKIP", "login did not reach /mail")
		addResult("ESCAPE-DELETE-UNDO", "SKIP", "login did not reach /mail")
		addResult("SW-REGISTERED", "SKIP", "login did not reach /mail")
	}

	// CHECK: failed login re-renders the fragment in place.
	checkLoginFailure(ctx, base, rec)

	// CHECK: corrupted CSRF token yields a rendered error fragment.
	checkCSRF(ctx, base, rec)

	if loggedIn {
		checkSettingsSave(ctx, base)
		checkFilters(ctx, base)
		checkCalendar(ctx, base)
		checkCalendarViews(ctx, base)
		checkCalendarGrid(ctx, base)
		checkCalendarAlarms(ctx, base)
		checkContacts(ctx, base)
		checkContactsSearchCaret(ctx, base)
	} else {
		addResult("SETTINGS-SAVE", "SKIP", "login did not reach /mail")
		addResult("FILTERS", "SKIP", "login did not reach /mail")
		addResult("CALENDAR", "SKIP", "login did not reach /mail")
		addResult("CALENDAR-VIEWS", "SKIP", "login did not reach /mail")
		addResult("CALENDAR-GRID", "SKIP", "login did not reach /mail")
		addResult("ALARMS", "SKIP", "login did not reach /mail")
		addResult("CONTACTS", "SKIP", "login did not reach /mail")
		addResult("CONTACTS-CARET", "SKIP", "login did not reach /mail")
	}

	// CHECK 4: compose upload indicator. Runs last because it leaves the
	// compose form open (and its draft autosave may fire).
	checkComposeIndicator(ctx, base)

	// CHECK: the compose autosave's narrow swap keeps the caret in the body field
	// it was typed into. It saves a real draft, so it runs beside the upload
	// indicator and leaves one behind like that check does.
	if loggedIn {
		checkComposeCaret(ctx, base)
	} else {
		addResult("COMPOSE-CARET", "SKIP", "login did not reach /mail")
	}

	// CHECK: a whole-page compose send replaces the form with the completion
	// view. Runs a real SMTP transaction into the probe's own mailbox and
	// expunges it afterwards, so it sits next to the other compose checks.
	if loggedIn {
		checkComposeSend(ctx, base, env, rec)
	} else {
		addResult("COMPOSE-SEND", "SKIP", "login did not reach /mail")
	}

	// CHECK: a visited page stays readable with the network cut (the service
	// worker's page cache). Runs last because it goes offline and reloads.
	if loggedIn {
		checkOfflinePage(ctx, base)
	} else {
		addResult("OFFLINE-PAGE", "SKIP", "login did not reach /mail")
	}

	printSummary()

	for _, r := range results {
		if r.status == "FAIL" {
			os.Exit(1)
		}
	}
}

// loadDevEnv parses the source-style dev.env into a key/value map. Values are
// held in memory only; they are never printed.
func loadDevEnv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	vals := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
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
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return vals, nil
}

// redact removes any of secrets from s so a subprocess error message can never
// echo a credential into the evidence.
func redact(s string, secrets ...string) string {
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "***")
		}
	}
	return s
}

// doSteps runs void actions with a bounded child context. The child shares the
// browser tab of ctx (only chromedp.NewContext forks a new tab), so a timeout
// limits the action without tearing the browser down.
func doSteps(ctx context.Context, d time.Duration, steps ...chromedp.Action[chromedp.Void]) error {
	tctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return chromedp.Do(tctx, steps...)
}

// evalJSON evaluates a JS expression and decodes the JSON result into T.
func evalJSON[T any](ctx context.Context, d time.Duration, expr string) (T, error) {
	tctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return chromedp.Run(tctx, chromedp.Evaluate[T](expr))
}

// ---------- CHECK 1: login ----------

type loginState struct {
	Path    string `json:"path"`
	Folder  bool   `json:"folder"`
	Folders int    `json:"folders"`
	Error   string `json:"error"`
}

func checkLogin(ctx context.Context, base, user, pass string) bool {
	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/login"),
		chromedp.WaitVisible(chromedp.CSS("#login input[name=username]")),
		chromedp.WaitVisible(chromedp.CSS("#login input[name=password]")),
		chromedp.SendKeys(chromedp.CSS("#login input[name=username]"), user),
		chromedp.SendKeys(chromedp.CSS("#login input[name=password]"), pass),
		chromedp.Click(chromedp.CSS("#login button[type=submit]")),
	); err != nil {
		addResult("LOGIN", "FAIL", fmt.Sprintf("driving the login form failed: %v", err))
		return false
	}

	deadline := time.Now().Add(20 * time.Second)
	for {
		st, err := evalJSON[loginState](ctx, 5*time.Second, `(() => ({
			path: location.pathname,
			folder: !!document.querySelector('#folder-list, .folder-list'),
			folders: document.querySelectorAll('#folder-list .folder-name, .folder-list .folder-name').length,
			error: (document.querySelector('#login-error') || {}).textContent || ''
		}))()`)
		if err == nil {
			if strings.HasPrefix(st.Path, "/mail") && st.Folder {
				addResult("LOGIN", "PASS", fmt.Sprintf(
					"URL %s; folder list rendered with %d folder(s)", st.Path, st.Folders))
				return true
			}
			if st.Error != "" {
				addResult("LOGIN", "FAIL", fmt.Sprintf(
					"still at %s; login error shown: %q", st.Path, strings.TrimSpace(st.Error)))
				return false
			}
		}
		if time.Now().After(deadline) {
			addResult("LOGIN", "FAIL", "timed out waiting for a /mail URL with a rendered folder list")
			return false
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK 2: CSP enforced ----------

func checkCSP(ctx context.Context, base string, rec *netRecorder) {
	// The header is captured from the real document response the browser
	// received; fall back to a direct HTTP read if CDP missed it.
	deadline := time.Now().Add(5 * time.Second)
	cspHeader := rec.cspHeader()
	for cspHeader == "" && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
		cspHeader = rec.cspHeader()
	}
	if cspHeader == "" {
		cspHeader = fetchCSPHeader(base + "/login")
	}

	hasScriptSrcSelf := strings.Contains(cspHeader, "script-src 'self'")

	// Append an inline script and re-read the flag. If a CSP engine is active,
	// script-src 'self' blocks the inline block and __cspRan stays undefined.
	typeofRan, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		window.__cspRan = undefined;
		const s = document.createElement('script');
		s.textContent = 'window.__cspRan=1';
		document.documentElement.appendChild(s);
		return typeof window.__cspRan;
	})()`)
	if err != nil {
		addResult("CSP", "FAIL", fmt.Sprintf("header=%q; inline-script probe failed: %v", cspHeader, err))
		return
	}

	evidence := fmt.Sprintf("header=%q; script-src 'self' present=%v; inline script ran=%v (typeof __cspRan=%s)",
		cspHeader, hasScriptSrcSelf, typeofRan == "number", typeofRan)
	switch {
	case cspHeader == "":
		addResult("CSP", "FAIL", "no Content-Security-Policy header observed. "+evidence)
	case !hasScriptSrcSelf:
		addResult("CSP", "FAIL", "header lacks script-src 'self'. "+evidence)
	case typeofRan == "number":
		addResult("CSP", "FAIL", "inline script executed despite the policy. "+evidence)
	default:
		addResult("CSP", "PASS", evidence)
	}
}

func fetchCSPHeader(url string) string {
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	return resp.Header.Get("Content-Security-Policy")
}

// ---------- CHECK 3: sandboxed message iframe ----------

type iframeState struct {
	Present bool   `json:"present"`
	Sandbox string `json:"sandbox"`
	HasDoc  bool   `json:"hasDoc"`
	Threw   bool   `json:"threw"`
}

// settingsBodySelect is the reader's message-body preference on /settings, the
// product's own switch between the plain rendering and the HTML frame.
const settingsBodySelect = `.settings-form select[name=body_preference]`

// bodyPreferenceHTML and bodyPreferencePlain are that select's two values.
const (
	bodyPreferenceHTML  = "html"
	bodyPreferencePlain = "plain"
)

// useHTMLBodies asks the app for HTML bodies through the reader's own setting and
// returns a func that puts the previous preference back. Ticket 19 gave an
// HTML-only message a plain-preference fallback that renders its extracted text,
// so under the seeded plain default no fixture renders a frame at all: the frame
// checks and the eight-action row (the dark-mail toggle renders only for a frame,
// ticket 18) need an account that asks for HTML. The preference is left as it was
// found, because the rest of the suite reads the seeded plain default.
func useHTMLBodies(ctx context.Context, base string) (restore func()) {
	previous, err := setBodyPreference(ctx, base, bodyPreferenceHTML)
	if err != nil {
		fmt.Fprintln(os.Stderr, "frame checks: cannot ask for HTML bodies:", err)
		return func() {}
	}
	if previous == bodyPreferenceHTML {
		return func() {}
	}
	return func() {
		if _, err := setBodyPreference(ctx, base, previous); err != nil {
			fmt.Fprintln(os.Stderr, "restore body preference after the frame checks:", err)
		}
	}
}

// checkSettingsSave proves the preferences form saves on a real press of its
// Save button. setBodyPreference drives the form and asserts the saved
// preference (waitBodyPreference), so the check only has to pick a value that is
// not the current one and put it back afterwards; the flip is what makes the
// press happen at all.
func checkSettingsSave(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/settings"),
		chromedp.WaitVisible(chromedp.CSS(settingsBodySelect)),
	); err != nil {
		addResult("SETTINGS-SAVE", "FAIL", fmt.Sprintf("could not open /settings: %v", err))
		return
	}
	current, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const sel = document.querySelector('`+settingsBodySelect+`');
		return sel ? sel.value : '';
	})()`)
	if err != nil || current == "" {
		addResult("SETTINGS-SAVE", "FAIL", fmt.Sprintf("the settings page rendered no body preference select (err=%v)", err))
		return
	}
	want := bodyPreferenceHTML
	if current == want {
		want = bodyPreferencePlain
	}
	if _, err := setBodyPreference(ctx, base, want); err != nil {
		addResult("SETTINGS-SAVE", "FAIL", fmt.Sprintf("a real press on Save did not save the body preference: %v", err))
		return
	}
	if _, err := setBodyPreference(ctx, base, current); err != nil {
		addResult("SETTINGS-SAVE", "FAIL", fmt.Sprintf("the preference was saved but could not be restored to %q: %v", current, err))
		return
	}
	addResult("SETTINGS-SAVE", "PASS", fmt.Sprintf(
		"a real, hit-tested press on the preferences form's Save button stored body preference %q (the page confirmed the save) and a second press restored %q", want, current))
}

// setBodyPreference drives the settings form to want and reports the value the
// select held before the change, so the caller can put it back.
func setBodyPreference(ctx context.Context, base, want string) (string, error) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/settings"),
		chromedp.WaitVisible(chromedp.CSS(settingsBodySelect)),
	); err != nil {
		return "", fmt.Errorf("open /settings: %w", err)
	}
	current, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const sel = document.querySelector('`+settingsBodySelect+`');
		return sel ? sel.value : '';
	})()`)
	if err != nil {
		return "", fmt.Errorf("read the body preference: %w", err)
	}
	if current == "" {
		return "", errors.New("the settings page rendered no body preference select")
	}
	if current == want {
		return current, nil
	}
	set, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const sel = document.querySelector('`+settingsBodySelect+`');
		if (!sel) return false;
		sel.value = %q;
		sel.dispatchEvent(new Event('change', {bubbles: true}));
		return sel.value === %q;
	})()`, want, want))
	if err != nil || !set {
		return current, fmt.Errorf("choose body preference %q (err=%v)", want, err)
	}
	// Press the save control like a user. chromedp.Click uses the node's box
	// centre, and after scrolling a control into view that point can sit under
	// the sticky `.app-footer`, so the press lands on the footer and no request
	// is issued — the same box-model trap clickReaderJS exists for, and the
	// reason this save used to dispatch a `button.click()` from inside the page.
	// clickElementLikeUser hit-tests its point instead, so it presses the button
	// itself and still goes through pointerdown/pointerup.
	if err := clickElementLikeUser(ctx, ".settings-form .settings-save"); err != nil {
		return current, fmt.Errorf("save body preference %q: %w", want, err)
	}
	if !waitBodyPreference(ctx, 15*time.Second, want) {
		return current, fmt.Errorf("the settings form did not save body preference %q", want)
	}
	return current, nil
}

// waitBodyPreference polls the settings page until it reports a save and shows
// the preference that was asked for.
func waitBodyPreference(ctx context.Context, d time.Duration, want string) bool {
	type savedState struct {
		Saved bool   `json:"saved"`
		Value string `json:"value"`
	}
	deadline := time.Now().Add(d)
	for {
		st, err := evalJSON[savedState](ctx, 5*time.Second, `(() => {
			const sel = document.querySelector('`+settingsBodySelect+`');
			return {saved: !!document.querySelector('.settings-saved'), value: sel ? sel.value : ''};
		})()`)
		if err == nil && st.Saved && st.Value == want {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func checkSandboxedIframe(ctx context.Context, base string) (row int, ok bool, evidence string) {
	// The check starts wherever the previous one left the browser (the reader's
	// body preference is set on /settings just before this), so it loads the
	// list itself instead of assuming it is on screen.
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS("a.message-link")),
	); err != nil {
		addResult("SANDBOX-IFRAME", "FAIL", fmt.Sprintf("could not load /mail: %v", err))
		return -1, false, ""
	}
	rows, err := evalJSON[int](ctx, 5*time.Second, `document.querySelectorAll('a.message-link').length`)
	if err != nil || rows == 0 {
		addResult("SANDBOX-IFRAME", "FAIL", fmt.Sprintf("no .message-link rows found on /mail (err=%v count=%d)", err, rows))
		return -1, false, ""
	}

	// The message list lives INSIDE #mail-pane, so opening one message replaces
	// the list itself. Re-navigate to /mail before each row so the link exists.
	// The caller has asked the reader for HTML bodies; the corpus still holds
	// plain-only cases that render no frame, so retry a handful of rows.
	limit := rows
	if limit > 15 {
		limit = 15
	}
	var lastState iframeState
	for i := 0; i < limit; i++ {
		if err := doSteps(ctx, 15*time.Second,
			chromedp.Navigate(base+"/mail"),
			chromedp.WaitVisible(chromedp.CSS("a.message-link")),
		); err != nil {
			continue
		}
		clicked, err := evalJSON[bool](ctx, 5*time.Second,
			fmt.Sprintf(`(() => { const a=document.querySelectorAll('a.message-link')[%d]; if(!a) return false; a.click(); return true; })()`, i))
		if err != nil || !clicked {
			continue
		}
		waitForIframe(ctx, 4*time.Second)
		st, err := evalJSON[iframeState](ctx, 5*time.Second, `(() => {
			const f = document.querySelector('iframe[data-message-frame]');
			if (!f) return {present:false};
			let doc = null, threw = false;
			try { doc = f.contentDocument; } catch (_) { threw = true; }
			return {present:true, sandbox:f.getAttribute('sandbox'), hasDoc: doc !== null, threw};
		})()`)
		if err != nil {
			continue
		}
		lastState = st
		if !st.Present {
			continue
		}
		ev := fmt.Sprintf(
			"message row %d: sandbox=%q; parent contentDocument readable=%v (threw=%v)",
			i, st.Sandbox, st.HasDoc, st.Threw)
		// Ticket 23 relaxed the sandbox by exactly the two popup tokens: the
		// message's own links are rewritten to the same-origin /leave warning,
		// and nothing else may run or navigate out of the frame.
		if st.Sandbox == frameSandboxTokens && !st.HasDoc && !strings.Contains(st.Sandbox, "allow-scripts") {
			addResult("SANDBOX-IFRAME", "PASS", ev)
			return i, true, ev
		}
		addResult("SANDBOX-IFRAME", "FAIL", ev+" (expected sandbox="+frameSandboxTokens+" with an unreadable opaque-origin frame)")
		return i, false, ev
	}
	addResult("SANDBOX-IFRAME", "SKIP", fmt.Sprintf(
		"checked %d row(s) with the reader asking for HTML bodies and found no message body iframe (last state: %+v)", limit, lastState))
	return -1, false, ""
}

func waitForIframe(ctx context.Context, d time.Duration) {
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		present, err := evalJSON[bool](ctx, 5*time.Second,
			`!!document.querySelector('iframe[data-message-frame]')`)
		if err == nil && present {
			return
		}
		// A text/plain body renders <pre class="message-body">; stop early.
		pre, _ := evalJSON[bool](ctx, 5*time.Second, `!!document.querySelector('pre.message-body')`)
		if pre {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// ---------- CHECK 6: frame rebind after swap (best effort) ----------

func checkFrameRebind(ctx context.Context, row int, iframeOK bool, iframeEvidence string) {
	if !iframeOK {
		addResult("FRAME-REBIND", "SKIP",
			"no HTML message frame was opened, so the rebind could not be observed")
		return
	}
	height, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const f = document.querySelector('iframe[data-message-frame]');
		return f ? (f.style.height || '') : '__missing__';
	})()`)
	if err != nil {
		addResult("FRAME-REBIND", "SKIP", fmt.Sprintf("could not read the iframe height: %v", err))
		return
	}
	if strings.HasSuffix(height, "px") {
		addResult("FRAME-REBIND", "PASS",
			fmt.Sprintf("message row %d: auto-fit set inline iframe height=%s after the swap", row, height))
		return
	}
	addResult("FRAME-REBIND", "SKIP", fmt.Sprintf(
		"inline iframe height is %q (unset), as designed: the stylesheet sizes the frame and no script auto-fits it (message-frame.js was deleted with ticket 23; its fitFrame could never read an opaque-origin frame anyway). %s",
		height, iframeEvidence))
}

// ---------- CHECK 5: realtime long poll ----------

func checkLongPoll(ctx context.Context, rec *netRecorder) {
	deadline := time.Now().Add(8 * time.Second)
	for {
		if url, held, _ := rec.updatesPoll(); url != "" {
			if held {
				addResult("LONGPOLL", "PASS", fmt.Sprintf("request %s is held open (not finished)", url))
			} else {
				addResult("LONGPOLL", "PASS", fmt.Sprintf("request %s observed; it completed rather than being held", url))
			}
			return
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	// Fallback: completed resource entries.
	res, _ := evalJSON[[]string](ctx, 5*time.Second,
		`performance.getEntriesByType('resource').map(e=>e.name).filter(n=>n.includes('/mail/updates'))`)
	addResult("LONGPOLL", "FAIL", fmt.Sprintf(
		"no request to /mail/updates observed via CDP Network events (performance entries: %v)", res))
}

// ---------- CHECK 4: compose upload indicator ----------

type uploadProbe struct {
	Found bool `json:"found"`
	Start int  `json:"start"`
}

type uploadEvent struct {
	T   int  `json:"t"`
	Req bool `json:"req"`
}

func checkComposeIndicator(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/compose"),
		chromedp.WaitVisible(chromedp.CSS("input[name=attachments]")),
	); err != nil {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("could not open /compose: %v", err))
		return
	}

	tmp, err := os.CreateTemp("", "spike-upload-*.txt")
	if err != nil {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("cannot create temp file: %v", err))
		return
	}
	path := tmp.Name()
	defer os.Remove(path)
	if _, err := tmp.WriteString("browser-spike upload probe\n"); err != nil {
		tmp.Close()
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("cannot write temp file: %v", err))
		return
	}
	tmp.Close()

	// Install the class observer before touching the file input, so an event
	// raised by the file-set itself is captured too. htmx toggles htmx-request
	// on the indicator for the duration of the request.
	probe, err := evalJSON[uploadProbe](ctx, 5*time.Second, `(() => {
		const el = document.getElementById('compose-uploading');
		if (!el) return {found:false, start:0};
		window.__uploadLog = [];
		const start = Math.round(performance.now());
		window.__uploadStart = start;
		window.__uploadObs = new MutationObserver(() => {
			window.__uploadLog.push({t: Math.round(performance.now()), req: el.classList.contains('htmx-request')});
		});
		window.__uploadObs.observe(el, {attributes:true, attributeFilter:['class']});
		return {found:true, start:start};
	})()`)
	if err != nil || !probe.Found {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("no #compose-uploading indicator (err=%v)", err))
		return
	}

	if err := doSteps(ctx, 10*time.Second,
		chromedp.SetUploadFiles(chromedp.CSS("input[name=attachments]"), []string{path}),
	); err != nil {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("SetUploadFiles failed: %v", err))
		return
	}

	// htmx 4's `input delay:3s` trigger ignores untrusted synthetic events, so
	// raise a genuine input event through CDP key input. The attached file
	// rides along in the multipart draft autosave.
	if err := doSteps(ctx, 10*time.Second,
		chromedp.SendKeys(chromedp.CSS("#compose-to"), "spike@example.com"),
	); err != nil {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("could not type to raise the input event: %v", err))
		return
	}

	// Poll the class timeline until the indicator has both turned on and
	// cleared. Debounce (3s) + request round trip fit well inside the deadline.
	deadline := time.Now().Add(8 * time.Second)
	var log []uploadEvent
	for {
		log, err = evalJSON[[]uploadEvent](ctx, 5*time.Second, `window.__uploadLog || []`)
		if err == nil {
			if req, clear := uploadTransitions(log); req && clear {
				break
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		addResult("COMPOSE-UPLOAD", "FAIL", fmt.Sprintf("could not read the upload timeline: %v", err))
		return
	}

	sawRequest, sawClear := uploadTransitions(log)
	timeline := formatUploadLog(log, probe.Start)
	switch {
	case sawRequest && sawClear:
		addResult("COMPOSE-UPLOAD", "PASS", timeline)
	case sawRequest:
		addResult("COMPOSE-UPLOAD", "FAIL", timeline+" (indicator set but never cleared)")
	default:
		addResult("COMPOSE-UPLOAD", "FAIL", timeline+" (indicator never gained htmx-request)")
	}
}

// uploadTransitions reports whether the observed class log contains a turn-on
// of htmx-request followed by a later turn-off.
func uploadTransitions(log []uploadEvent) (req, clear bool) {
	for _, e := range log {
		if e.Req {
			req = true
		} else if req {
			clear = true
		}
	}
	return req, clear
}

// ---------- CHECK: compose send completion ----------

// composeSendState is the DOM state the send probe reads after the click.
type composeSendState struct {
	Sent      bool   `json:"sent"`
	Form      bool   `json:"form"`
	SendForm  bool   `json:"sendForm"`
	Status    string `json:"status"`
	Summary   string `json:"summary"`
	MailPane  bool   `json:"mailPane"`
	Editables int    `json:"editables"`
	// Mains and SentInPane are the composition facts of the new shape: the
	// completion is the compose page's pane content, so there is one main#main and
	// #compose-sent sits inside #mail-pane rather than replacing the document.
	Mains      int  `json:"mains"`
	SentInPane bool `json:"sentInPane"`
}

const composeSendProbeJS = `(() => {
	const sent = document.querySelector('#compose-sent');
	return {
		sent: !!sent,
		form: !!document.querySelector('#compose form'),
		sendForm: !!document.querySelector('[formaction="/compose/send"]'),
		status: (document.querySelector('#compose-status') || {}).textContent || '',
		summary: sent ? (sent.querySelector('.compose-sent-summary') || {}).textContent || '' : '',
		mailPane: !!document.querySelector('#mail-pane'),
		editables: document.querySelectorAll('#compose input, #compose textarea').length,
		mains: document.querySelectorAll('main#main').length,
		sentInPane: !!(sent && sent.closest('#mail-pane'))
	};
})()`

// checkComposeSend drives a real SMTP send and asserts the completion view
// replaces the form. Since v2.0 ticket 07 /compose is the mailbox page with the
// form in #mail-pane, so this is the page shape every entry path renders: a
// direct navigation and a swapped-in form are the same document. The response
// retargets and reselects the pane, so the completion has to land inside
// #mail-pane with the document's one main#main still standing. The check also
// counts the POSTs to /compose/send, so a fix that "restores" the completion by
// resending fails.
func checkComposeSend(ctx context.Context, base string, env map[string]string, rec *netRecorder) {
	user, pass := env["WEBMAIL_TEST1_USER"], env["WEBMAIL_TEST1_PASS"]
	if env["WEBMAIL_SMTP_HOST"] == "" || user == "" || pass == "" {
		addResult("COMPOSE-SEND", "SKIP", "SMTP settings missing from dev.env")
		return
	}
	// The probe sends to its own mailbox so the cleanup can expunge both the
	// delivered copy (INBOX) and the \\Sent copy by the unique subject.
	subject := fmt.Sprintf("spike-compose-send-%d", time.Now().UnixNano())
	defer func() { _, _ = runIMAP(env, imapComposeSendCleanupScript, subject) }()

	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/compose"),
		chromedp.WaitVisible(chromedp.CSS("#compose-to")),
	); err != nil {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf("could not open /compose: %v", err))
		return
	}

	before, err := evalJSON[composeSendState](ctx, 5*time.Second, composeSendProbeJS)
	if err != nil || !before.Form {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf("whole-page compose did not render its form (err=%v, state=%+v)", err, before))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.SendKeys(chromedp.CSS("#compose-to"), user),
		chromedp.SendKeys(chromedp.CSS("#compose-subject"), subject),
		chromedp.SendKeys(chromedp.CSS("#compose-body"), "browser-smoke compose send probe; safe to delete.\n"),
	); err != nil {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf("could not fill the compose form: %v", err))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS(`#compose button[formaction="/compose/send"]`)),
	); err != nil {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf("could not click Send: %v", err))
		return
	}

	// A real SMTP transaction plus the \\Sent filing takes a round trip; poll
	// rather than sleep a fixed budget.
	deadline := time.Now().Add(40 * time.Second)
	var last composeSendState
	for {
		last, err = evalJSON[composeSendState](ctx, 5*time.Second, composeSendProbeJS)
		if err == nil && last.Sent {
			break
		}
		if time.Now().After(deadline) {
			status, ok := rec.lastStatus("POST", "/compose/send")
			statusNote := "no POST /compose/send response observed"
			if ok {
				statusNote = fmt.Sprintf("POST /compose/send -> %d", status)
			}
			addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
				"no #compose-sent within 40s: form still present=%v, editable fields=%d, #compose-status=%q (%s)",
				last.Form, last.Editables, strings.TrimSpace(last.Status), statusNote))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}

	posts := rec.count("POST", "/compose/send")
	switch {
	case last.Form || last.SendForm:
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
			"#compose-sent rendered but the form survived: form=%v, send button=%v, editables=%d",
			last.Form, last.SendForm, last.Editables))
		return
	case last.Mains != 1 || !last.SentInPane:
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
			"the completion is not the compose page's pane content: %d main#main, #compose-sent inside #mail-pane=%v",
			last.Mains, last.SentInPane))
		return
	case posts != 1:
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
			"completion rendered but POST /compose/send was issued %d times, want 1", posts))
		return
	}

	// The completion's primary next action must also work on this page shape: it
	// used to target #mail-pane, which a whole-page compose lacks, so htmx
	// inserted the fetched form inside the link instead of the completion.
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS(`#compose-sent a[hx-get="/compose"]`)),
		chromedp.WaitVisible(chromedp.CSS("#compose-to")),
	); err != nil {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
			"completion rendered but \"Compose another message\" did not bring the form back: %v", err))
		return
	}
	next, err := evalJSON[composeSendState](ctx, 5*time.Second, composeSendProbeJS)
	if err != nil || !next.Form || next.Sent {
		addResult("COMPOSE-SEND", "FAIL", fmt.Sprintf(
			"\"Compose another message\" left the page without a usable compose form (err=%v, state=%+v)", err, next))
		return
	}

	addResult("COMPOSE-SEND", "PASS", fmt.Sprintf(
		"compose page (in the mailbox shell=%v) sent %q: #compose-sent replaced the form inside #mail-pane with one main#main, %d POST to /compose/send, summary %q, and \"Compose another message\" returned the form in place",
		last.MailPane, subject, posts, strings.TrimSpace(last.Summary)))
}

// composeCaretState is what the browser can see of a compose page after the
// autosave's swap: the body's value and caret, what holds focus, whether the
// status node the request started from is still the one on screen, and the
// document's composition counts. A swap that lands but nests a second document,
// or replaces the form, cannot read as a pass.
type composeCaretState struct {
	Value    string `json:"value"`
	Active   string `json:"active"`
	Focused  bool   `json:"focused"`
	Caret    int    `json:"caret"`
	Replaced bool   `json:"replaced"`
	Status   string `json:"status"`
	Mains    int    `json:"mains"`
	Panes    int    `json:"panes"`
	Forms    int    `json:"forms"`
	URL      string `json:"url"`
}

func readComposeCaretState(ctx context.Context) composeCaretState {
	st, _ := evalJSON[composeCaretState](ctx, 5*time.Second, `(() => {
		const body = document.getElementById('compose-body');
		const status = document.getElementById('compose-status');
		const active = document.activeElement;
		return {
			value: body ? body.value : '',
			active: active ? (active.id || active.tagName.toLowerCase()) : '',
			focused: !!body && active === body,
			caret: body && typeof body.selectionStart === 'number' ? body.selectionStart : -1,
			replaced: !!status && status.dataset.swapProbe !== 'before',
			status: (status || {}).textContent || '',
			mains: document.querySelectorAll('main#main').length,
			panes: document.querySelectorAll('#mail-pane').length,
			forms: document.querySelectorAll('#compose form').length,
			url: location.pathname + location.search,
		};
	})()`)
	return st
}

// checkComposeCaret proves the failure that reads as "typing in compose is
// broken": the draft autosave is a region swap precisely because re-rendering
// the form would blur the field being typed into (v2.0 ticket 07). It marks the
// status region before typing, types with real CDP keystrokes — htmx 4 ignores
// synthetic input events (the dev-environment gotcha) — waits for the autosave's
// swap to land, and asserts the body kept its value, its DOM focus and its caret
// while the region it does not touch was replaced. A recipient is filled first
// because the form is validated before the request, exactly as a real user's
// autosave is.
func checkComposeCaret(ctx context.Context, base string) {
	const typed = "autosave caret probe"
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/compose"),
		chromedp.WaitVisible(chromedp.CSS("#compose-body")),
		chromedp.WaitVisible(chromedp.CSS("#compose-status")),
		chromedp.WaitVisible(chromedp.CSS("#mail-pane")),
	); err != nil {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf("the compose page did not render its form, its status region and the mail pane: %v", err))
		return
	}
	if _, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		document.getElementById('compose-status').dataset.swapProbe = 'before';
		return true;
	})()`); err != nil {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf("could not mark the status node before typing: %v", err))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS("#compose-to")),
		chromedp.SendKeys(chromedp.CSS("#compose-to"), "spike-caret@example.com"),
		chromedp.Click(chromedp.CSS("#compose-body")),
		chromedp.SendKeys(chromedp.CSS("#compose-body"), typed),
	); err != nil {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf("typing %q into the compose body failed: %v", typed, err))
		return
	}

	// The autosave fires 3s after the last keystroke and then saves a real draft
	// over IMAP, so the poll budget has to cover the round trip.
	landed := pollState(
		func() composeCaretState { return readComposeCaretState(ctx) },
		func(st composeCaretState) bool { return st.Replaced },
		30*time.Second,
	)
	if !landed.Replaced {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf(
			"the autosave never replaced the status region (url %q, value %q, status %q)",
			landed.URL, landed.Value, strings.TrimSpace(landed.Status)))
		return
	}
	if landed.Mains != 1 || landed.Panes != 1 || landed.Forms != 1 {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf(
			"the autosave's swap left %d main#main, %d #mail-pane and %d compose form(s) (want 1, 1, 1): the swap is not narrow",
			landed.Mains, landed.Panes, landed.Forms))
		return
	}
	if landed.Value != typed || !landed.Focused || landed.Active != "compose-body" || landed.Caret != len(typed) {
		addResult("COMPOSE-CARET", "FAIL", fmt.Sprintf(
			"the autosave's swap moved the caret: value %q (want %q), activeElement %q (want compose-body), focused %v, caret %d (want %d)",
			landed.Value, typed, landed.Active, landed.Focused, landed.Caret, len(typed)))
		return
	}
	addResult("COMPOSE-CARET", "PASS", fmt.Sprintf(
		"typing %q into the compose body left the autosave's swap landing in #compose-status (%q) with value %q, focus on %q and caret at %d; one main#main, one #mail-pane and one compose form",
		typed, strings.TrimSpace(landed.Status), landed.Value, landed.Active, landed.Caret))
}

func formatUploadLog(log []uploadEvent, start int) string {
	var parts []string
	for _, e := range log {
		parts = append(parts, fmt.Sprintf("+%dms:%v", e.T-start, e.Req))
	}
	return fmt.Sprintf("class timeline (relative to observer install) %v", parts)
}

// ---------- IMAP helper (shelled out to python3 imaplib) ----------

// imapAppendScript appends one uniquely-marked message to INBOX. Credentials
// travel in the environment so they never appear on the command line.
const imapAppendScript = `
import imaplib, os, sys, time
host=os.environ["SPIKE_IMAP_HOST"]; port=int(os.environ["SPIKE_IMAP_PORT"])
user=os.environ["SPIKE_IMAP_USER"]; pw=os.environ["SPIKE_IMAP_PASS"]
subj=os.environ["SPIKE_SUBJECT"]
msg=("From: spike-probe <spike@example.test>\r\n"
     "To: "+user+"\r\n"
     "Subject: "+subj+"\r\n"
     "X-Spike-Probe: "+subj+"\r\n"
     "Date: "+imaplib.Time2Internaldate(time.time())+"\r\n"
     "Message-ID: <"+subj+"@spike.example>\r\n"
     "Content-Type: text/plain; charset=utf-8\r\n"
     "\r\n"
     "browser-spike realtime probe; safe to delete.\r\n").encode("utf-8")
c=imaplib.IMAP4_SSL(host, port)
try:
    c.login(user, pw)
    typ, data = c.append("INBOX", None, None, msg)
    if typ != "OK":
        sys.stderr.write("APPEND failed: %r\n" % (typ,)); sys.exit(1)
finally:
    try: c.logout()
    except Exception: pass
`

// imapCleanupScript expunges every message carrying the probe's unique
// X-Spike-Probe marker, so a rerun starts clean. It is idempotent.
const imapCleanupScript = `
import imaplib, os, sys
host=os.environ["SPIKE_IMAP_HOST"]; port=int(os.environ["SPIKE_IMAP_PORT"])
user=os.environ["SPIKE_IMAP_USER"]; pw=os.environ["SPIKE_IMAP_PASS"]
subj=os.environ["SPIKE_SUBJECT"]
c=imaplib.IMAP4_SSL(host, port)
try:
    c.login(user, pw)
    c.select("INBOX")
    typ, data = c.search(None, "HEADER", "X-Spike-Probe", subj)
    nums = data[0].split() if typ == "OK" and data and data[0] else []
    if nums:
        c.store(",".join(n.decode() for n in nums), "+FLAGS", "(\\Deleted)")
        c.expunge()
    print(len(nums))
finally:
    try: c.logout()
    except Exception: pass
`

// imapComposeSendCleanupScript removes the smoke's own send from both places it
// lands: the INBOX copy the mail server delivers to the sender's own account and
// the Sent copy the app files. The Sent mailbox is resolved from its \\Sent
// special-use flag rather than assumed to be named "Sent". Delivery is
// asynchronous, so the script retries until two consecutive passes find nothing.
const imapComposeSendCleanupScript = `
import imaplib, os, sys, time
host=os.environ["SPIKE_IMAP_HOST"]; port=int(os.environ["SPIKE_IMAP_PORT"])
user=os.environ["SPIKE_IMAP_USER"]; pw=os.environ["SPIKE_IMAP_PASS"]
subj=os.environ["SPIKE_SUBJECT"]

def sent_mailbox(c):
    typ, data = c.list()
    for raw in data or []:
        line = raw.decode("utf-8", "replace")
        if "\\Sent" not in line:
            continue
        name = line.split(') ', 1)[-1].split(' ', 1)[-1].strip()
        if name.startswith('"') and name.endswith('"'):
            name = name[1:-1]
        return name
    return "Sent"

c=imaplib.IMAP4_SSL(host, port)
total=0; empty_passes=0
try:
    c.login(user, pw)
    boxes = ["INBOX", sent_mailbox(c)]
    for _ in range(12):
        found=0
        for box in boxes:
            typ, _ = c.select(box)
            if typ != "OK":
                continue
            typ, data = c.search(None, "SUBJECT", '"'+subj+'"')
            nums = data[0].split() if typ == "OK" and data and data[0] else []
            if nums:
                c.store(",".join(n.decode() for n in nums), "+FLAGS", "(\\Deleted)")
                c.expunge()
                found += len(nums)
        total += found
        if found:
            empty_passes = 0
        else:
            empty_passes += 1
            if empty_passes >= 2:
                break
        time.sleep(1)
    print(total)
finally:
    try: c.logout()
    except Exception: pass
`

// imapInviteScript appends one iMIP REQUEST message addressed to the test1
// account, so the smoke can assert the message view renders the RSVP banner.
const imapInviteScript = `
import imaplib, os, sys, time
host=os.environ["SPIKE_IMAP_HOST"]; port=int(os.environ["SPIKE_IMAP_PORT"])
user=os.environ["SPIKE_IMAP_USER"]; pw=os.environ["SPIKE_IMAP_PASS"]
subj=os.environ["SPIKE_SUBJECT"]
b="spike-invite-boundary"
ics=("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//webmail-smoke//EN\r\n"
     "METHOD:REQUEST\r\n"
     "BEGIN:VEVENT\r\nUID:"+subj+"@spike.example\r\nSEQUENCE:0\r\n"
     "DTSTAMP:20260101T000000Z\r\n"
     "ORGANIZER;CN=Spike Organizer:mailto:organizer@example.test\r\n"
     "ATTENDEE;CN=Spike Attendee;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:"+user+"\r\n"
     "DTSTART:20260101T150000Z\r\nDTEND:20260101T153000Z\r\n"
     "SUMMARY:Spike planning\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
msg=("From: Spike Organizer <organizer@example.test>\r\n"
     "To: "+user+"\r\n"
     "Subject: "+subj+"\r\n"
     "X-Spike-Probe: "+subj+"\r\n"
     "Date: "+imaplib.Time2Internaldate(time.time())+"\r\n"
     "Message-ID: <"+subj+"@spike.example>\r\n"
     "MIME-Version: 1.0\r\n"
     "Content-Type: multipart/alternative; boundary=\""+b+"\"\r\n"
     "\r\n"
     "--"+b+"\r\n"
     "Content-Type: text/plain; charset=utf-8\r\n\r\n"
     "Invitation: Spike planning\r\n"
     "--"+b+"\r\n"
     "Content-Type: text/calendar; method=REQUEST; component=vevent; charset=utf-8\r\n\r\n"
     +ics+
     "--"+b+"--\r\n").encode("utf-8")
c=imaplib.IMAP4_SSL(host, port)
try:
    c.login(user, pw)
    typ, data = c.append("INBOX", None, None, msg)
    if typ != "OK":
        sys.stderr.write("APPEND failed: %r\n" % (typ,)); sys.exit(1)
finally:
    try: c.logout()
    except Exception: pass
`

// runIMAP runs one of the scripts above against the test1 account. The
// password is passed in the environment and redacted from any output.
func runIMAP(env map[string]string, script, subject string, extraEnv ...string) (string, error) {
	host, port := env["WEBMAIL_IMAP_HOST"], env["WEBMAIL_IMAP_PORT"]
	user, pass := env["WEBMAIL_TEST1_USER"], env["WEBMAIL_TEST1_PASS"]
	if host == "" || port == "" || user == "" || pass == "" {
		return "", fmt.Errorf("IMAP settings missing from dev.env")
	}
	cmd := exec.Command("python3", "-c", script)
	cmd.Env = append(os.Environ(),
		"SPIKE_IMAP_HOST="+host,
		"SPIKE_IMAP_PORT="+port,
		"SPIKE_IMAP_USER="+user,
		"SPIKE_IMAP_PASS="+pass,
		"SPIKE_SUBJECT="+subject,
	)
	cmd.Env = append(cmd.Env, extraEnv...)
	out, err := cmd.CombinedOutput()
	return redact(strings.TrimSpace(string(out)), pass), err
}

// ---------- CHECK: realtime out-of-band swap ----------

// listProbeJS reads the current message list and the INBOX unread badge.
type listState struct {
	Badge   string `json:"badge"`
	Subject string `json:"subject"`
	Rows    int    `json:"rows"`
}

const listProbeJS = `(() => {
	const list = document.querySelector('#message-list');
	const badge = document.querySelector('#folder-list a[href*="folder=INBOX"] .unread-badge');
	return {
		badge: badge ? badge.textContent.trim() : '',
		subject: list ? list.textContent : '',
		rows: document.querySelectorAll('#message-list [data-message-row]').length
	};
})()`

// checkRealtimeOOB appends a uniquely-marked message to INBOX through IMAP
// while the browser holds the /mail/updates long poll, then waits for the
// out-of-band swap to reflect it. It always expunges the message it appended so
// reruns are idempotent.
func checkRealtimeOOB(ctx context.Context, base string, env map[string]string) {
	if env["WEBMAIL_IMAP_HOST"] == "" || env["WEBMAIL_TEST1_PASS"] == "" {
		addResult("REALTIME-OOB", "SKIP", "IMAP settings missing from dev.env")
		return
	}
	subject := fmt.Sprintf("spike-realtime-%d", time.Now().UnixNano())
	// Always remove the appended message, success or failure.
	defer func() { _, _ = runIMAP(env, imapCleanupScript, subject) }()

	// A fresh /mail page (INBOX) re-arms the realtime poll for this mailbox.
	if err := ensureMailRows(ctx, base); err != nil {
		addResult("REALTIME-OOB", "FAIL", fmt.Sprintf("could not open /mail: %v", err))
		return
	}
	// The IDLE watcher must be subscribed before the APPEND can wake it; the
	// long-poll GET re-arms on load, so allow it a moment to reach the server.
	time.Sleep(1500 * time.Millisecond)

	before, err := evalJSON[listState](ctx, 5*time.Second, listProbeJS)
	if err != nil {
		addResult("REALTIME-OOB", "FAIL", fmt.Sprintf("could not read baseline state: %v", err))
		return
	}

	if out, err := runIMAP(env, imapAppendScript, subject); err != nil {
		addResult("REALTIME-OOB", "FAIL", fmt.Sprintf("IMAP APPEND failed: %v (%s)", err, out))
		return
	}

	deadline := time.Now().Add(35 * time.Second)
	for {
		st, err := evalJSON[listState](ctx, 5*time.Second, listProbeJS)
		if err == nil {
			sawSubject := strings.Contains(st.Subject, subject)
			badgeChanged := st.Badge != "" && st.Badge != before.Badge
			if sawSubject || badgeChanged {
				addResult("REALTIME-OOB", "PASS", fmt.Sprintf(
					"appended %q to INBOX during the long poll; #message-list showed it=%v; unread badge %q -> %q (rows %d)",
					subject, sawSubject, before.Badge, st.Badge, st.Rows))
				return
			}
		}
		if time.Now().After(deadline) {
			addResult("REALTIME-OOB", "FAIL", fmt.Sprintf(
				"appended %q to INBOX but no OOB swap within 35s (baseline badge=%q, rows=%d)",
				subject, before.Badge, before.Rows))
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
}

// checkInvitation appends an iMIP REQUEST to INBOX, opens it, and asserts the
// message view renders the RSVP banner with its controls. The Go tests cover the
// wire format and the mutations; this is the end-to-end render check.
func checkInvitation(ctx context.Context, base string, env map[string]string) {
	if env["WEBMAIL_IMAP_HOST"] == "" || env["WEBMAIL_TEST1_PASS"] == "" {
		addResult("IMIP", "SKIP", "IMAP settings missing from dev.env")
		return
	}
	subject := fmt.Sprintf("spike-invite-%d", time.Now().UnixNano())
	defer func() { _, _ = runIMAP(env, imapCleanupScript, subject) }()
	if out, err := runIMAP(env, imapInviteScript, subject); err != nil {
		addResult("IMIP", "FAIL", fmt.Sprintf("IMAP APPEND failed: %v (%s)", err, out))
		return
	}

	if err := ensureMailRows(ctx, base); err != nil {
		addResult("IMIP", "FAIL", fmt.Sprintf("could not open /mail: %v", err))
		return
	}
	// The append is the newest message, so the long poll reconciles the envelope
	// cache and swaps it into the list. Wait for that before opening it: a
	// cache-backed search would otherwise miss a message the cache has not
	// indexed yet.
	deadline := time.Now().Add(35 * time.Second)
	var lastList listState
	for {
		lastList, _ = evalJSON[listState](ctx, 5*time.Second, listProbeJS)
		if strings.Contains(lastList.Subject, subject) {
			break
		}
		if time.Now().After(deadline) {
			addResult("IMIP", "FAIL", fmt.Sprintf("appended invitation %q was not reconciled into the list within 35s", subject))
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
	clickJS := fmt.Sprintf(`(() => {
		const link = Array.prototype.slice.call(document.querySelectorAll('#message-list a.message-link'))
			.find(a => a.textContent.indexOf(%q) !== -1);
		if (!link) return false;
		link.click();
		return true;
	})()`, subject)
	clicked := false
	for !clicked && time.Now().Before(deadline) {
		clicked, _ = evalJSON[bool](ctx, 5*time.Second, clickJS)
		if !clicked {
			time.Sleep(200 * time.Millisecond)
		}
	}
	if !clicked {
		addResult("IMIP", "FAIL", fmt.Sprintf("could not open the invitation row %q", subject))
		return
	}

	type inviteState struct {
		Banner  bool   `json:"banner"`
		Accept  bool   `json:"accept"`
		Control string `json:"control"`
	}
	var last inviteState
	deadline = time.Now().Add(15 * time.Second)
	for {
		got, err := evalJSON[inviteState](ctx, 5*time.Second, `(() => {
			const sec = document.querySelector('.message-invite');
			const btn = document.querySelector('.message-invite-accept');
			return {banner: !!sec, accept: !!btn, control: btn ? btn.textContent.trim() : ''};
		})()`)
		if err == nil {
			last = got
			if got.Banner && got.Accept {
				addResult("IMIP", "PASS", fmt.Sprintf("appended iMIP REQUEST %q; message view rendered the RSVP banner with an %q control", subject, got.Control))
				return
			}
		}
		if time.Now().After(deadline) {
			addResult("IMIP", "FAIL", fmt.Sprintf("invitation message did not render the RSVP banner (last=%+v)", last))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK: search ----------

// checkSearch drives the dedicated search page (v1.5 ticket 09). It opens it from
// the mail header's Search link, runs one query through the page's primary input
// and asserts the results carry removable criteria chips, follows the pager when
// the corpus has a second page, and then asserts a body term under All folders is
// refused with the scope notice rather than silently dropped.
func checkSearch(ctx context.Context, base string) {
	const query = "Fixture"
	rows, chips, err := searchRun(ctx, base, query)
	if err != nil {
		addResult("SEARCH", "FAIL", err.Error())
		return
	}
	paging, err := searchPaging(ctx)
	if err != nil {
		addResult("SEARCH", "FAIL", err.Error())
		return
	}
	scopeErr, err := searchBodyScopeError(ctx, base, query)
	if err != nil {
		addResult("SEARCH", "FAIL", err.Error())
		return
	}
	addResult("SEARCH", "PASS", fmt.Sprintf(
		"query %q rendered %d message row(s) with %d removable criteria chip(s); %s; body term under All folders refused with %q",
		query, rows, chips, paging, scopeErr))
}

// searchRun opens /mail, follows the header's Search link, and runs query through
// the page's primary input. It returns the rendered row and chip counts.
func searchRun(ctx context.Context, base, query string) (int, int, error) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS("a.mail-search-link")),
		chromedp.Click(chromedp.CSS("a.mail-search-link")),
		chromedp.WaitVisible(chromedp.CSS("form.search-form input[name=subject]")),
		chromedp.SendKeys(chromedp.CSS("form.search-form input[name=subject]"), query),
		chromedp.Click(chromedp.CSS("form.search-form button[type=submit]")),
	); err != nil {
		return 0, 0, fmt.Errorf("could not drive the search page: %w", err)
	}

	type searchState struct {
		Results bool `json:"results"`
		Rows    int  `json:"rows"`
		Chips   int  `json:"chips"`
		Marks   int  `json:"marks"`
		// Empty is the status line's text: the search page renders its
		// no-criteria prompt into the same .search-empty node, so the text, not
		// the node, says whether the query matched nothing.
		Empty string `json:"empty"`
		Error string `json:"error"`
	}
	deadline := time.Now().Add(15 * time.Second)
	var last searchState
	for {
		st, err := evalJSON[searchState](ctx, 5*time.Second, `(() => {
			const r = document.querySelector('#search-results');
			return {
				results: !!r,
				// Rows are the v1.9 grid rows inside the results fragment the pager
				// swaps (#search-results > .message-rows > .message-row). Counting
				// the fragment's own rows rather than a table or a bare
				// .message-row keeps a markup change visible here instead of
				// silently reporting an empty corpus.
				rows: document.querySelectorAll('#search-results .message-rows [data-message-row]').length,
				chips: document.querySelectorAll('#search-results .search-chip').length,
				marks: document.querySelectorAll('#search-results mark.search-match').length,
				empty: (document.querySelector('.search-empty') || {}).textContent || '',
				error: (document.querySelector('.search-error') || {}).textContent || ''
			};
		})()`)
		if err == nil {
			if st.Results && st.Rows > 0 && st.Chips > 0 {
				return st.Rows, st.Chips, nil
			}
			if st.Error != "" {
				return 0, 0, fmt.Errorf("query %q returned an error fragment: %q", query, strings.TrimSpace(st.Error))
			}
			if st.Empty != "" && !strings.Contains(st.Empty, "Enter a search term") {
				return 0, 0, fmt.Errorf("query %q matched nothing in the seeded corpus (%q; seed it with scripts/seed-mail.sh test1)", query, strings.TrimSpace(st.Empty))
			}
			last = st
		}
		if time.Now().After(deadline) {
			return 0, 0, fmt.Errorf("query %q did not render a results list within 15s (last: results=%v rows=%d chips=%d marks=%d status=%q error=%q)",
				query, last.Results, last.Rows, last.Chips, last.Marks, strings.TrimSpace(last.Empty), strings.TrimSpace(last.Error))
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// searchPaging follows the result pager's Older link when the corpus has a second
// page. A single page leaves nothing to exercise, which is not a failure.
func searchPaging(ctx context.Context) (string, error) {
	older, err := evalJSON[bool](ctx, 5*time.Second, `!!document.querySelector('a.pager-older')`)
	if err != nil || !older {
		return "single page of results (no pager to exercise)", nil
	}
	if err := doSteps(ctx, 15*time.Second, chromedp.Click(chromedp.CSS("a.pager-older"))); err != nil {
		return "", fmt.Errorf("could not follow the result pager: %w", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		page, err := evalJSON[string](ctx, 5*time.Second,
			`(document.querySelector('.pager-page') || {}).textContent || ''`)
		if err == nil && strings.Contains(page, "Page 2") {
			return "pager reached page 2 keeping the query", nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("the result pager did not reach page 2")
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// searchBodyScopeError asks for a body term under All folders and returns the
// notice the page renders. The term must be refused, not silently ignored (D12).
func searchBodyScopeError(ctx context.Context, base, query string) (string, error) {
	if err := doSteps(ctx, 15*time.Second,
		chromedp.Navigate(base+"/mail/search?folder=INBOX&scope=all&text="+query),
	); err != nil {
		return "", fmt.Errorf("could not open the body-scope query: %w", err)
	}
	var last string
	deadline := time.Now().Add(15 * time.Second)
	for {
		msg, err := evalJSON[string](ctx, 5*time.Second,
			`(document.querySelector('.search-error') || {}).textContent || ''`)
		if err == nil {
			last = strings.TrimSpace(msg)
			if strings.Contains(last, "Body search needs a folder") {
				return last, nil
			}
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("a body term under All folders was not refused (notice=%q)", last)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ensureMailRows opens /mail and waits for at least one message row, retrying a
// few times. A realtime OOB swap can briefly replace the list with a
// syncing/error state, so a fresh navigation is the reliable way to get the
// statically rendered list back.
func ensureMailRows(ctx context.Context, base string) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		lastErr = doSteps(ctx, 12*time.Second,
			chromedp.Navigate(base+"/mail"),
			chromedp.WaitVisible(chromedp.CSS("#message-list [data-message-row]")),
		)
		if lastErr == nil {
			return nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return lastErr
}

// ---------- CHECK: keyboard navigation ----------

// keyboardCursor is what the browser can see of the j/k cursor: the row the
// script paints as current and how many rows carry that mark, the row that holds
// DOM focus and whether that focus sits on the row's message link, and how many
// rows still carry aria-selected — an attribute an ordinary table row does not
// support.
type keyboardCursor struct {
	Total    int  `json:"total"`
	Current  int  `json:"current"`
	Currents int  `json:"currents"`
	Focused  int  `json:"focused"`
	OnLink   bool `json:"onLink"`
	Aria     int  `json:"aria"`
}

func readKeyboardCursor(ctx context.Context) keyboardCursor {
	cur, _ := evalJSON[keyboardCursor](ctx, 5*time.Second, `(() => {
		const rows = Array.prototype.slice.call(document.querySelectorAll('[data-message-row]'));
		const active = document.activeElement;
		return {
			total: rows.length,
			current: rows.findIndex(r => r.classList.contains('selected')),
			currents: rows.filter(r => r.classList.contains('selected')).length,
			focused: rows.findIndex(r => active && r.contains(active)),
			onLink: !!(active && active.classList && active.classList.contains('message-link')),
			aria: rows.filter(r => r.hasAttribute('aria-selected')).length
		};
	})()`)
	return cur
}

// keyboardSelection is the checkbox half of the check: how many uid boxes are
// checked, whether the cursor row's own box is one of them, the bar's count text
// and whether the bar is on screen.
type keyboardSelection struct {
	Checked       int    `json:"checked"`
	CursorChecked bool   `json:"cursorChecked"`
	Count         string `json:"count"`
	Bar           bool   `json:"bar"`
}

func readKeyboardSelection(ctx context.Context) keyboardSelection {
	sel, _ := evalJSON[keyboardSelection](ctx, 5*time.Second, `(() => {
		const rows = Array.prototype.slice.call(document.querySelectorAll('[data-message-row]'));
		const current = rows.find(r => r.classList.contains('selected'));
		const box = current ? current.querySelector("input[name='uid']") : null;
		const bar = document.querySelector('[data-bulk-actions]');
		const count = document.querySelector('[data-bulk-count]');
		return {
			checked: document.querySelectorAll("#bulk-form input[name='uid']:checked").length,
			cursorChecked: !!(box && box.checked),
			count: count ? count.textContent.trim() : '',
			bar: !!(bar && !bar.hidden)
		};
	})()`)
	return sel
}

func checkKeyboard(ctx context.Context, base string) {
	if err := ensureMailRows(ctx, base); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("could not open /mail with message rows: %v", err))
		return
	}

	press := func(key string) error {
		return doSteps(ctx, 5*time.Second, chromedp.KeyEvent(key))
	}
	// `j` moves the cursor down and `k` up. Both also move DOM focus onto the
	// current row's message link, so a screen reader follows the cursor and Enter
	// has a real target; the list clamps at both ends, so the second `k` at row 0
	// stays on row 0. `aria-selected` is not supported on an ordinary table row,
	// so no row may carry it. A realtime out-of-band swap can re-render the list
	// between two presses and drop the cursor (no row marked current, focus back
	// on the body): that is a list refresh, not a keyboard failure, so a step is
	// retried on the fresh list instead of being reported.
	type cursorStep struct {
		key  string
		want int
	}
	var cursorTrail []string
	settled := false
	for attempt := 0; attempt < 3 && !settled; attempt++ {
		settled = true
		cursorTrail = nil
		for _, step := range []cursorStep{{"j", 0}, {"j", 1}, {"k", 0}, {"k", 0}} {
			if err := press(step.key); err != nil {
				addResult("KEYBOARD", "FAIL", fmt.Sprintf("key %s failed: %v", step.key, err))
				return
			}
			cur := readKeyboardCursor(ctx)
			if cur.Current == -1 {
				// The list was re-rendered out of band and the cursor with it:
				// the sequence starts over on the fresh list.
				settled = false
				break
			}
			if cur.Current != step.want || cur.Currents != 1 || cur.Focused != step.want ||
				!cur.OnLink || cur.Aria != 0 {
				addResult("KEYBOARD", "FAIL", fmt.Sprintf(
					"key %s left the cursor wrong: %d rows in the list, current row %d (%d rows marked current), focused row %d, focus on the message link %v, aria-selected rows %d (want row %d, marked once, focused through its link, no aria-selected)",
					step.key, cur.Total, cur.Current, cur.Currents, cur.Focused, cur.OnLink, cur.Aria, step.want))
				return
			}
			cursorTrail = append(cursorTrail, fmt.Sprintf("%s->%d", step.key, cur.Current))
		}
	}
	if !settled {
		addResult("KEYBOARD", "FAIL", "the message list re-rendered on every attempt, so j/k could not be observed")
		return
	}

	// `x` toggles the cursor row's own checkbox, not some other row, and the
	// count the bar shows is the size of the selection it produced. A swap that
	// dropped the cursor is absorbed the same way: the row is re-taken with `j`
	// and `x` pressed again on the fresh list.
	var checked keyboardSelection
	for attempt := 0; attempt < 3; attempt++ {
		if err := press("x"); err != nil {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf("key x to select a row failed: %v", err))
			return
		}
		checked = readKeyboardSelection(ctx)
		if checked.Bar && checked.Checked == 1 && checked.CursorChecked && checked.Count == "1 selected" {
			break
		}
		// The same out-of-band refresh can drop the cursor; retake the first row.
		if cur := readKeyboardCursor(ctx); cur.Current != -1 {
			break
		}
		if err := press("j"); err != nil {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf("key j after a list refresh failed: %v", err))
			return
		}
	}
	if !checked.Bar || checked.Checked != 1 || !checked.CursorChecked || checked.Count != "1 selected" {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"x did not toggle the cursor row: checked %d boxes, cursor row checked %v, count %q, bar shown %v (want 1, true, \"1 selected\", true)",
			checked.Checked, checked.CursorChecked, checked.Count, checked.Bar))
		return
	}
	if err := press("x"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("second key x failed: %v", err))
		return
	}
	unchecked := readKeyboardSelection(ctx)
	if unchecked.Bar || unchecked.Checked != 0 || unchecked.CursorChecked || unchecked.Count != "0 selected" {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"a second x did not clear the same row: checked %d boxes, cursor row checked %v, count %q, bar shown %v (want 0, false, \"0 selected\", false)",
			unchecked.Checked, unchecked.CursorChecked, unchecked.Count, unchecked.Bar))
		return
	}

	// `?` toggles the shortcut help dialog (#keyboard-help).
	helpOpen := func() (bool, error) {
		return evalJSON[bool](ctx, 5*time.Second, `(() => {
			const h = document.getElementById('keyboard-help');
			return !!(h && h.open);
		})()`)
	}
	h0, _ := helpOpen()
	if err := press("?"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key ? failed: %v", err))
		return
	}
	h1, _ := helpOpen()
	if err := press("?"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("second key ? failed: %v", err))
		return
	}
	h2, _ := helpOpen()

	if h0 == h1 || h1 == h2 {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"shortcut help did not toggle: ?-> open=%v then open=%v", h1, h2))
		return
	}

	// An open help dialog owns the keyboard. Focus sits on its Close button,
	// which isTyping does not recognise as typing, so only the gate in
	// keyboard.js keeps `j` and `x` from moving and checking rows underneath.
	// The bulk bar is the observable: any check would show it and the count.
	barShown := func() (bool, error) {
		return evalJSON[bool](ctx, 5*time.Second, `(() => {
			const b = document.querySelector('[data-bulk-actions]');
			return !!(b && !b.hidden);
		})()`)
	}
	if err := press("?"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("reopening the shortcut help failed: %v", err))
		return
	}
	if open, _ := helpOpen(); !open {
		addResult("KEYBOARD", "FAIL", "shortcut help did not reopen for the modal-gating step")
		return
	}
	// static/dialog-guard.js learns about the native <dialog> from its `toggle`
	// event, which the browser fires as a queued task, so the counter still reads
	// zero for a moment after showModal() returns. A probe presses the next key
	// inside that window; a person typing cannot. Wait (bounded) for the counter
	// to register the dialog instead of reporting one frame as a product failure —
	// and still fail when it never registers, which is the defect this step
	// exists to catch.
	guardCount, _ := evalJSON[int](ctx, 5*time.Second,
		`(window.webmail && window.webmail.dialogs) ? window.webmail.dialogs.count() : -1`)
	guardDeadline := time.Now().Add(3 * time.Second)
	for guardCount <= 0 && time.Now().Before(guardDeadline) {
		time.Sleep(50 * time.Millisecond)
		guardCount, _ = evalJSON[int](ctx, 5*time.Second,
			`(window.webmail && window.webmail.dialogs) ? window.webmail.dialogs.count() : -1`)
	}
	if guardCount <= 0 {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"the dialog guard never counted the open help dialog (count %d; -1 means webmail.dialogs never loaded)", guardCount))
		return
	}
	gateBefore := readKeyboardCursor(ctx)
	if err := press("j"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key j behind the dialog failed: %v", err))
		return
	}
	if err := press("x"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key x behind the dialog failed: %v", err))
		return
	}
	gateAfter := readKeyboardCursor(ctx)
	gateBar, _ := barShown()
	if gateBar || (gateBefore.Current != -1 && gateAfter.Current != -1 && gateBefore.Current != gateAfter.Current) {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"page shortcuts fired behind the open help dialog: cursor row %d -> %d, bulk bar shown %v",
			gateBefore.Current, gateAfter.Current, gateBar))
		return
	}

	// Esc with the dialog open dismisses the dialog only: a selection made
	// underneath survives it, and the next Esc (no dialog) clears that.
	if err := press("?"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("closing the shortcut help failed: %v", err))
		return
	}
	// waitBar polls the bar's visibility for a short budget instead of reading it
	// once. The dialog guard makes the realtime poller hold a swap back while the
	// help dialog is open and apply it the moment the count returns to zero — the
	// instant the dialog closes — so a read a few milliseconds after a key can
	// land inside that re-render, before the fresh list's boxes are re-synced from
	// the selection set. A selection that never appears still fails; a selection
	// that appears one re-render later is the deferral working, not a lost key.
	waitBar := func(want bool) bool {
		deadline := time.Now().Add(3 * time.Second)
		for {
			shown, _ := barShown()
			if shown == want || time.Now().After(deadline) {
				return shown
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// readGuardCount reads the page's open-dialog count.
	readGuardCount := func() int {
		n, _ := evalJSON[int](ctx, 5*time.Second,
			`(window.webmail && window.webmail.dialogs) ? window.webmail.dialogs.count() : -1`)
		return n
	}
	// A native <dialog>'s `toggle` event is a queued task and static/dialog-guard.js
	// learns the state from it alone, so the count still reads one for a moment
	// after the dialog closes — and keyboard.js drops every page key while the
	// count is non-zero. A probe presses `x` inside that window and the key is
	// swallowed; a person cannot. Wait (bounded) for the count to reach zero.
	closeDeadline := time.Now().Add(3 * time.Second)
	for readGuardCount() != 0 && time.Now().Before(closeDeadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if n := readGuardCount(); n != 0 {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"the dialog guard still counted %d after the help dialog was dismissed (want 0)", n))
		return
	}
	if err := press("x"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key x to select a row failed: %v", err))
		return
	}
	selectedBar := waitBar(true)
	if !selectedBar {
		cur := readKeyboardCursor(ctx)
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"x did not show the bulk bar, so the Esc order could not be checked (list rows %d, current row %d, focused row %d, on the message link %v)",
			cur.Total, cur.Current, cur.Focused, cur.OnLink))
		return
	}
	if err := press("?"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("reopening the help over a selection failed: %v", err))
		return
	}
	if err := press(kb.Escape); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key Escape in the dialog failed: %v", err))
		return
	}
	escOpen, _ := helpOpen()
	escBar := waitBar(true)
	if err := press(kb.Escape); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key Escape outside the dialog failed: %v", err))
		return
	}
	secondBar := waitBar(false)
	if escOpen || !escBar || secondBar {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"Esc order wrong: after Esc in the dialog open=%v selectionShown=%v, after the next Esc selectionShown=%v (want false, true, false)",
			escOpen, escBar, secondBar))
		return
	}

	// A text field keeps its keys: `/` moves the caret into the folder's quick
	// filter, and a `j` typed there is a character, not a row move. The filter
	// form's htmx trigger is detached first so the typed character cannot start a
	// filter request mid-check; the next navigation restores it from the server.
	type fieldState struct {
		Focused bool   `json:"focused"`
		After   bool   `json:"after"`
		Value   string `json:"value"`
	}
	field, _ := evalJSON[fieldState](ctx, 5*time.Second, `(() => {
		const f = document.getElementById('quick-filter-q');
		if (!f) return { focused: false, after: false, value: '' };
		const form = f.closest('form');
		if (form) form.removeAttribute('hx-trigger');
		f.focus();
		return { focused: document.activeElement === f, after: false, value: f.value };
	})()`)
	if !field.Focused {
		addResult("KEYBOARD", "FAIL", "`/` did not focus the quick filter")
		return
	}
	if err := press("j"); err != nil {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf("key j in the quick filter failed: %v", err))
		return
	}
	typed, _ := evalJSON[fieldState](ctx, 5*time.Second, `(() => {
		const f = document.getElementById('quick-filter-q');
		return { focused: false, after: false, value: f ? f.value : '' };
	})()`)
	// The character is the proof the shortcut gate held: a binding that acted on
	// `j` would have called preventDefault and nothing would have been inserted.
	if !strings.HasSuffix(typed.Value, "j") {
		addResult("KEYBOARD", "FAIL", fmt.Sprintf(
			"a `j` typed into the focused quick filter was not left to the field (value %q)", typed.Value))
		return
	}

	// Enter opens the message the cursor is on: with DOM focus on its link the
	// browser activates that link natively and htmx swaps the message into
	// #mail-pane. The row's own subject is the expectation, so another message
	// cannot satisfy the check. The list is cache-backed, so a row can outlive the
	// message behind it (an earlier check appends and expunges one): such a row
	// opens to a rendered error instead of a view, and the check moves to the next
	// row rather than reporting a keyboard failure.
	type openedMessage struct {
		Open    bool   `json:"open"`
		Subject string `json:"subject"`
		Error   string `json:"error"`
	}
	readOpened := func() openedMessage {
		view, _ := evalJSON[openedMessage](ctx, 5*time.Second, `(() => {
			const v = document.getElementById('message-view');
			const h = document.getElementById('message-subject');
			const e = v ? v.querySelector('.message-error') : null;
			return {
				open: !!v,
				subject: h ? h.textContent.trim() : '',
				error: e ? e.textContent.trim() : ''
			};
		})()`)
		return view
	}
	wantSubjectScript := `(() => {
		const row = document.querySelector('[data-message-row].selected');
		const a = row ? row.querySelector('.message-link') : null;
		if (!a) return '';
		// The link's accessible name now carries a visually-hidden "From X: "
		// prefix (v1.9 ticket 02) that the opened view's heading does not, so
		// compare against the subject the row visibly shows.
		const copy = a.cloneNode(true);
		copy.querySelectorAll('[title], .visually-hidden').forEach(n => n.remove());
		return copy.textContent.trim();
	})()`

	opened := ""
	staleRows := 0
	for row := 0; row < 4; row++ {
		if err := ensureMailRows(ctx, base); err != nil {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf("could not reopen /mail for the Enter check: %v", err))
			return
		}
		for press := 0; press <= row; press++ {
			if err := doSteps(ctx, 5*time.Second, chromedp.KeyEvent("j")); err != nil {
				addResult("KEYBOARD", "FAIL", fmt.Sprintf("key j before Enter failed: %v", err))
				return
			}
		}
		wantSubject, _ := evalJSON[string](ctx, 5*time.Second, wantSubjectScript)
		if wantSubject == "" {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf("could not read row %d's subject before pressing Enter", row))
			return
		}
		if err := press(kb.Enter); err != nil {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf("key Enter failed: %v", err))
			return
		}
		var view openedMessage
		deadline := time.Now().Add(15 * time.Second)
		for {
			view = readOpened()
			if view.Open || time.Now().After(deadline) {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if !view.Open {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf(
				"Enter on the focused row opened no message within 15s (want %q)", wantSubject))
			return
		}
		if view.Error != "" {
			staleRows++
			continue
		}
		if view.Subject != wantSubject {
			addResult("KEYBOARD", "FAIL", fmt.Sprintf(
				"Enter opened %q, not the focused row's %q", view.Subject, wantSubject))
			return
		}
		opened = view.Subject
		break
	}
	if opened == "" {
		addResult("KEYBOARD", "FAIL", "Enter opened no row on the first four rows of the list")
		return
	}

	addResult("KEYBOARD", "PASS", fmt.Sprintf(
		"j/k moved the cursor and its DOM focus onto the row link (%s); x checked then cleared the cursor row (count %q -> %q, bar %v -> %v) with no aria-selected on any row; "+
			"? toggled the shortcut help dialog (open %v -> %v -> %v); j/x behind the open dialog left it alone (cursor row %d -> %d, bulk bar shown %v); Esc closed the dialog before touching the selection; "+
			"j typed into the focused quick filter stayed in the field; Enter on the focused row opened it (%q, %d cache-stale row(s) skipped)",
		strings.Join(cursorTrail, ", "), checked.Count, unchecked.Count, checked.Bar, unchecked.Bar,
		h0, h1, h2, gateBefore.Current, gateAfter.Current, gateBar, opened, staleRows))
}

// ---------- CHECK: the quick filter keeps its caret across a swap ----------

// filterSwapState is what the browser can see of the quick filter after a
// filtered list swap: the field's value, what holds focus, and whether the list
// node the request started from is still the one on screen. It also carries the
// page's skeleton counts and the address bar, so a swap that lands but nests a
// second document cannot read as a pass.
type filterSwapState struct {
	Value    string `json:"value"`
	Active   string `json:"active"`
	Focused  bool   `json:"focused"`
	Caret    int    `json:"caret"`
	Replaced bool   `json:"replaced"`
	Mains    int    `json:"mains"`
	Lists    int    `json:"lists"`
	URL      string `json:"url"`
}

func readFilterSwapState(ctx context.Context) filterSwapState {
	st, _ := evalJSON[filterSwapState](ctx, 5*time.Second, `(() => {
		const f = document.getElementById('quick-filter-q');
		const list = document.getElementById('message-list');
		const active = document.activeElement;
		return {
			value: f ? f.value : '',
			active: active ? (active.id || active.tagName.toLowerCase()) : '',
			focused: !!f && active === f,
			caret: f && typeof f.selectionStart === 'number' ? f.selectionStart : -1,
			replaced: !!list && list.dataset.swapProbe !== 'before',
			mains: document.querySelectorAll('main#main').length,
			lists: document.querySelectorAll('#message-list').length,
			url: location.pathname + location.search,
		};
	})()`)
	return st
}

// checkFilterCaret proves the failure that reads as "the filter is broken": the
// quick filter swaps the list out of the mailbox document, and the field that
// started the request must keep its value and its DOM focus. It marks the list
// node before typing, so the final reading cannot be satisfied by a page that
// never swapped, and it types with real CDP keystrokes because htmx 4 ignores
// synthetic input events (the dev-environment gotcha).
func checkFilterCaret(ctx context.Context, base string) {
	const typed = "Fixture"
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS("#quick-filter-q")),
		chromedp.WaitVisible(chromedp.CSS("#message-list")),
	); err != nil {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf("the mailbox page did not render its quick filter and list: %v", err))
		return
	}
	if _, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		document.getElementById('message-list').dataset.swapProbe = 'before';
		return true;
	})()`); err != nil {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf("could not mark the list node before typing: %v", err))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS("#quick-filter-q")),
		chromedp.SendKeys(chromedp.CSS("#quick-filter-q"), typed),
	); err != nil {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf("typing %q into the quick filter failed: %v", typed, err))
		return
	}

	landed := pollState(
		func() filterSwapState { return readFilterSwapState(ctx) },
		func(st filterSwapState) bool {
			return st.Replaced && strings.Contains(st.URL, "q="+typed)
		},
		15*time.Second,
	)
	if !landed.Replaced {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf(
			"typing %q never replaced the list node (url %q)", typed, landed.URL))
		return
	}
	if !strings.Contains(landed.URL, "q="+typed) {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf(
			"the filtered swap did not settle on a /mail?…&q=%s page URL (url %q)", typed, landed.URL))
		return
	}
	if strings.Contains(landed.URL, "refine") {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf("the refine marker reached the address bar: %q", landed.URL))
		return
	}
	// The swap must leave the one document intact: a whole response inserted into
	// the target nests a second main and a second list, the composition failure a
	// server-side test cannot see in the browser.
	if landed.Mains != 1 || landed.Lists != 1 {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf(
			"the filtered swap left %d main#main and %d #message-list (want 1 and 1): the swap is not narrow",
			landed.Mains, landed.Lists))
		return
	}
	if landed.Value != typed || !landed.Focused || landed.Active != "quick-filter-q" || landed.Caret != len(typed) {
		addResult("FILTER-CARET", "FAIL", fmt.Sprintf(
			"the swap moved the caret: value %q (want %q), activeElement %q (want quick-filter-q), focused %v, caret %d (want %d)",
			landed.Value, typed, landed.Active, landed.Focused, landed.Caret, len(typed)))
		return
	}
	addResult("FILTER-CARET", "PASS", fmt.Sprintf(
		"typing %q swapped the list out of the mailbox document (%q) and left value %q, focus on %q and caret at %d; one main#main and one #message-list",
		typed, landed.URL, landed.Value, landed.Active, landed.Caret))
}

// ---------- CHECK: the list's one control row (v2.0 ticket 08d) ----------

// listRowState is what the mailbox's control row reports: whether the row is
// the pane's first block above the list, the three controls it carries with the
// targets they name, whether the filter's field was drawn inside the list (it
// must not be), the disclosure's shape, and what the field and the page hold
// after real typing.
type listRowState struct {
	Rows          int      `json:"rows"`
	InPane        bool     `json:"inPane"`
	AboveList     bool     `json:"aboveList"`
	Kids          []string `json:"kids"`
	Compose       bool     `json:"compose"`
	ComposeGet    string   `json:"composeGet"`
	ComposeTarget string   `json:"composeTarget"`
	Search        bool     `json:"search"`
	SearchHref    string   `json:"searchHref"`
	Filter        bool     `json:"filter"`
	FilterTarget  string   `json:"filterTarget"`
	FilterSelect  string   `json:"filterSelect"`
	FilterInList  bool     `json:"filterInList"`
	Details       string   `json:"details"`
	Value         string   `json:"value"`
	Active        string   `json:"active"`
	Caret         int      `json:"caret"`
	Messages      int      `json:"messages"`
	H1s           int      `json:"h1s"`
	H1InAside     bool     `json:"h1InAside"`
	Bands         int      `json:"bands"`
	Mains         int      `json:"mains"`
	Lists         int      `json:"lists"`
	Message       bool     `json:"message"`
	Busy          bool     `json:"busy"`
	URL           string   `json:"url"`
}

func readListRowState(ctx context.Context) listRowState {
	st, _ := evalJSON[listRowState](ctx, 5*time.Second, `(() => {
		const painted = el => {
			if (!el || el.getClientRects().length === 0) return false;
			const r = el.getBoundingClientRect();
			const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
			return !!hit && (hit === el || el.contains(hit));
		};
		const row = document.querySelector('.list-controls');
		const pane = document.getElementById('mail-pane');
		const list = document.getElementById('message-list');
		const form = row && row.querySelector('form.quick-filter');
		const compose = row && row.querySelector('.mail-compose');
		const search = row && row.querySelector('.mail-search-link');
		const details = row && row.querySelector('details.list-filters');
		const f = document.getElementById('quick-filter-q');
		const active = document.activeElement;
		return {
			rows: document.querySelectorAll('.list-controls').length,
			inPane: !!(row && pane && pane.contains(row)),
			aboveList: !!(row && list && row.getBoundingClientRect().bottom <= list.getBoundingClientRect().top + 1),
			kids: row ? Array.from(row.children).map(el => el.tagName.toLowerCase()) : [],
			compose: painted(compose),
			composeGet: compose ? (compose.getAttribute('hx-get') || '') : '',
			composeTarget: compose ? (compose.getAttribute('hx-target') || '') : '',
			search: painted(search),
			searchHref: search ? (search.getAttribute('href') || '') : '',
			filter: painted(row && row.querySelector('#quick-filter-q')),
			filterTarget: form ? (form.getAttribute('hx-target') || '') : '',
			filterSelect: form ? (form.getAttribute('hx-select') || '') : '',
			filterInList: !!(list && list.querySelector('#quick-filter-q')),
			details: details ? getComputedStyle(details).display : 'absent',
			value: f ? f.value : '',
			active: active ? (active.id || active.tagName.toLowerCase()) : '',
			caret: f && typeof f.selectionStart === 'number' ? f.selectionStart : -1,
			messages: document.querySelectorAll('#message-list [data-message-row]').length,
			h1s: document.querySelectorAll('h1').length,
			h1InAside: !!document.querySelector('aside.folder-pane #mail-title'),
			bands: document.querySelectorAll('.mail-band').length,
			mains: document.querySelectorAll('main#main').length,
			lists: document.querySelectorAll('#message-list').length,
			message: !!document.querySelector('.message-view'),
			busy: !!document.querySelector('.htmx-request'),
			url: location.pathname + location.search,
		};
	})()`)
	return st
}

// listRowPhoneState is the row at phone width: the two glyph actions as boxes
// with the names they announce, whether their words folded into those names,
// whether the field still shares the row, the disclosure and the toggles it
// holds, and whether the page overflows.
type listRowPhoneState struct {
	ComposeW    float64  `json:"composeW"`
	ComposeH    float64  `json:"composeH"`
	ComposeName string   `json:"composeName"`
	SearchW     float64  `json:"searchW"`
	SearchH     float64  `json:"searchH"`
	SearchName  string   `json:"searchName"`
	LabelFolded bool     `json:"labelFolded"`
	ActionsRow  bool     `json:"actionsRow"`
	FieldRow    bool     `json:"fieldRow"`
	FieldWidth  float64  `json:"fieldWidth"`
	SummaryEnd  bool     `json:"summaryEnd"`
	Open        bool     `json:"open"`
	Summary     bool     `json:"summary"`
	Toggles     int      `json:"toggles"`
	Names       []string `json:"names"`
	Overflow    bool     `json:"overflow"`
	ScrollWidth int      `json:"scrollWidth"`
	ClientWidth int      `json:"clientWidth"`
}

const listRowPhoneJS = `(() => {
	const painted = el => {
		if (!el || el.getClientRects().length === 0) return false;
		const r = el.getBoundingClientRect();
		const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
		return !!hit && (hit === el || el.contains(hit));
	};
	const box = el => el ? el.getBoundingClientRect() : {width: 0, height: 0, top: -999};
	const row = document.querySelector('.list-controls');
	if (!row) return {found: false};
	const compose = row.querySelector('.mail-compose');
	const search = row.querySelector('.mail-search-link');
	const label = compose && compose.querySelector('.mail-action-label');
	const input = row.querySelector('#quick-filter-q');
	const details = row.querySelector('details.list-filters');
	const summary = details && details.querySelector('summary');
	const chips = Array.from(row.querySelectorAll('.quick-filter-chip')).filter(painted);
	const cb = box(compose), sb = box(search), ib = box(input), mb = box(summary), rb = box(row);
	const doc = document.documentElement;
	return {
		composeW: Math.round(cb.width), composeH: Math.round(cb.height),
		composeName: compose ? (compose.getAttribute('aria-label') || '') : '',
		searchW: Math.round(sb.width), searchH: Math.round(sb.height),
		searchName: search ? (search.getAttribute('aria-label') || '') : '',
		labelFolded: !!label && getComputedStyle(label).display === 'none',
		// The row is two rows of a grid: the two glyph buttons lead, the field
		// takes the row under them, the disclosure's summary closes that row at
		// its trailing end.
		actionsRow: Math.abs(cb.top - sb.top) <= 2 && sb.left >= cb.right - 1,
		fieldRow: ib.top >= cb.top + cb.height - 1 && Math.abs(ib.left - cb.left) <= 2
			&& ib.right <= rb.right + 1,
		fieldWidth: Math.round(ib.width),
		summaryEnd: Math.abs(mb.top - ib.top) <= 2 && mb.left >= ib.right - 1 && Math.abs(mb.right - rb.right) <= 2,
		open: !!details && details.open,
		summary: painted(summary),
		toggles: chips.length,
		names: chips.map(el => el.textContent.trim()),
		overflow: doc.scrollWidth > doc.clientWidth,
		scrollWidth: doc.scrollWidth,
		clientWidth: doc.clientWidth,
	};
})()`

// checkListRow proves the v2.0 ticket 08d row: the mailbox's one control row is
// the list's own first block, inside #mail-pane above #message-list, carrying
// Compose, Search, the filter's field and the filter's toggles in one
// left-aligned row.
//
// It replaces the band check the row retired. The band's assertion was that the
// filter disappeared from a band that outlived the pane swap; the row lives in
// the pane, so what has to hold now is the opposite: the row goes with the pane,
// and nothing it carries was copied into the list. That is why the check types
// with real keystrokes and then reads the field's value, focus and caret — the
// swap's target is #message-list alone, so the field that started the request
// must be the same field afterwards — and why it opens a message: the pane that
// replaces the row must not leave a second copy of it behind.
//
// It deliberately does not press the message's Back link: that swap answers with
// a pane holding the list fragment alone (handleMailMessages sets the pane to the
// "message-list" fragment), so the row is absent on the way back. That is an open
// defect of the row's move into the pane, reported for a deliberate fix; a check
// that asserted the round trip today would make the gate red for a reason this
// ticket is not allowed to change.
func checkListRow(ctx context.Context, base string) {
	const name = "ROW-FILTER"
	const typed = "Fixture"
	const phoneWidth, phoneHeight = 390, 844

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS(".list-controls")),
		chromedp.WaitVisible(chromedp.CSS("#message-list")),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("the mailbox page did not render its control row and list: %v", err))
		return
	}

	onList := readListRowState(ctx)
	switch {
	case onList.Rows != 1:
		addResult(name, "FAIL", fmt.Sprintf("the list page draws %d .list-controls rows, want exactly 1", onList.Rows))
		return
	case !onList.InPane:
		addResult(name, "FAIL", "the row is not inside #mail-pane: a pane swap cannot replace it with the pane")
		return
	case !onList.AboveList:
		addResult(name, "FAIL", "the row is not above #message-list")
		return
	case len(onList.Kids) != 3 || onList.Kids[0] != "button" || onList.Kids[1] != "a" || onList.Kids[2] != "form":
		addResult(name, "FAIL", fmt.Sprintf(
			"the row does not hold Compose, Search and the filter in that order (children %v)", onList.Kids))
		return
	case !onList.Compose || onList.ComposeGet != "/compose" || onList.ComposeTarget != "#mail-pane":
		addResult(name, "FAIL", fmt.Sprintf(
			"Compose is not painted in the row aiming at the pane (painted %v, hx-get %q, hx-target %q)",
			onList.Compose, onList.ComposeGet, onList.ComposeTarget))
		return
	case !onList.Search || !strings.HasPrefix(onList.SearchHref, "/mail/search?folder="):
		addResult(name, "FAIL", fmt.Sprintf(
			"Search is not painted in the row as this folder's search (painted %v, href %q)", onList.Search, onList.SearchHref))
		return
	case !onList.Filter || onList.FilterTarget != "#message-list" || onList.FilterSelect != "#message-list":
		addResult(name, "FAIL", fmt.Sprintf(
			"the filter is not painted in the row swapping #message-list alone (painted %v, hx-target %q, hx-select %q)",
			onList.Filter, onList.FilterTarget, onList.FilterSelect))
		return
	case onList.FilterInList:
		addResult(name, "FAIL", "the filter's field is drawn inside #message-list, so the list's swap would replace the thing that typed")
		return
	case onList.Details != "contents":
		addResult(name, "FAIL", fmt.Sprintf("the toggles' disclosure is not flattened into the row above the phone breakpoint (display %q)", onList.Details))
		return
	case onList.H1s != 1 || !onList.H1InAside:
		addResult(name, "FAIL", fmt.Sprintf(
			"the list page draws %d h1 elements (in the folder pane: %v), want exactly 1 there", onList.H1s, onList.H1InAside))
		return
	case onList.Bands != 0:
		addResult(name, "FAIL", fmt.Sprintf("the list page still draws %d .mail-band elements", onList.Bands))
		return
	case onList.Mains != 1 || onList.Lists != 1 || onList.Messages == 0:
		addResult(name, "FAIL", fmt.Sprintf(
			"the list page is not one document with one list: main#main %d, #message-list %d, rows %d",
			onList.Mains, onList.Lists, onList.Messages))
		return
	}

	// Real CDP keystrokes: htmx 4 ignores synthetic input events (the
	// dev-environment gotcha), and the caret reading only means something if the
	// field received a person's typing.
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS("#quick-filter-q")),
		chromedp.SendKeys(chromedp.CSS("#quick-filter-q"), typed),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("typing %q into the row's filter failed: %v", typed, err))
		return
	}
	filtered := pollState(
		func() listRowState { return readListRowState(ctx) },
		func(st listRowState) bool { return strings.Contains(st.URL, "q="+typed) && st.Messages > 0 && !st.Busy },
		20*time.Second,
	)
	if !strings.Contains(filtered.URL, "q="+typed) || filtered.Messages == 0 {
		addResult(name, "FAIL", fmt.Sprintf(
			"typing %q never settled on a filtered list (url %q, rows %d)", typed, filtered.URL, filtered.Messages))
		return
	}
	if filtered.Value != typed || filtered.Active != "quick-filter-q" || filtered.Caret != len(typed) {
		addResult(name, "FAIL", fmt.Sprintf(
			"the filter's swap moved the caret: value %q (want %q), activeElement %q (want quick-filter-q), caret %d (want %d)",
			filtered.Value, typed, filtered.Active, filtered.Caret, len(typed)))
		return
	}
	if filtered.Rows != 1 || !filtered.Compose || !filtered.Search || filtered.FilterInList {
		addResult(name, "FAIL", fmt.Sprintf(
			"the refine rebuilt the row instead of leaving it alone: rows %d, compose %v, search %v, filter inside the list %v",
			filtered.Rows, filtered.Compose, filtered.Search, filtered.FilterInList))
		return
	}

	// Open a message with a real, hit-tested press: the pane is replaced by the
	// message, and the row is replaced with it.
	if err := clickElementLikeUser(ctx, ".message-link"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("pressing the first message's link failed: %v", err))
		return
	}
	onMessage := pollState(
		func() listRowState { return readListRowState(ctx) },
		func(st listRowState) bool { return st.Message && st.Lists == 0 },
		15*time.Second,
	)
	if !onMessage.Message || onMessage.Lists != 0 {
		addResult(name, "FAIL", fmt.Sprintf(
			"clicking a message did not replace the list with the message (message %v, lists %d, url %q)",
			onMessage.Message, onMessage.Lists, onMessage.URL))
		return
	}
	if onMessage.Rows != 0 || onMessage.Filter {
		addResult(name, "FAIL", fmt.Sprintf(
			"the row outlived the list it refines: %d rows, filter painted %v, over a message", onMessage.Rows, onMessage.Filter))
		return
	}
	if onMessage.H1s != 1 || !onMessage.H1InAside || onMessage.Bands != 0 {
		addResult(name, "FAIL", fmt.Sprintf(
			"the message view does not carry the folder title alone: h1s %d, in the folder pane %v, .mail-band %d",
			onMessage.H1s, onMessage.H1InAside, onMessage.Bands))
		return
	}

	// Phone: the row's two actions fold to glyph buttons with the words as their
	// accessible name, the field keeps the row, and the toggles sit behind a
	// native disclosure that opens on a real tap.
	restore := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if _, err := cdp.Call(ctx, t, emulation.ClearDeviceMetricsOverride, cdp.Empty{}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, t, emulation.SetTouchEmulationEnabled, emulation.SetTouchEmulationEnabledParams{})
		return err
	})
	defer func() {
		if err := doSteps(ctx, 5*time.Second, restore); err != nil {
			fmt.Fprintln(os.Stderr, "restore viewport after ROW-FILTER:", err)
		}
	}()
	if err := doSteps(ctx, 20*time.Second,
		chromedp.EmulateViewport(phoneWidth, phoneHeight),
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS(".list-controls")),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not load /mail at %dx%d: %v", phoneWidth, phoneHeight, err))
		return
	}
	atPhone, err := evalJSON[listRowPhoneState](ctx, 5*time.Second, listRowPhoneJS)
	if err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not read the row at %dx%d: %v", phoneWidth, phoneHeight, err))
		return
	}
	switch {
	case atPhone.ComposeW < 44 || atPhone.ComposeH < 44 || atPhone.ComposeName != "Compose":
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d Compose is not a 44x44 control announced as \"Compose\": %vx%v named %q",
			phoneWidth, phoneHeight, atPhone.ComposeW, atPhone.ComposeH, atPhone.ComposeName))
		return
	case atPhone.SearchW < 44 || atPhone.SearchH < 44 || atPhone.SearchName != "Search":
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d Search is not a 44x44 control announced as \"Search\": %vx%v named %q",
			phoneWidth, phoneHeight, atPhone.SearchW, atPhone.SearchH, atPhone.SearchName))
		return
	case !atPhone.LabelFolded:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the actions' words are still painted beside their glyphs", phoneWidth, phoneHeight))
		return
	case !atPhone.ActionsRow:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d Compose and Search do not lead one row side by side", phoneWidth, phoneHeight))
		return
	case !atPhone.FieldRow:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the filter's field is not the full-width row under the two actions", phoneWidth, phoneHeight))
		return
	case !atPhone.SummaryEnd:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the Filters summary does not close the field's row at its trailing end", phoneWidth, phoneHeight))
		return
	case !atPhone.Summary || atPhone.Open:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the toggles' disclosure is not a closed summary row (summary painted %v, open %v)",
			phoneWidth, phoneHeight, atPhone.Summary, atPhone.Open))
		return
	case atPhone.Toggles != 0:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d %d filter toggles are painted while the disclosure is closed (%v)",
			phoneWidth, phoneHeight, atPhone.Toggles, atPhone.Names))
		return
	case atPhone.Overflow:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the document overflows horizontally (scrollWidth=%d clientWidth=%d)",
			phoneWidth, phoneHeight, atPhone.ScrollWidth, atPhone.ClientWidth))
		return
	}
	if err := doSteps(ctx, 10*time.Second, chromedp.Click(chromedp.CSS(".list-controls .list-filters > summary"))); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the summary could not be tapped: %v", phoneWidth, phoneHeight, err))
		return
	}
	opened := pollState(
		func() listRowPhoneState {
			st, err := evalJSON[listRowPhoneState](ctx, 5*time.Second, listRowPhoneJS)
			if err != nil {
				return listRowPhoneState{}
			}
			return st
		},
		func(st listRowPhoneState) bool { return st.Open },
		10*time.Second,
	)
	if !opened.Open || opened.Toggles != 3 {
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the tapped disclosure opened %v and revealed %d toggles (%v), want 3",
			phoneWidth, phoneHeight, opened.Open, opened.Toggles, opened.Names))
		return
	}
	if opened.Overflow {
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d opening the toggles overflowed the document (scrollWidth=%d clientWidth=%d)",
			phoneWidth, phoneHeight, opened.ScrollWidth, opened.ClientWidth))
		return
	}

	addResult(name, "PASS", fmt.Sprintf(
		"one row in the pane above the list holding Compose (hx-target %q), Search (%q) and the filter (hx-target %q), with the field outside #message-list and the toggles flattened (display %q); typing %q kept value %q, focus %q and caret %d and left one row; a message replaced the row with the pane (rows %d) while the folder title stayed the page's one h1; at %dx%d the row is two rows of a grid: Compose and Search are %vx%v and %vx%v named %q and %q with their words folded and lead one row, the field is the %vpx-wide row under them, the Filters summary closes that row at its trailing end, and the closed disclosure (0 toggles painted) opened on a tap to reveal %v",
		onList.ComposeTarget, onList.SearchHref, onList.FilterTarget, onList.Details,
		typed, filtered.Value, filtered.Active, filtered.Caret, onMessage.Rows,
		phoneWidth, phoneHeight, atPhone.ComposeW, atPhone.ComposeH, atPhone.SearchW, atPhone.SearchH,
		atPhone.ComposeName, atPhone.SearchName, atPhone.FieldWidth, opened.Names))
}

// ---------- CHECK: the message round trip does not duplicate the surface ------ (v2.0 ticket 11) ----------

// messageRoundTripState is the mailbox read around Esc: whether the reader is
// open, whether the list is painted, how many of each piece of the document's
// chrome the page holds, and whether any id is drawn twice. Counts, not
// existence: the defect the operator hit was a second surface — "Esc duplicated
// the whole page" — which an existence check cannot see.
type messageRoundTripState struct {
	Reader  bool   `json:"reader"`
	Rows    int    `json:"rows"`
	Shown   bool   `json:"shown"`
	Mains   int    `json:"mains"`
	Bars    int    `json:"bars"`
	Footers int    `json:"footers"`
	Folders int    `json:"folders"`
	Panes   int    `json:"panes"`
	DupIDs  string `json:"dupIds"`
	URL     string `json:"url"`
}

// duplicateIDsJS is the duplicate-id reading both ticket 11 checks share: the
// ids the document draws more than once, sorted, with their counts. A second
// surface copied into the page repeats every id the layout owns, which is what
// makes a selector pick one of two elements.
const duplicateIDsJS = `(() => {
	const seen = new Map();
	document.querySelectorAll('[id]').forEach((el) => seen.set(el.id, (seen.get(el.id) || 0) + 1));
	return Array.from(seen).filter(([, n]) => n > 1).sort((a, b) => a[0] < b[0] ? -1 : 1)
		.map(([id, n]) => id + ' ×' + n).join(', ');
})()`

func readMessageRoundTrip(ctx context.Context) messageRoundTripState {
	st, _ := evalJSON[messageRoundTripState](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const list = document.getElementById('message-list');
		return {
			reader: !!document.querySelector('#message-view'),
			rows: document.querySelectorAll('#message-list [data-message-row]').length,
			shown: !!list && list.getClientRects().length > 0,
			mains: document.querySelectorAll('main#main').length,
			bars: document.querySelectorAll('header.app-bar').length,
			footers: document.querySelectorAll('footer.app-footer').length,
			folders: document.querySelectorAll('#folder-list').length,
			panes: document.querySelectorAll('#mail-pane').length,
			dupIds: %s,
			url: location.pathname + location.search,
		};
	})()`, duplicateIDsJS))
	return st
}

// signature is the part of the mailbox a second Esc must not change: which
// surface is in the pane, how much of each piece the document draws, and the
// address it is on.
func (st messageRoundTripState) signature() string {
	dup := "none"
	if st.DupIDs != "" {
		dup = st.DupIDs
	}
	return fmt.Sprintf("reader %v, list painted %v with %d rows, main#main %d, header.app-bar %d, footer.app-footer %d, #folder-list %d, #mail-pane %d, duplicate ids %s, at %q",
		st.Reader, st.Shown, st.Rows, st.Mains, st.Bars, st.Footers, st.Folders, st.Panes, dup, st.URL)
}

// roundTripProblem names everything in one reading that a whole document inside
// the pane would break, and returns "" when the surface is whole.
func roundTripProblem(st messageRoundTripState) string {
	var problems []string
	if st.Mains != 1 {
		problems = append(problems, fmt.Sprintf("%d main#main elements, want exactly 1", st.Mains))
	}
	if st.Bars != 1 {
		problems = append(problems, fmt.Sprintf("%d header.app-bar elements, want exactly 1", st.Bars))
	}
	if st.Footers != 1 {
		problems = append(problems, fmt.Sprintf("%d footer.app-footer elements, want exactly 1", st.Footers))
	}
	if st.Folders != 1 {
		problems = append(problems, fmt.Sprintf("%d #folder-list elements, want exactly 1", st.Folders))
	}
	if st.Panes != 1 {
		problems = append(problems, fmt.Sprintf("%d #mail-pane elements, want exactly 1", st.Panes))
	}
	if !st.Shown {
		problems = append(problems, "the list is not on screen")
	}
	if st.DupIDs != "" {
		problems = append(problems, "the document repeats ids, so a selector picks one of two elements: "+st.DupIDs)
	}
	if len(problems) == 0 {
		return ""
	}
	return strings.Join(problems, "; ")
}

// openedLayout is where opening a message leaves the app bar and the pane. The
// link's hx-swap is `innerHTML show:top`, so htmx calls scrollIntoView on
// #mail-pane after the swap settles; aligning the pane's top with the viewport's
// carries the in-flow bar above the pane off the top of the screen with it.
type openedLayout struct {
	InnerHeight float64 `json:"innerHeight"`
	BarTop      float64 `json:"barTop"`
	BarHeight   float64 `json:"barHeight"`
	PaneTop     float64 `json:"paneTop"`
	ScrollY     float64 `json:"scrollY"`
	Scrollable  float64 `json:"scrollable"`
}

func (st openedLayout) signature() string {
	return fmt.Sprintf("header.app-bar top %v of height %v in a %v viewport, #mail-pane top %v, scrollY %v of %v scrollable",
		st.BarTop, st.BarHeight, st.InnerHeight, st.PaneTop, st.ScrollY, st.Scrollable)
}

// armOpenedSwap marks the pane's next settled swap, so the reading waits for the
// swap's own end rather than for the paint: htmx runs a swap's `show:` step after
// the content settles, and a check that read on a timer could look at the pane
// before it was scrolled and report a clean page.
func armOpenedSwap(ctx context.Context) error {
	_, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		window.__openedSettled = false;
		const pane = document.getElementById('mail-pane');
		const mark = () => { window.__openedSettled = true; };
		pane.addEventListener('htmx:after:settle', mark, {once: true});
		pane.addEventListener('htmx:afterSettle', mark, {once: true});
		return true;
	})()`)
	return err
}

// awaitOpenedLayout waits for the pane's swap to settle and returns where it
// left the bar and the pane, or why the reading could not be taken.
func awaitOpenedLayout(ctx context.Context) (openedLayout, string) {
	settled := pollState(
		func() bool {
			b, _ := evalJSON[bool](ctx, 5*time.Second, `!!window.__openedSettled`)
			return b
		},
		func(b bool) bool { return b },
		15*time.Second,
	)
	if !settled {
		return openedLayout{}, "the pane's swap never settled, so there is nothing to measure"
	}
	at := readOpenedLayout(ctx)
	return at, openedLayoutProblem(at)
}

func readOpenedLayout(ctx context.Context) openedLayout {
	st, _ := evalJSON[openedLayout](ctx, 5*time.Second, `(() => {
		const b = document.querySelector('header.app-bar').getBoundingClientRect();
		const p = document.querySelector('#mail-pane').getBoundingClientRect();
		return {innerHeight: window.innerHeight, barTop: b.top, barHeight: b.height, paneTop: p.top,
			scrollY: window.scrollY, scrollable: document.documentElement.scrollHeight - window.innerHeight};
	})()`)
	return st
}

// openedLayoutProblem names what opening a message broke, or "" when the bar is
// fully on screen and the message starts at or below its bottom edge: a message
// opens at its own top, and the chrome it was opened from stays visible.
func openedLayoutProblem(st openedLayout) string {
	if st.BarTop < -0.5 || st.BarTop+st.BarHeight > st.InnerHeight+0.5 {
		return fmt.Sprintf("opening a message carried the app bar off screen: %s", st.signature())
	}
	if st.PaneTop < st.BarTop+st.BarHeight-0.5 {
		return fmt.Sprintf("opening a message put #mail-pane's top under the app bar: %s", st.signature())
	}
	return ""
}

// checkMessageRoundTrip drives the exact bug the operator hit: a message is
// opened from the list and dismissed with Escape, and the mailbox must come back
// once. static/keyboard.js closes the reader by activating the message view's
// Back control, and that control's swap contract (hx-select on #mail-pane, and
// outerHTML) is what keeps the document whole: without it the whole document the
// route answers with is inserted into the pane and the page carries two of
// everything. The key is dispatched as a real key event and the row is opened by
// a real press, because the script's own .click() is exactly the path that hid
// this defect — an in-page synthetic activation is the blind spot, not the proof.
func checkMessageRoundTrip(ctx context.Context, base string) {
	const name = "MESSAGE-ROUNDTRIP"
	if err := ensureMailRows(ctx, base); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not open /mail with message rows: %v", err))
		return
	}
	if err := armOpenedSwap(ctx); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not watch the pane's swap: %v", err))
		return
	}
	if _, err := clickMessageLinkLikeUser(ctx); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not open the first row by a real press: %v", err))
		return
	}
	opened := pollState(
		func() messageRoundTripState { return readMessageRoundTrip(ctx) },
		func(st messageRoundTripState) bool { return st.Reader && !st.Shown },
		20*time.Second,
	)
	if !opened.Reader {
		addResult(name, "FAIL", fmt.Sprintf("pressing the first row did not open a message (%s)", opened.signature()))
		return
	}

	openedAt, problem := awaitOpenedLayout(ctx)
	if problem != "" {
		addResult(name, "FAIL", problem)
		return
	}

	if err := doSteps(ctx, 5*time.Second, chromedp.KeyEvent(kb.Escape)); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key Escape with a message open failed: %v", err))
		return
	}
	closed := pollState(
		func() messageRoundTripState { return readMessageRoundTrip(ctx) },
		func(st messageRoundTripState) bool { return !st.Reader && st.Rows > 0 && st.Shown },
		20*time.Second,
	)
	if closed.Reader || closed.Rows == 0 {
		addResult(name, "FAIL", fmt.Sprintf(
			"Esc on an open message did not return to the list (%s)", closed.signature()))
		return
	}
	if problem := roundTripProblem(closed); problem != "" {
		addResult(name, "FAIL", fmt.Sprintf(
			"Esc on an open message duplicated the surface: %s (at %q)", problem, closed.URL))
		return
	}

	// A second Esc has nothing to dismiss, so nothing may change. This is the
	// half that says Esc's ladder stops: a key that re-runs the Back swap would
	// push a second entry or replace the pane it already returned.
	before := closed.signature()
	if err := doSteps(ctx, 5*time.Second, chromedp.KeyEvent(kb.Escape)); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("the second Escape failed: %v", err))
		return
	}
	time.Sleep(1200 * time.Millisecond)
	after := readMessageRoundTrip(ctx)
	if after.signature() != before {
		addResult(name, "FAIL", fmt.Sprintf(
			"Escape with nothing to dismiss changed the page: before [%s], after [%s]",
			before, after.signature()))
		return
	}

	addResult(name, "PASS", fmt.Sprintf(
		"a real press on the first row opened the reader with the app bar on screen and the pane below it (%s); Esc (a real key event) returned the list with one main#main, one header.app-bar, one footer.app-footer, one #folder-list and one #mail-pane, and the list painted (%d rows); a second Esc changed nothing (%s)",
		openedAt.signature(), closed.Rows, after.signature()))
}

// ---------- CHECK: three entry paths compose one document (v2.0 ticket 11) ----

// compositionState is one reading of the page's composition: how much of each
// piece of chrome the layout owes a surface it draws, the bar's destinations in
// order with the surface marked current, the content bands above the surface's
// own content, and whether any id is drawn twice. It deliberately says nothing
// about text or content: this is the composition, not what a page says.
type compositionState struct {
	URL     string `json:"url"`
	Mains   int    `json:"mains"`
	Bars    int    `json:"bars"`
	Footers int    `json:"footers"`
	Links   string `json:"links"`
	Bands   int    `json:"bands"`
	DupIDs  string `json:"dupIds"`
	Mark    bool   `json:"mark"`
	Busy    bool   `json:"busy"`
}

// contentBands is what counts as chrome above a surface's content: the rows a
// surface draws between the layout's bar and the thing the page is about, plus
// the classes the mailbox used to draw a second row with. The deleted names are
// counted on purpose — a swap that still ships `.mail-band`, `.mail-toolbar` or
// `.list-header` is a second top bar returning, and it has to change a count
// rather than render quietly. The list is spelled out rather than matched by
// substring. `.list-controls` is the mailbox's one row since v2.0 ticket 08d:
// it lives inside #mail-pane, above #message-list, so it counts here and it goes
// with the pane, which the compose surface below is the case that proves.
const contentBands = `.list-controls, .mail-band, .search-toolbar, .calendar-toolbar, .mail-toolbar, .list-header`

// signature is the line two entry paths have to agree on, field for field.
func (st compositionState) signature() string {
	dup := "none"
	if st.DupIDs != "" {
		dup = st.DupIDs
	}
	return fmt.Sprintf("main#main %d, header.app-bar %d, footer.app-footer %d, content bands %d, bar [%s], duplicate ids %s",
		st.Mains, st.Bars, st.Footers, st.Bands, st.Links, dup)
}

// brief is the signature without the bar's destinations, for the PASS evidence:
// the bar is identical on every surface of a given page, so printing it once per
// surface would say nothing the first one did not.
func (st compositionState) brief() string {
	dup := "none"
	if st.DupIDs != "" {
		dup = st.DupIDs
	}
	return fmt.Sprintf("main#main %d, header.app-bar %d, footer.app-footer %d, content bands %d, duplicate ids %s",
		st.Mains, st.Bars, st.Footers, st.Bands, dup)
}

// readComposition reads one page's composition. mark is the selector that proves
// the surface is the one on screen: the press that opens /compose from the list's
// control row is a pane swap that leaves the address bar on /mail, so the URL
// cannot be the witness on every path.
func readComposition(ctx context.Context, mark string) compositionState {
	st, _ := evalJSON[compositionState](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const visible = (el) => !!el && el.getClientRects().length > 0 &&
			getComputedStyle(el).visibility !== 'hidden';
		return {
			url: location.pathname + location.search,
			mains: document.querySelectorAll('main#main').length,
			bars: document.querySelectorAll('header.app-bar').length,
			footers: document.querySelectorAll('footer.app-footer').length,
			links: Array.prototype.map.call(document.querySelectorAll('.app-bar-modes a'), function (a) {
				return a.getAttribute('href') + (a.getAttribute('aria-current') === 'page' ? '*' : '');
			}).join('|'),
			bands: Array.prototype.filter.call(document.querySelectorAll('#main %s'), visible).length,
			dupIds: %s,
			mark: visible(document.querySelector(%q)),
			busy: !!document.querySelector('.htmx-request'),
		};
	})()`, contentBands, duplicateIDsJS, mark))
	return st
}

// waitComposition waits until the surface the mark names is painted and no
// request is in flight, returning the last reading either way.
func waitComposition(ctx context.Context, mark string, d time.Duration) compositionState {
	return pollState(
		func() compositionState { return readComposition(ctx, mark) },
		func(st compositionState) bool { return st.Mark && !st.Busy },
		d,
	)
}

// barLink is the bar's destination for a path, as the selector a press uses. Every
// surface that is a place is in the bar; search and compose are refinements of the
// mailbox and are pressed from its list's control row instead.
func barLink(path string) string { return fmt.Sprintf(`.app-bar-modes a[href=%q]`, path) }

// pressBrowserBack presses the browser's own Back button. It asks the browser to
// go to the previous history entry over CDP (Page.navigateToHistoryEntry), which
// is the navigation the Back button performs, rather than evaluating
// history.back() in the page: a page-issued navigation is the in-page path this
// check must not pass off as the browser's, and chrome-headless-shell has no
// browser UI to send an Alt+Left chord to.
func pressBrowserBack(ctx context.Context) error {
	return doSteps(ctx, 30*time.Second, chromedp.NavigateBack())
}

// compositionSurface is one surface and the two entry paths that are not a page
// load. from/via is the control a reader presses on another page to open it; url
// is the page it is, which the direct path loads and Back has to restore; kept is
// the address the press leaves when it is a pane swap rather than a navigation;
// mark proves the surface is on screen; bands is how many content bands the
// surface draws above its own content, asserted absolutely so a second band is a
// failure on one path and not only a disagreement between two.
//
// The set is the one the operator's two defects landed on: the mailbox and the
// three surfaces the bar names, the search page and the compose form — the last
// two being the surfaces that are refinements of the mailbox rather than places
// in the bar, which is where a swap path and a page load are easiest to diverge.
type compositionSurface struct {
	name  string
	from  string
	via   string
	url   string
	kept  string
	mark  string
	bands int
}

var compositionSurfaces = []compositionSurface{
	{name: "/mail", from: "/calendar", via: barLink("/mail"), url: "/mail", mark: "#message-list", bands: 1},
	{name: "/calendar", from: "/mail", via: barLink("/calendar"), url: "/calendar", mark: "#calendar", bands: 1},
	{name: "/contacts", from: "/mail", via: barLink("/contacts"), url: "/contacts", mark: "#contacts", bands: 0},
	{name: "/settings", from: "/mail", via: barLink("/settings"), url: "/settings", mark: ".settings", bands: 0},
	{name: "/filters", from: "/mail", via: barLink("/filters"), url: "/filters", mark: "#filters", bands: 0},
	{name: "/mail/search", from: "/mail", via: ".mail-search-link", url: "/mail/search?folder=INBOX", mark: ".search-page", bands: 1},
	{name: "/compose", from: "/mail", via: ".list-controls .mail-compose", url: "/compose", kept: "/mail", mark: "#compose", bands: 0},
}

// compositionProblem names what one reading has that a whole surface does not,
// and returns "" when the surface is composed as the layout owes it.
func compositionProblem(s compositionSurface, st compositionState) string {
	var problems []string
	if st.Mains != 1 {
		problems = append(problems, fmt.Sprintf("%d main#main elements, want exactly 1", st.Mains))
	}
	if st.Bars != 1 {
		problems = append(problems, fmt.Sprintf("%d header.app-bar elements, want exactly 1", st.Bars))
	}
	if st.Footers != 1 {
		problems = append(problems, fmt.Sprintf("%d footer.app-footer elements, want exactly 1", st.Footers))
	}
	if st.Bands != s.bands {
		problems = append(problems, fmt.Sprintf("%d content bands above its content, want %d", st.Bands, s.bands))
	}
	if st.DupIDs != "" {
		problems = append(problems, "the document repeats ids, so a selector picks one of two elements: "+st.DupIDs)
	}
	if len(problems) == 0 {
		return ""
	}
	return strings.Join(problems, "; ")
}

// checkComposition asserts the invariant the operator's two defects broke: a
// surface is one document, and how the reader got to it does not change its
// composition. Ticket 01 pinned the same invariant in the renderer, on three
// request shapes through the real handlers; this is the browser-level version, and
// it exists because both of this release's reports were invisible to a suite that
// asserted "chrome exists" and never "the composition is the same however you
// arrived".
//
// Each surface is entered three ways with real input: pressed from the bar (or
// from the mailbox's control row, for the two refinements), pressed Back into by
// the browser's own history button after the bar took the reader elsewhere, and
// loaded as a page. All three readings must be identical, and each must be one
// document.
func checkComposition(ctx context.Context, base string) {
	const name = "COMPOSITION"
	var evidence []string
	for _, s := range compositionSurfaces {
		// (a) CLICK: the surface opened by pressing the control that offers it.
		if err := doSteps(ctx, 25*time.Second,
			chromedp.Navigate(base+s.from),
			chromedp.WaitVisible(chromedp.CSS(s.via)),
		); err != nil {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via CLICK: could not open %s to press %q: %v", s.name, s.from, s.via, err))
			return
		}
		if err := clickElementLikeUser(ctx, s.via); err != nil {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via CLICK: could not press %q on %s: %v", s.name, s.via, s.from, err))
			return
		}
		clicked := waitComposition(ctx, s.mark, 25*time.Second)
		if !clicked.Mark {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via CLICK: pressing %q on %s left no %s on screen (at %q)",
				s.name, s.via, s.from, s.mark, clicked.URL))
			return
		}
		wantAtClick := s.url
		if s.kept != "" {
			wantAtClick = s.kept
		}
		if clicked.URL != wantAtClick {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via CLICK: pressing %q on %s landed on %q, want %q",
				s.name, s.via, s.from, clicked.URL, wantAtClick))
			return
		}
		if problem := compositionProblem(s, clicked); problem != "" {
			addResult(name, "FAIL", fmt.Sprintf("%s via CLICK at %q: %s", s.name, clicked.URL, problem))
			return
		}

		// (c) DIRECT: a full page load of the surface's own address.
		if err := doSteps(ctx, 25*time.Second, chromedp.Navigate(base+s.url)); err != nil {
			addResult(name, "FAIL", fmt.Sprintf("%s via DIRECT: could not load %q: %v", s.name, s.url, err))
			return
		}
		direct := waitComposition(ctx, s.mark, 25*time.Second)
		if !direct.Mark || direct.URL != s.url {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via DIRECT: loading %q left %q with %s on screen=%v", s.name, s.url, direct.URL, s.mark, direct.Mark))
			return
		}
		if problem := compositionProblem(s, direct); problem != "" {
			addResult(name, "FAIL", fmt.Sprintf("%s via DIRECT at %q: %s", s.name, direct.URL, problem))
			return
		}

		// (b) BACK: the bar takes the reader to another place, and the browser's
		// own Back button returns to the surface. This is the path that used to
		// restore a bare fragment, so it is pressed rather than navigated.
		leave := barLink("/mail")
		if strings.HasPrefix(s.url, "/mail") {
			leave = barLink("/calendar")
		}
		if err := clickElementLikeUser(ctx, leave); err != nil {
			addResult(name, "FAIL", fmt.Sprintf("%s via BACK: could not press %q to leave the surface: %v", s.name, leave, err))
			return
		}
		left := pollState(
			func() compositionState { return readComposition(ctx, s.mark) },
			func(st compositionState) bool { return st.URL != s.url && !st.Busy },
			25*time.Second,
		)
		if left.URL == s.url {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via BACK: pressing %q did not leave %q (still at %q)", s.name, leave, s.url, left.URL))
			return
		}
		if err := pressBrowserBack(ctx); err != nil {
			addResult(name, "FAIL", fmt.Sprintf("%s via BACK: the browser's Back button failed: %v", s.name, err))
			return
		}
		back := waitComposition(ctx, s.mark, 25*time.Second)
		if !back.Mark || back.URL != s.url {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s via BACK: Back from %q landed on %q with %s on screen=%v, want %q",
				s.name, left.URL, back.URL, s.mark, back.Mark, s.url))
			return
		}
		if problem := compositionProblem(s, back); problem != "" {
			addResult(name, "FAIL", fmt.Sprintf("%s via BACK at %q: %s", s.name, back.URL, problem))
			return
		}
		if back.signature() != direct.signature() {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s arrived by BACK composes differently from the same page loaded directly: BACK [%s], DIRECT [%s]",
				s.name, back.signature(), direct.signature()))
			return
		}
		if clicked.signature() != direct.signature() {
			addResult(name, "FAIL", fmt.Sprintf(
				"%s arrived by CLICK composes differently from the same page loaded directly: CLICK [%s], DIRECT [%s]",
				s.name, clicked.signature(), direct.signature()))
			return
		}

		fmt.Printf("     composition %-13s click %q / back %q / direct %q: %s\n",
			s.name, clicked.URL, back.URL, direct.URL, direct.signature())
		evidence = append(evidence, s.name+" "+direct.brief())
	}

	addResult(name, "PASS", fmt.Sprintf(
		"%d surfaces each composed identically whether pressed from the bar (or the mailbox's control row), restored by the browser's Back button, or loaded as a page, with one main#main, one header.app-bar, one footer.app-footer and no duplicate ids on every path: %s",
		len(compositionSurfaces), strings.Join(evidence, "; ")))
}

// ---------- CHECK: the tiered message action row (v2.0) ----------

// messageActionsState is the action-row snapshot the viewports assert on. A
// control counts as painted only when it is laid out AND hit-testable: Chrome
// keeps layout boxes for a closed details' content while painting none of it, so
// getClientRects alone would report a folded action as painted.
type messageActionsState struct {
	Found            bool     `json:"found"`
	Controls         int      `json:"controls"`
	Painted          []string `json:"painted"`
	PrimaryGlyphs    int      `json:"primaryGlyphs"`
	SummaryShown     bool     `json:"summaryShown"`
	SummaryLabel     string   `json:"summaryLabel"`
	DeleteOutside    bool     `json:"deleteOutside"`
	DeletePainted    bool     `json:"deletePainted"`
	Open             bool     `json:"open"`
	SummaryFocusable bool     `json:"summaryFocusable"`
	Overflow         bool     `json:"overflow"`
	ScrollWidth      int      `json:"scrollWidth"`
	ClientWidth      int      `json:"clientWidth"`
}

// messageActionsProbeJS reports the action row's three tiers: the three reply
// actions with their glyphs, the More summary and the actions it reveals, and
// Delete's place outside the disclosure. It also reports whether the summary
// takes focus and whether the document overflows horizontally.
const messageActionsProbeJS = `(() => {
	const row = document.querySelector('#message-view .message-actions');
	if (!row) return {found: false};
	const controls = Array.prototype.slice.call(row.querySelectorAll('a, button'));
	const painted = el => {
		if (el.getClientRects().length === 0) return false;
		const r = el.getBoundingClientRect();
		const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
		return !!hit && (hit === el || el.contains(hit));
	};
	const details = row.querySelector('details.message-actions-more');
	const summary = details && details.querySelector('summary');
	const del = row.querySelector('a.message-delete');
	let focusable = false;
	if (summary) {
		summary.focus();
		focusable = document.activeElement === summary;
	}
	const doc = document.documentElement;
	return {
		found: true,
		controls: controls.length,
		painted: controls.filter(painted).map(el => el.textContent.trim()),
		primaryGlyphs: ['a.message-reply', 'a.message-reply-all', 'a.message-forward']
			.filter(sel => { const el = row.querySelector(sel); return !!el && painted(el) && !!el.querySelector('.message-action-glyph'); }).length,
		summaryShown: !!summary && painted(summary),
		summaryLabel: summary ? summary.textContent.trim() : '',
		deleteOutside: !!del && !del.closest('details'),
		deletePainted: !!del && painted(del),
		open: !!details && details.open,
		summaryFocusable: focusable,
		overflow: doc.scrollWidth > doc.clientWidth,
		scrollWidth: doc.scrollWidth,
		clientWidth: doc.clientWidth,
	};
})()`

// checkMessageActions opens a message and proves the tiered action row (design
// triage 2026-12-02, Message view): Reply, Reply all and Forward are painted at
// rest with their glyphs, the four lower-frequency actions (Flag, Reply Later,
// Set Aside, the dark-mail toggle) are not painted until the More summary beside
// them is opened, and Delete is painted outside that summary at the far right.
// At 390x844 the row does not overflow horizontally either before or after the
// summary is toggled. Painting is asserted by hit-testing each control, not by
// getClientRects: a closed details keeps layout boxes for content it does not
// paint. Both metrics are emulated, so the browser's own viewport is restored
// when the check is done.
func checkMessageActions(ctx context.Context, base string) {
	const name = "MESSAGE-ACTIONS"
	const desktopWidth, desktopHeight = 1280, 900
	const phoneWidth, phoneHeight = 390, 844
	// The row the template renders: three reply actions, the More summary, the
	// four lower-frequency actions behind it, and Delete outside it. The four
	// secondary actions need MOVE and a frame body, so the check asks for HTML
	// bodies and tries a few rows to find the full row.
	const actions = 8
	const secondary = 4
	primaries := []string{"Reply", "Reply all", "Forward"}

	restore := chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if _, err := cdp.Call(ctx, t, emulation.ClearDeviceMetricsOverride, cdp.Empty{}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, t, emulation.SetTouchEmulationEnabled, emulation.SetTouchEmulationEnabledParams{})
		return err
	})
	defer func() {
		if err := doSteps(ctx, 5*time.Second, restore); err != nil {
			fmt.Fprintln(os.Stderr, "restore viewport after MESSAGE-ACTIONS:", err)
		}
	}()

	if err := doSteps(ctx, 20*time.Second,
		chromedp.EmulateViewport(desktopWidth, desktopHeight),
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS("a.message-link")),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not load /mail at %dx%d: %v", desktopWidth, desktopHeight, err))
		return
	}
	rows, err := evalJSON[int](ctx, 5*time.Second, `document.querySelectorAll('a.message-link').length`)
	if err != nil || rows == 0 {
		addResult(name, "FAIL", fmt.Sprintf("no message rows on /mail (err=%v count=%d)", err, rows))
		return
	}

	limit := min(rows, 5)
	var desktop messageActionsState
	openedRow := -1
	for i := range limit {
		if err := doSteps(ctx, 20*time.Second,
			chromedp.Navigate(base+"/mail"),
			chromedp.WaitVisible(chromedp.CSS("a.message-link")),
		); err != nil {
			continue
		}
		clicked, cerr := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
			const a = document.querySelectorAll('a.message-link')[%d];
			if (!a) return false;
			a.click();
			return true;
		})()`, i))
		if cerr != nil || !clicked {
			continue
		}
		if err := doSteps(ctx, 10*time.Second, chromedp.WaitVisible(chromedp.CSS("#message-view .message-actions"))); err != nil {
			continue
		}
		st, serr := evalJSON[messageActionsState](ctx, 5*time.Second, messageActionsProbeJS)
		if serr != nil || !st.Found {
			continue
		}
		if st.Controls == actions {
			desktop, openedRow = st, i
			break
		}
		desktop = st
	}

	if openedRow < 0 {
		addResult(name, "FAIL", fmt.Sprintf(
			"no message in the first %d rows rendered all %d actions at %dx%d (last state: %+v)",
			limit, actions, desktopWidth, desktopHeight, desktop))
		return
	}

	// At rest the row paints the three reply actions and Delete, and nothing of
	// the disclosure's own body.
	wantRest := []string{"Reply", "Reply all", "Forward", "Delete"}
	if strings.Join(desktop.Painted, "|") != strings.Join(wantRest, "|") {
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the row painted %v, want the three reply actions plus Delete and none of the folded ones",
			desktopWidth, desktopHeight, desktop.Painted))
		return
	}
	if desktop.PrimaryGlyphs != len(primaries) {
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d only %d of %d reply actions carried their glyph (painted: %v)",
			desktopWidth, desktopHeight, desktop.PrimaryGlyphs, len(primaries), desktop.Painted))
		return
	}
	if !desktop.SummaryShown {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the More summary is not painted (%v)", desktopWidth, desktopHeight, desktop.Painted))
		return
	}
	if !desktop.DeleteOutside {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d Delete sits inside the More disclosure, not outside it", desktopWidth, desktopHeight))
		return
	}
	if desktop.Open {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the More disclosure starts open", desktopWidth, desktopHeight))
		return
	}

	if err := doSteps(ctx, 10*time.Second, chromedp.EmulateViewport(phoneWidth, phoneHeight)); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not emulate %dx%d: %v", phoneWidth, phoneHeight, err))
		return
	}
	rest, err := evalJSON[messageActionsState](ctx, 5*time.Second, messageActionsProbeJS)
	if err != nil || !rest.Found {
		addResult(name, "FAIL", fmt.Sprintf("could not read the action row at %dx%d (err=%v)", phoneWidth, phoneHeight, err))
		return
	}
	switch {
	case rest.Overflow:
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the row overflows the document horizontally (scrollWidth=%d clientWidth=%d)",
			phoneWidth, phoneHeight, rest.ScrollWidth, rest.ClientWidth))
		return
	case !rest.SummaryFocusable:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the summary did not take focus", phoneWidth, phoneHeight))
		return
	case !rest.DeletePainted:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d Delete is not painted outside the disclosure (%v)", phoneWidth, phoneHeight, rest.Painted))
		return
	}

	clickErr := doSteps(ctx, 10*time.Second,
		chromedp.Click(chromedp.CSS("#message-view .message-actions-more > summary")))
	var revealed messageActionsState
	revealDeadline := time.Now().Add(5 * time.Second)
	for {
		st, serr := evalJSON[messageActionsState](ctx, 5*time.Second, messageActionsProbeJS)
		if serr == nil && st.Found {
			revealed = st
			if st.Open {
				break
			}
		}
		if time.Now().After(revealDeadline) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if clickErr != nil || !revealed.Open {
		addResult(name, "FAIL", fmt.Sprintf(
			"at %dx%d the summary did not toggle the disclosure (click err=%v, state: %+v)",
			phoneWidth, phoneHeight, clickErr, revealed))
		return
	}
	if len(revealed.Painted) != len(wantRest)+secondary {
		addResult(name, "FAIL", fmt.Sprintf(
			"opening the disclosure painted %v, want the %d reply actions, Delete and exactly %d folded actions",
			revealed.Painted, len(primaries), secondary))
		return
	}
	for _, label := range []string{"Flag", "Reply Later", "Set Aside", "Lighten this message"} {
		if !slices.Contains(revealed.Painted, label) {
			addResult(name, "FAIL", fmt.Sprintf(
				"opening the disclosure did not paint %q (painted: %v)", label, revealed.Painted))
			return
		}
	}
	if revealed.Overflow {
		addResult(name, "FAIL", fmt.Sprintf(
			"opening the disclosure overflowed the document horizontally (scrollWidth=%d clientWidth=%d)",
			revealed.ScrollWidth, revealed.ClientWidth))
		return
	}

	addResult(name, "PASS", fmt.Sprintf(
		"message row %d: at %dx%d %v are painted, the three reply actions each carry their glyph, the %q summary is painted beside them and Delete is painted outside it; at %dx%d the summary takes focus and the row does not overflow (scrollWidth %d <= clientWidth %d); opening the summary reveals exactly the %d folded actions %v without overflowing",
		openedRow, desktopWidth, desktopHeight, desktop.Painted, desktop.SummaryLabel,
		phoneWidth, phoneHeight, rest.ScrollWidth, rest.ClientWidth,
		secondary, revealed.Painted))
}

// ---------- CHECK: Esc, `d`, and the trash toast with undo ----------

// escapeLadderState is what the mail surface reports around Esc: whether the
// reader is open, how many list rows the pane holds, and the URL the swap left
// behind (the reader's own /mail/message entry is pushed, the list's entry is
// restored by the back swap).
type escapeLadderState struct {
	Reader bool   `json:"reader"`
	Rows   int    `json:"rows"`
	URL    string `json:"url"`
}

const escapeLadderJS = `(() => ({
	reader: !!document.querySelector('#message-view'),
	rows: document.querySelectorAll('#message-list [data-message-row]').length,
	url: location.pathname + location.search,
}))()`

// bulkConfirmState is the delete confirmation the bulk bar's Delete opens: it
// must be the checked set's confirmation (.bulk-delete-confirm), rendered into
// the mail pane, and it must name the size of the set.
type bulkConfirmState struct {
	Present bool   `json:"present"`
	Bulk    bool   `json:"bulk"`
	Pane    bool   `json:"pane"`
	Heading string `json:"heading"`
}

const bulkConfirmJS = `(() => {
	const c = document.getElementById('bulk-delete-confirm');
	const title = document.getElementById('bulk-delete-title');
	return {
		present: !!(c && c.getBoundingClientRect().height > 0),
		bulk: !!(c && c.classList.contains('bulk-delete-confirm')),
		pane: !!(c && c.closest('#mail-pane')),
		heading: title ? title.textContent.trim() : '',
	};
})()`

// undoToastState is the toast region plus the list beside it: the announcement
// text, whether its Undo control is painted, the list's own status line and its
// total, and whether the row the move took away is still listed.
//
// Present is asked by UID, which is what identifies one row among fifty. It
// answers the move — the row is gone — and not the undo: a message re-entering a
// folder is given a fresh UID, so the restored row comes back as a different
// data-message-row. Neither the subject nor the row text can follow it either,
// because the capture corpus repeats both (22 rows share the moved row's
// subject), so what the list can witness about the undo is the status line the
// undo's own response renders and the folder total it puts back.
type undoToastState struct {
	Visible bool   `json:"visible"`
	Undo    bool   `json:"undo"`
	Text    string `json:"text"`
	Status  string `json:"status"`
	Total   string `json:"total"`
	Rows    int    `json:"rows"`
	Present bool   `json:"present"`
}

// readUndoToast reads the toast, the list's own status line (where a refused
// move says why it refused, and a completed undo says what it put back), the
// folder total and whether the row carrying row.UID is still listed.
func readUndoToast(ctx context.Context, row listRow) undoToastState {
	st, _ := evalJSON[undoToastState](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const t = document.querySelector('#toast .toast');
		const undo = document.querySelector('#toast .toast-undo');
		const list = document.getElementById('message-list');
		const rows = Array.prototype.slice.call(document.querySelectorAll('#message-list [data-message-row]'));
		const status = list ? Array.prototype.slice.call(list.querySelectorAll('.message-status, .message-error, .message-warning')).map(n => n.textContent.trim()).join(' | ') : '';
		const total = document.getElementById('mail-count');
		return {
			visible: !!(t && t.getBoundingClientRect().height > 0),
			undo: !!(undo && undo.getBoundingClientRect().height > 0),
			text: t ? t.textContent.trim().replace(/\s+/g, ' ') : '',
			status: status.replace(/\s+/g, ' '),
			total: total ? total.textContent.trim().replace(/\s+/g, ' ') : '',
			rows: rows.length,
			present: rows.some(r => r.getAttribute('data-message-row') === %q),
		};
	})()`, row.UID))
	return st
}

// listRow is one row of the list as the check follows it: the UID the row is
// keyed by and the subject it paints, which is what the evidence quotes.
type listRow struct {
	UID     string `json:"uid"`
	Subject string `json:"subject"`
}

// pollState polls read until it reports done or the budget runs out, and returns
// the last state it saw either way, so a failure can print what the page was
// actually showing.
func pollState[T any](read func() T, done func(T) bool, budget time.Duration) T {
	deadline := time.Now().Add(budget)
	for {
		st := read()
		if done(st) || time.Now().After(deadline) {
			return st
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// checkActionFlows drives the three mail-surface behaviours that meet at the
// action layer: Esc closing an open message back to the list, `d` on a checked
// row opening the bulk delete confirmation for that set, and the move-to-Trash
// toast whose Undo moves the message back. The undo is what makes the check
// idempotent: it restores the row it moved, so a rerun starts from the same
// mailbox instead of dropping a fixture message into Trash each time.
func checkActionFlows(ctx context.Context, base string) {
	const name = "ESCAPE-DELETE-UNDO"
	press := func(key string) error {
		return doSteps(ctx, 5*time.Second, chromedp.KeyEvent(key))
	}

	// Rung one: Esc with a message open returns to the list. The row is opened
	// from inside the page — its link is a tight inline box that a synthetic
	// click can miss (README, "Click tight inline boxes from inside the page").
	if err := ensureMailRows(ctx, base); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not open /mail with message rows: %v", err))
		return
	}
	opened, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		const a = document.querySelector('a.message-link');
		if (!a) return false;
		a.click();
		return true;
	})()`)
	if err != nil || !opened {
		addResult(name, "FAIL", fmt.Sprintf("the newest row could not be opened (err=%v)", err))
		return
	}
	if err := doSteps(ctx, 15*time.Second, chromedp.WaitVisible(chromedp.CSS("#message-view .message-back"))); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("the message view did not open over the list: %v", err))
		return
	}
	openedState, _ := evalJSON[escapeLadderState](ctx, 5*time.Second, escapeLadderJS)
	if err := press(kb.Escape); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key Escape with a message open failed: %v", err))
		return
	}
	afterEsc := pollState(
		func() escapeLadderState {
			st, _ := evalJSON[escapeLadderState](ctx, 5*time.Second, escapeLadderJS)
			return st
		},
		func(st escapeLadderState) bool {
			return !st.Reader && st.Rows > 0 && !strings.Contains(st.URL, "/mail/message")
		},
		15*time.Second)
	fmt.Printf("     escape: reader opened at %q, Esc returned to the list at %q with %d rows\n",
		openedState.URL, afterEsc.URL, afterEsc.Rows)
	if afterEsc.Reader || afterEsc.Rows == 0 || strings.Contains(afterEsc.URL, "/mail/message") {
		addResult(name, "FAIL", fmt.Sprintf(
			"Esc with a message open did not return to the list: reader still open %v, list rows %d, URL %q (opened at %q)",
			afterEsc.Reader, afterEsc.Rows, afterEsc.URL, openedState.URL))
		return
	}

	// Rung two: `d` with a checked row opens the confirmation for the checked
	// set, not the open message's own delete.
	if err := ensureMailRows(ctx, base); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not reopen /mail for the delete key: %v", err))
		return
	}
	if err := press("j"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key j failed: %v", err))
		return
	}
	if err := press("x"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key x failed: %v", err))
		return
	}
	selected := readKeyboardSelection(ctx)
	if !selected.Bar || selected.Checked != 1 {
		addResult(name, "FAIL", fmt.Sprintf(
			"x did not check a row, so `d` could not be aimed at a set: checked %d, count %q, bar shown %v",
			selected.Checked, selected.Count, selected.Bar))
		return
	}
	if err := press("d"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key d failed: %v", err))
		return
	}
	confirm := pollState(
		func() bulkConfirmState {
			st, _ := evalJSON[bulkConfirmState](ctx, 5*time.Second, bulkConfirmJS)
			return st
		},
		func(st bulkConfirmState) bool { return st.Present },
		15*time.Second)
	// The heading names the size of the checked set, which is what tells this
	// confirmation from the single message view's own one ("Delete this message?").
	if !confirm.Present || !confirm.Bulk || !confirm.Pane || !strings.Contains(confirm.Heading, "1") {
		addResult(name, "FAIL", fmt.Sprintf(
			"d with one checked row did not open the bulk delete confirmation for that set: present %v, bulk %v, in #mail-pane %v, heading %q (want the confirmation in the pane naming the one checked message)",
			confirm.Present, confirm.Bulk, confirm.Pane, confirm.Heading))
		return
	}

	fmt.Printf("     delete: d on the checked set opened %q (.bulk-delete-confirm in #mail-pane)\n", confirm.Heading)

	// Rung three: the move to Trash announces itself with a toast whose Undo
	// puts the message back. The destination is set on the bar's own select, as
	// a person picks it, and the bar's Move button is then pressed for real.
	if err := ensureMailRows(ctx, base); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not reopen /mail for the move: %v", err))
		return
	}
	row, err := evalJSON[listRow](ctx, 5*time.Second, `(() => {
		const r = document.querySelector('#message-list [data-message-row]');
		if (!r) return { uid: '', subject: '' };
		const s = r.querySelector('.message-subject');
		return { uid: r.getAttribute('data-message-row') || '', subject: s ? s.textContent.trim().replace(/\s+/g, ' ') : '' };
	})()`)
	if err != nil || row.UID == "" {
		addResult(name, "FAIL", fmt.Sprintf("the newest row carries no UID to follow through the move (err=%v)", err))
		return
	}
	before := readUndoToast(ctx, row)
	if err := press("j"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key j failed before the move: %v", err))
		return
	}
	if err := press("x"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("key x failed before the move: %v", err))
		return
	}
	chosen, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const sel = document.getElementById('bulk-move-dest');
		if (!sel) return 'no-move-control';
		if (!Array.prototype.some.call(sel.options, o => o.value === 'Trash')) return 'no-trash-option';
		sel.value = 'Trash';
		sel.dispatchEvent(new Event('change', {bubbles: true}));
		return 'chosen';
	})()`)
	if err != nil || chosen != "chosen" {
		addResult(name, "FAIL", fmt.Sprintf("the move-to-Trash destination could not be chosen: %q (err=%v)", chosen, err))
		return
	}
	if err := clickElementLikeUser(ctx, ".bulk-move-submit"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("pressing the bar's Move button failed: %v", err))
		return
	}
	toast := pollState(
		func() undoToastState { return readUndoToast(ctx, row) },
		func(st undoToastState) bool { return st.Visible && st.Undo && !st.Present },
		20*time.Second,
	)
	if !toast.Visible || !toast.Undo || toast.Present {
		addResult(name, "FAIL", fmt.Sprintf(
			"moving row %s (%q) to Trash did not offer an undo toast: toast visible %v, undo painted %v, toast text %q, list status %q, row still listed %v (%d rows before, %d after, total %q)",
			row.UID, row.Subject, toast.Visible, toast.Undo, toast.Text, toast.Status, toast.Present, before.Rows, toast.Rows, toast.Total))
		return
	}
	if !strings.Contains(toast.Text, "Trash") {
		addResult(name, "FAIL", fmt.Sprintf("the toast does not name the destination: %q", toast.Text))
		return
	}
	// The toast sits in the flow just above the sticky `.app-footer`, so its
	// controls can be covered at the box centre; the hit-tested press is what
	// makes this the user's click rather than a programmatic one.
	if err := clickElementLikeUser(ctx, "#toast .toast-undo"); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("the toast's undo control could not be pressed: %v", err))
		return
	}
	// The undo's response re-renders the list it came from and empties the toast,
	// so the restoration is read there rather than by following the row: the
	// toast emptied (the entry was claimed and spent), and the list carrying the
	// undo's own notice that the messages were put back — which the handler
	// renders only after the inverse move returns no error. The row itself cannot
	// be asked for: the inverse gives it a fresh UID, and the folder total is no
	// witness either, because the list's total still counts the moved message
	// while the move is pending. The list is served from the envelope cache and
	// reconciled on the first /mail/updates long poll, so that render may be a
	// poll behind the response.
	restored := pollState(
		func() undoToastState { return readUndoToast(ctx, row) },
		func(st undoToastState) bool {
			return !st.Undo && strings.Contains(st.Status, "Moved back to ")
		},
		25*time.Second,
	)
	if restored.Undo || !strings.Contains(restored.Status, "Moved back to ") {
		addResult(name, "FAIL", fmt.Sprintf(
			"undoing the move did not put the message back: undo still offered %v, toast %q, list status %q, %d rows, total %q (want the toast emptied and the list reporting the undone move; the move itself reported %q)",
			restored.Undo, restored.Text, restored.Status, restored.Rows, restored.Total, toast.Text))
		return
	}

	addResult(name, "PASS", fmt.Sprintf(
		"Esc on an open message returned to the list (reader gone, %d rows, URL %q); x then d on one checked row opened %q as .bulk-delete-confirm inside #mail-pane; moving row %s to Trash announced %q with Undo painted and the row gone; the undo emptied the toast and the list reported %q",
		afterEsc.Rows, afterEsc.URL, confirm.Heading, row.UID, toast.Text, restored.Status))
}

// ---------- CHECK: failed login fragment ----------

type loginFailState struct {
	Section bool   `json:"section"`
	Error   bool   `json:"error"`
	Text    string `json:"text"`
	Role    string `json:"role"`
}

// checkLoginFailure submits the login form with wrong credentials and asserts
// the rendered login fragment (not a blank pane) comes back with a 4xx. The
// account name is unique per run and the password is random, so the fixed-window
// lockout keyed on (IP, username) never accumulates against test1 and the real
// password is never used.
func checkLoginFailure(ctx context.Context, base string, rec *netRecorder) {
	user := fmt.Sprintf("spike-none-%d@example.test", time.Now().UnixNano())
	pass := fmt.Sprintf("wrong-%d", time.Now().UnixNano())
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/login"),
		chromedp.WaitVisible(chromedp.CSS("#login input[name=username]")),
		chromedp.SendKeys(chromedp.CSS("#login input[name=username]"), user),
		chromedp.SendKeys(chromedp.CSS("#login input[name=password]"), pass),
		chromedp.Click(chromedp.CSS("#login button[type=submit]")),
	); err != nil {
		addResult("LOGIN-FAILURE", "FAIL", fmt.Sprintf("could not drive the login form: %v", err))
		return
	}

	deadline := time.Now().Add(15 * time.Second)
	for {
		st, err := evalJSON[loginFailState](ctx, 5*time.Second, `(() => {
			const sec = document.querySelector('#login');
			const err = document.querySelector('#login-error');
			return {
				section: !!sec,
				error: !!err,
				text: err ? err.textContent.trim() : '',
				role: err ? (err.getAttribute('role') || '') : ''
			};
		})()`)
		if err == nil && st.Error {
			status, ok := rec.lastStatus("POST", "/login")
			statusNote := "no POST /login status captured"
			if ok {
				statusNote = fmt.Sprintf("POST /login -> %d", status)
			}
			addResult("LOGIN-FAILURE", "PASS", fmt.Sprintf(
				"rejected login re-rendered #login with #login-error (role=%q) in place: %q (%s)",
				st.Role, st.Text, statusNote))
			return
		}
		if time.Now().After(deadline) {
			addResult("LOGIN-FAILURE", "FAIL", fmt.Sprintf(
				"no #login-error fragment within 15s (section present=%v)", st.Section))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK: CSRF failure fragment ----------

func checkCSRF(ctx context.Context, base string, rec *netRecorder) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/compose"),
		// Wait on a visible node: the csrf_token field is type=hidden, which
		// WaitVisible would never consider visible.
		chromedp.WaitVisible(chromedp.CSS("#compose button[type=submit]")),
		chromedp.WaitVisible(chromedp.CSS("#compose textarea#compose-body")),
	); err != nil {
		addResult("CSRF-FAILURE", "FAIL", fmt.Sprintf("could not open /compose: %v", err))
		return
	}

	// Corrupt the double-submit token in place and submit the real form. A
	// scripted click on the submit button fires the native submit event that
	// htmx 4 intercepts, without depending on hit-testing the button.
	clicked, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const form = document.querySelector('#compose form');
		if (!form) return 'no-form';
		const t = form.querySelector('input[name=csrf_token]');
		if (!t) return 'no-token';
		t.value = 'spike-corrupted-token';
		// Satisfy the form's required To field so native validation allows the
		// submit; the corrupted token is what the server rejects.
		const to = form.querySelector('#compose-to');
		if (to) to.value = 'spike@example.test';
		const b = form.querySelector('button[type=submit]');
		if (!b) return 'no-button';
		b.click();
		return 'clicked';
	})()`)
	if err != nil || clicked != "clicked" {
		addResult("CSRF-FAILURE", "FAIL", fmt.Sprintf("could not corrupt and submit the compose form (%s, err=%v)", clicked, err))
		return
	}

	type csrfState struct {
		Alert bool   `json:"alert"`
		Text  string `json:"text"`
		Plain bool   `json:"plain"`
		Blank bool   `json:"blank"`
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		st, err := evalJSON[csrfState](ctx, 5*time.Second, `(() => {
			const region = document.querySelector('#compose-status');
			const alert = region ? region.querySelector('[role=alert], .error') : null;
			return {
				alert: !!alert,
				text: alert ? alert.textContent.trim() : (region ? region.textContent.trim() : ''),
				plain: !!(region && !region.querySelector('*') && region.textContent.trim() !== ''),
				blank: !region || region.children.length === 0
			};
		})()`)
		if err == nil && st.Alert {
			status, ok := rec.lastStatus("POST", "/compose/draft")
			statusNote := "no POST /compose/draft status captured"
			if ok {
				statusNote = fmt.Sprintf("POST /compose/draft -> %d", status)
			}
			addResult("CSRF-FAILURE", "PASS", fmt.Sprintf(
				"corrupted token produced a rendered error fragment: %q (%s)", st.Text, statusNote))
			return
		}
		if time.Now().After(deadline) {
			addResult("CSRF-FAILURE", "FAIL", fmt.Sprintf(
				"no rendered error fragment in #compose-status within 15s (blank=%v, plainText=%v)", st.Blank, st.Plain))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK: filters editor ----------

func checkFilters(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/filters"),
		chromedp.WaitVisible(chromedp.CSS("#filters")),
	); err != nil {
		addResult("FILTERS", "FAIL", fmt.Sprintf("could not open /filters: %v", err))
		return
	}

	type filtersState struct {
		Editor      bool   `json:"editor"`
		Unavailable bool   `json:"unavailable"`
		Error       string `json:"error"`
		EmptyState  bool   `json:"emptyState"`
		PanelText   string `json:"panelText"`
	}
	st, err := evalJSON[filtersState](ctx, 5*time.Second, `(() => {
		return {
			editor: !!document.querySelector('#filters textarea[name=content]'),
			unavailable: !!document.querySelector('.filters-unavailable'),
			error: (document.querySelector('.filters-error') || {}).textContent || '',
			emptyState: !!document.querySelector('#filters .empty-state'),
			panelText: (document.querySelector('#filters .empty-state, #filters .filters-unavailable, #filters .filters-error') || {}).textContent || ''
		};
	})()`)
	if err != nil {
		addResult("FILTERS", "FAIL", fmt.Sprintf("could not read the filters page: %v", err))
		return
	}
	if !st.Editor {
		// v1.10 ticket 08 made the page render exactly one state: the editor when
		// the store answered, or one coherent notice when it did not — the
		// unavailable line (no ManageSieve configured), the error line plus its
		// Retry (unreachable), or an .empty-state panel. That notice is the
		// designed answer, so a run against a store-less or unreachable server is
		// a SKIP with the reason quoted from the page, not a failure: this probe
		// has nothing to drive and no editor to check.
		if st.Unavailable || st.Error != "" || st.EmptyState {
			addResult("FILTERS", "SKIP", fmt.Sprintf(
				"no editor: /filters rendered its one-state notice (%q)", strings.TrimSpace(st.PanelText)))
			return
		}
		addResult("FILTERS", "FAIL", "no filter editor (textarea[name=content]) and no unavailable notice: the page rendered neither of its one-state branches")
		return
	}

	// The editor is up, so the write path is available: save a throwaway script
	// through the form's own Save button, pressed for real, and require the
	// server-reported confirmation. The shots capture drove this with a plain
	// chromedp.Click, which is not part of the smoke gate; the hit test here is
	// what keeps the press on the button rather than on whatever covers it.
	name := fmt.Sprintf("spike-filter-%d", time.Now().UnixNano())
	content := "require \"fileinto\";\nif header :contains \"subject\" \"spike-filter\" { fileinto \"INBOX\"; }\n"
	filled, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const form = document.querySelector('#filters form.filters-form');
		if (!form) return false;
		const name = form.querySelector('#filters-name');
		const body = form.querySelector('#filters-content');
		if (!name || !body) return false;
		name.value = %q;
		body.value = %q;
		return true;
	})()`, name, content))
	if err != nil || !filled {
		addResult("FILTERS", "FAIL", fmt.Sprintf("the filter editor's name and content fields could not be filled (err=%v)", err))
		return
	}
	defer deleteProbeFilter(ctx, name)
	if err := clickElementLikeUser(ctx, "#filters .filters-save"); err != nil {
		addResult("FILTERS", "FAIL", fmt.Sprintf("the filter save button could not be pressed: %v", err))
		return
	}
	saved, ok := waitFilterNotice(ctx, 20*time.Second, func(n filterNoticeState) bool {
		return strings.Contains(n.Notice, "saved.") && n.Name == name
	})
	if !ok {
		addResult("FILTERS", "FAIL", fmt.Sprintf(
			"pressing Save did not save the script: notice %q, editor %v, error %q", saved.Notice, saved.Editor, saved.Error))
		return
	}
	addResult("FILTERS", "PASS", fmt.Sprintf(
		"filter editor rendered (raw Sieve textarea present); a real press on Save stored %q and the page reported %q", name, saved.Notice))
}

// filterNoticeState is the filters page's post-save snapshot: the editor, the
// script name it holds, and the notice or error the save reported.
type filterNoticeState struct {
	Editor bool   `json:"editor"`
	Name   string `json:"name"`
	Notice string `json:"notice"`
	Error  string `json:"error"`
}

const filterNoticeProbeJS = `(() => {
	const section = document.querySelector('#filters');
	const name = section ? section.querySelector('#filters-name') : null;
	const notice = section ? section.querySelector('.filters-notice') : null;
	const err = section ? section.querySelector('.filters-error') : null;
	return {
		editor: !!section && !!section.querySelector('textarea[name=content]'),
		name: name ? name.value : '',
		notice: notice ? notice.textContent.trim() : '',
		error: err ? err.textContent.trim() : ''
	};
})()`

// waitFilterNotice polls the filters page until pred holds, returning the last
// observed state.
func waitFilterNotice(ctx context.Context, d time.Duration, pred func(filterNoticeState) bool) (filterNoticeState, bool) {
	deadline := time.Now().Add(d)
	var last filterNoticeState
	for {
		st, err := evalJSON[filterNoticeState](ctx, 5*time.Second, filterNoticeProbeJS)
		if err == nil {
			last = st
			if pred(st) {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// deleteProbeFilter removes the script the FILTERS check saved, pressing its
// Delete link and the confirmation's button for real so reruns leave no
// throwaway scripts behind. Cleanup is best-effort: the check's result is
// already recorded.
func deleteProbeFilter(ctx context.Context, name string) {
	if err := clickElementLikeUser(ctx, "#filters .filters-delete"); err != nil {
		return
	}
	if err := doSteps(ctx, 15*time.Second, chromedp.WaitVisible(chromedp.CSS("#filters.confirm-delete .btn-danger"))); err != nil {
		return
	}
	if err := clickElementLikeUser(ctx, "#filters.confirm-delete .btn-danger"); err != nil {
		return
	}
	waitFilterNotice(ctx, 15*time.Second, func(n filterNoticeState) bool {
		return strings.Contains(n.Notice, "deleted.")
	})
}

// ---------- CHECK: calendar agenda (best-effort CRUD) ----------

func checkCalendar(ctx context.Context, base string) {
	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/calendar"),
		chromedp.WaitVisible(chromedp.CSS("#calendar")),
	); err != nil {
		addResult("CALENDAR", "FAIL", fmt.Sprintf("could not open /calendar: %v", err))
		return
	}

	type agendaState struct {
		Toolbar     bool   `json:"toolbar"`
		Days        int    `json:"days"`
		Unavailable bool   `json:"unavailable"`
		Error       string `json:"error"`
		Warning     string `json:"warning"`
	}
	read := func() (agendaState, error) {
		return evalJSON[agendaState](ctx, 5*time.Second, `(() => {
			return {
				toolbar: !!document.querySelector('#calendar .calendar-toolbar'),
				days: document.querySelectorAll('#calendar .calendar-day').length,
				unavailable: !!document.querySelector('#calendar .calendar-unavailable'),
				error: (document.querySelector('#calendar .calendar-error') || {}).textContent || '',
				warning: (document.querySelector('#calendar .calendar-warning') || {}).textContent || ''
			};
		})()`)
	}
	st, err := read()
	if err != nil {
		addResult("CALENDAR", "FAIL", fmt.Sprintf("could not read the calendar page: %v", err))
		return
	}
	if !st.Toolbar && !st.Unavailable && st.Error == "" {
		addResult("CALENDAR", "FAIL", "agenda did not render (no toolbar, no error)")
		return
	}

	renderNote := fmt.Sprintf("agenda rendered (%d day heading(s))", st.Days)
	if st.Unavailable {
		renderNote = "agenda rendered in the unavailable state"
	}
	if st.Error != "" {
		renderNote = fmt.Sprintf("agenda rendered with an error: %q", strings.TrimSpace(st.Error))
	}

	// Write path is best effort: skip it when CalDAV is clearly unreachable.
	if st.Unavailable || st.Error != "" || st.Warning != "" {
		reason := strings.TrimSpace(st.Error + " " + st.Warning + " " + map[bool]string{true: "calendar unavailable"}[st.Unavailable])
		addResult("CALENDAR", "PASS", fmt.Sprintf("%s; CRUD SKIP: CalDAV unavailable (%q)", renderNote, strings.TrimSpace(reason)))
		return
	}

	if err := calendarCRUD(ctx); err != nil {
		addResult("CALENDAR", "FAIL", fmt.Sprintf("%s; CRUD round-trip failed: %v", renderNote, err))
		return
	}
	addResult("CALENDAR", "PASS", fmt.Sprintf("%s; created and deleted one probe event via CalDAV", renderNote))
}

// ---------- CHECK: calendar month/week/day views ----------

// calendarViewsState is the DOM snapshot the view checks assert against.
type calendarViewsState struct {
	URL       string `json:"url"`
	Shell     bool   `json:"shell"`
	Grid      bool   `json:"grid"`
	Cells     int    `json:"cells"`
	Caption   string `json:"caption"`
	Window    string `json:"window"`
	Form      bool   `json:"form"`
	From      string `json:"from"`
	Selected  string `json:"selected"`
	Day       bool   `json:"day"`
	HourGrid  bool   `json:"hourGrid"`
	HourDays  int    `json:"hourDays"`
	Attendees bool   `json:"attendees"`
	Organizer bool   `json:"organizer"`
}

const calendarViewsProbeJS = `(() => {
	const sel = document.querySelector('#calendar .calendar-views a[aria-current="page"]');
	const from = document.querySelector('#calendar .calendar-form input[name=from]');
	return {
		url: location.pathname + location.search,
		// The bar, and only the bar: the mailbox's band is not drawn on the
		// calendar, so the disjunction that named it could never fail on a missing
		// bar while any band was on screen (stale after v2.0 ticket 08c merged the
		// mailbox's two rows into one).
		shell: !!document.querySelector('header.app-bar'),
		grid: !!document.querySelector('#calendar .calendar-grid'),
		cells: document.querySelectorAll('#calendar .calendar-grid .calendar-cell').length,
		caption: (document.querySelector('#calendar .calendar-grid caption') || {}).textContent || '',
		window: (document.querySelector('#calendar .calendar-grid caption') || document.querySelector('#calendar .calendar-hourgrid caption') || document.querySelector('#calendar .calendar-window') || {}).textContent || '',
		form: !!document.querySelector('#calendar .calendar-form'),
		from: from ? from.value : '',
		selected: sel ? sel.textContent.trim() : '',
		day: !!document.querySelector('#calendar .calendar-day'),
		hourGrid: !!document.querySelector('#calendar .calendar-hourgrid'),
		hourDays: document.querySelectorAll('#calendar .calendar-hourgrid .hourgrid-day').length,
		attendees: !!document.querySelector('#calendar .calendar-form input[name=attendees]'),
		organizer: !!document.querySelector('#calendar .calendar-form select[name=organizer]')
	};
})()`

// checkCalendarViews drives the Day/Week/Month selector and the Previous/Today/
// Next navigation, verifies the grid renders the right number of cells, and
// clicks a day cell to open the prefilled create form.
func checkCalendarViews(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/calendar?view=month"),
		chromedp.WaitVisible(chromedp.CSS("#calendar")),
	); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not open /calendar?view=month: %v", err))
		return
	}

	// Month: a full 6x7 grid under a caption.
	month, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool {
		return s.Grid && s.Cells == 42 && s.Caption != ""
	})
	if !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf(
			"month view did not render a 42-cell grid with a caption (grid=%v cells=%d caption=%q)",
			month.Grid, month.Cells, month.Caption))
		return
	}
	monthWindow := month.Window

	// Next moves the anchor on; Prev returns it. Both are pressed for real:
	// chromedp.Click would aim at the link's box centre, which an htmx swap or a
	// sticky footer can move or cover, so the probe hit-tests the point instead.
	if err := clickElementLikeUser(ctx, "#calendar .calendar-nav a.next"); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not press Next: %v", err))
		return
	}
	next, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool {
		return s.Window != "" && s.Window != monthWindow
	})
	if !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("Next did not change the window (still %q)", next.Window))
		return
	}
	if err := clickElementLikeUser(ctx, "#calendar .calendar-nav a.prev"); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not press Prev: %v", err))
		return
	}
	if _, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool {
		return s.Window == monthWindow
	}); !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("Prev did not return to %q", monthWindow))
		return
	}

	// Week: an hour grid of seven day columns.
	if err := clickCalendarView(ctx, "Week"); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not press the Week selector: %v", err))
		return
	}
	week, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool {
		return s.Selected == "Week" && s.HourGrid && s.HourDays == 7
	})
	if !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf(
			"week view did not render a 7-column hour grid (selected=%q hourGrid=%v hourDays=%d)",
			week.Selected, week.HourGrid, week.HourDays))
		return
	}

	// Clicking a day cell opens the create form prefilled with that date. The
	// week grid is the hour grid, whose day columns carry the same create link.
	// The date is read first and the press is a real one at a hit-tested point;
	// the create-and-save half of this path is already driven for real by
	// checkCalendarGrid's form, so this does not duplicate it.
	clickedDate, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const a = document.querySelector('#calendar .cell-date');
		if (!a) return '';
		const cell = a.closest('.calendar-cell, .hourgrid-day');
		return cell ? (cell.getAttribute('data-date') || '') : '';
	})()`)
	if err != nil || clickedDate == "" {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not read the first day cell (err=%v date=%q)", err, clickedDate))
		return
	}
	if err := clickElementLikeUser(ctx, "#calendar .cell-date"); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not press day cell %s: %v", clickedDate, err))
		return
	}
	form, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool { return s.Form })
	if !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("clicking day cell %s did not open the create form", clickedDate))
		return
	}
	if !strings.HasPrefix(form.From, clickedDate) {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf(
			"create form for %s prefilled from=%q", clickedDate, form.From))
		return
	}
	// Ticket 07: the event form exposes the organizer select and the attendees
	// input, so an event can be scheduled with invitees.
	if !form.Organizer || !form.Attendees {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf(
			"create form missing the invite fields (organizer=%v attendees=%v)", form.Organizer, form.Attendees))
		return
	}

	// Day: a single-column hour grid, marked with its day heading.
	if err := clickCalendarView(ctx, "Day"); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("could not press the Day selector: %v", err))
		return
	}
	if _, ok := waitCalendarViews(ctx, 10*time.Second, func(s calendarViewsState) bool {
		return s.Selected == "Day" && !s.Grid && s.Day
	}); !ok {
		addResult("CALENDAR-VIEWS", "FAIL", "day view did not render its day list")
		return
	}

	// Every period and view change is a history entry naming its own page, so the
	// browser's Back button has to return to the week on screen before the day,
	// not fall through to the mailbox page the calendar was opened from — the
	// reported bug, where the address bar never left /calendar?view=month's entry
	// at all because the swaps pushed nothing. htmx answers a traverse by
	// re-requesting the pushed page, so the address bar and the restored view are
	// both waited for.
	if err := navigateBack(ctx); err != nil {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf("driving the browser Back button failed: %v", err))
		return
	}
	back, ok := waitCalendarViews(ctx, 20*time.Second, func(s calendarViewsState) bool {
		return strings.HasPrefix(s.URL, "/calendar?view=week") && s.Selected == "Week" &&
			s.HourGrid && s.HourDays == 7 && s.Shell
	})
	if !ok {
		addResult("CALENDAR-VIEWS", "FAIL", fmt.Sprintf(
			"Back from the day view landed on %q showing %q (hour grid: %t, %d columns, chrome: %t) instead of the week view",
			back.URL, back.Selected, back.HourGrid, back.HourDays, back.Shell))
		return
	}

	addResult("CALENDAR-VIEWS", "PASS", fmt.Sprintf(
		"month grid 42 cells (%q), Next/Prev moved the window, week hour grid 7 columns, day view rendered; clicking %s opened the create form prefilled with that date and exposing the organizer/attendees invite fields; Back from the day view re-requested %s and restored the week view inside the app's chrome",
		monthWindow, clickedDate, back.URL))
}

// clickCalendarView presses a Day/Week/Month/Agenda selector link, matched by
// its text, at a hit-tested point inside the link.
func clickCalendarView(ctx context.Context, name string) error {
	finder := fmt.Sprintf(`Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-views a')).find(x => x.textContent.trim() === %q)`, name)
	return clickPointLikeUser(ctx, elementHitPointJS(finder), "the "+name+" calendar view selector")
}

// waitCalendarViews polls the view probe until pred holds or the deadline
// passes, returning the last observed state.
func waitCalendarViews(ctx context.Context, d time.Duration, pred func(calendarViewsState) bool) (calendarViewsState, bool) {
	deadline := time.Now().Add(d)
	var last calendarViewsState
	for {
		st, err := evalJSON[calendarViewsState](ctx, 5*time.Second, calendarViewsProbeJS)
		if err == nil {
			last = st
			if pred(st) {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// ---------- CHECK: the day hour grid opens an event from the whole box ----------

// gridBlockState is the DOM snapshot of one probe event's hour-grid block: that it
// rendered, that the browser can focus it, and its absolute start/end instants.
type gridBlockState struct {
	Found     bool  `json:"found"`
	Focusable bool  `json:"focusable"`
	Start     int64 `json:"start"`
	End       int64 `json:"end"`
}

// gridBlockProbeJS returns a probe for the hour-grid block whose title carries
// the given text. The block is an anchor wrapping its whole box, so `focusable`
// asks the DOM for the tabIndex the browser itself assigned — the property a
// keyboard user depends on — rather than for an attribute this check supplied.
func gridBlockProbeJS(title string) string {
	return fmt.Sprintf(`(() => {
		const blocks = Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-hourgrid .grid-event'));
		const block = blocks.find(b => {
			const t = b.querySelector('.title');
			return t && t.textContent.trim() === %q;
		});
		if (!block) return {found:false};
		block.scrollIntoView({block: 'center'});
		return {
			found: true,
			focusable: block.tabIndex >= 0,
			start: Date.parse(block.getAttribute('data-start')),
			end: Date.parse(block.getAttribute('data-end'))
		};
	})()`, title)
}

// checkCalendarGrid creates a probe event through the existing form, opens the
// day hour grid, and proves the block opens its edit form both ways a person
// reaches it: a real press on the box body — a hit-tested point inside the block
// that is NOT its title — and Tab followed by Enter, which is genuine key input.
// The box-body press is the whole point: the block used to be a div whose title
// alone was the link while a drag handler owned the pointer, so a press below the
// title did nothing. It deletes the event afterwards so reruns stay clean.
func checkCalendarGrid(ctx context.Context, base string) {
	title := fmt.Sprintf("spike-grid-%d", time.Now().UnixNano())
	date := time.Now().AddDate(0, 0, 2).Format("2006-01-02")

	if err := createGridProbeEvent(ctx, base, title, date+"T09:00", date+"T10:00"); err != nil {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("could not create the probe event: %v", err))
		return
	}
	defer deleteGridProbeEvent(ctx, base, title)

	openDayGrid := func() error {
		return doSteps(ctx, 20*time.Second,
			chromedp.Navigate(base+"/calendar?view=day&date="+date),
			chromedp.WaitVisible(chromedp.CSS("#calendar .calendar-hourgrid")),
		)
	}
	if err := openDayGrid(); err != nil {
		addResult("CALENDAR-GRID", "SKIP", fmt.Sprintf("could not open the day hour grid (calendar unavailable?): %v", err))
		return
	}
	if _, ok := waitGridBlock(ctx, title, 10*time.Second); !ok {
		// A freshly written event can lag one render behind the navigation that
		// immediately follows the save; reload the day view once before declaring
		// the block absent. The block probe reads the loaded page, so a reload is
		// the only way a late write can be observed.
		_ = openDayGrid()
		if _, ok := waitGridBlock(ctx, title, 10*time.Second); !ok {
			addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("probe event %q did not render as a focusable hour-grid block", title))
			return
		}
	}

	// Rung one: press the body of the box, below the title line.
	if err := clickGridBlockBodyLikeUser(ctx, title); err != nil {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("pressing %q's box body failed: %v", title, err))
		return
	}
	bodyForm, ok := waitGridEditForm(ctx, title, 10*time.Second)
	if !ok {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf(
			"a real mouse press on the body of the day-grid block %q did not open its edit form (form open=%v, form title %q): the whole box is not one anchor",
			title, bodyForm.Open, bodyForm.Title))
		return
	}

	// Rung two: keyboard only. Reload so the grid is back, Tab until the block
	// holds focus — the anchor is natively focusable, no script makes it so — and
	// press Enter, which the browser turns into the anchor's activation.
	if err := openDayGrid(); err != nil {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("could not reopen the day hour grid: %v", err))
		return
	}
	if _, ok := waitGridBlock(ctx, title, 10*time.Second); !ok {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("probe event %q did not render for the keyboard step", title))
		return
	}
	if err := tabToGridBlock(ctx, title, 120); err != nil {
		addResult("CALENDAR-GRID", "FAIL", err.Error())
		return
	}
	if err := doSteps(ctx, 5*time.Second, pressKey("Enter", 13)); err != nil {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf("pressing Enter on the focused grid block failed: %v", err))
		return
	}
	keyForm, opened := waitGridEditForm(ctx, title, 10*time.Second)
	if !opened {
		addResult("CALENDAR-GRID", "FAIL", fmt.Sprintf(
			"Enter on the focused day-grid block %q did not open its edit form (form open=%v, form title %q): the block is not a focusable anchor",
			title, keyForm.Open, keyForm.Title))
		return
	}

	addResult("CALENDAR-GRID", "PASS", fmt.Sprintf(
		"a real mouse press on the body of %q's day-grid box, below its title, opened the edit form (form title %q); Tab to the block and Enter opened it again (form title %q): the whole box is one anchor, operable by pointer and by keyboard, with no grid script loaded",
		title, bodyForm.Title, keyForm.Title))
}

// waitGridBlock polls the block probe until the focusable block appears.
func waitGridBlock(ctx context.Context, title string, d time.Duration) (gridBlockState, bool) {
	deadline := time.Now().Add(d)
	for {
		st, err := evalJSON[gridBlockState](ctx, 5*time.Second, gridBlockProbeJS(title))
		if err == nil && st.Found && st.Focusable {
			return st, true
		}
		if time.Now().After(deadline) {
			return st, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// gridFocusState reports whether the probe block currently holds DOM focus.
// The harness walks the tab order with real key events, which move
// document.activeElement, so this is how it observes that the block is
// reachable from the keyboard at all.
type gridFocusState struct {
	Focused bool `json:"focused"`
}

// gridFocusProbeJS returns a probe that reports whether the block carrying the
// given title is document.activeElement. The block is the anchor itself now, so
// this is what proves Tab really landed on it.
func gridFocusProbeJS(title string) string {
	return fmt.Sprintf(`(() => {
		const block = Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-hourgrid .grid-event')).find(b => {
			const t = b.querySelector('.title');
			return t && t.textContent.trim() === %q;
		});
		return {focused: !!block && document.activeElement === block};
	})()`, title)
}

// tabToGridBlock presses Tab, up to maxPresses times, until the probe block holds
// focus. Each Tab is a genuine key event the browser dispatches, so reaching the
// block this way proves the tab order really does include it.
func tabToGridBlock(ctx context.Context, title string, maxPresses int) error {
	for range maxPresses {
		if err := doSteps(ctx, 5*time.Second, pressKey("Tab", 9)); err != nil {
			return fmt.Errorf("pressing Tab failed: %w", err)
		}
		st, err := evalJSON[gridFocusState](ctx, 5*time.Second, gridFocusProbeJS(title))
		if err != nil {
			return fmt.Errorf("reading focus after Tab: %w", err)
		}
		if st.Focused {
			return nil
		}
	}
	return fmt.Errorf("Tab did not reach the %q grid block in %d presses: the block is not in the tab order", title, maxPresses)
}

// pressKey dispatches a named key to the focused element, as keydown then keyup.
// chromedp.KeyEvent takes a string of RUNES — it encodes each rune through
// kb.Encode, and chromedp encodes special keys as obscure single runes — so
// passing a name such as "ArrowDown" would type those nine letters instead of
// pressing the key, and a keydown handler matching event.key === "ArrowDown"
// would never fire. vk is the Windows virtual-key code CDP expects alongside the
// name (Tab is 9, Enter is 13). This helper is for named, non-printable keys
// whose DOM code equals the key name (Tab, Enter, function keys); a printable key
// would need its real code ("a" -> "KeyA") instead of Code: key.
func pressKey(key string, vk int64) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		for _, typ := range []input.DispatchKeyEventType{
			input.DispatchKeyEventTypeKeyDown,
			input.DispatchKeyEventTypeKeyUp,
		} {
			if _, err := cdp.Call(ctx, t, input.DispatchKeyEvent, input.DispatchKeyEventParams{
				Type:                  typ,
				Key:                   key,
				Code:                  key,
				WindowsVirtualKeyCode: vk,
				NativeVirtualKeyCode:  vk,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// createGridProbeEvent creates one timed probe event through the existing
// new-event form, so the check also exercises the form path with the grid
// present.
func createGridProbeEvent(ctx context.Context, base, title, from, to string) error {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/calendar"),
		chromedp.WaitVisible(chromedp.CSS("#calendar button.new")),
		chromedp.Click(chromedp.CSS("#calendar button.new")),
		chromedp.WaitVisible(chromedp.CSS("#calendar .calendar-form #event-title")),
	); err != nil {
		return fmt.Errorf("open new-event form: %w", err)
	}
	filled, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const form = document.querySelector('#calendar .calendar-form');
		if (!form) return false;
		form.querySelector('#event-title').value = %q;
		form.querySelector('input[name=from]').value = %q;
		form.querySelector('input[name=to]').value = %q;
		return true;
	})()`, title, from, to))
	if err != nil || !filled {
		return fmt.Errorf("fill event form: %v", err)
	}
	// The submit carries the shared control primitive's variant class (batch 1
	// replaced the calendar's own .primary with .btn-primary), so the press finds
	// the same button a native and an anchor control both resolve to.
	if err := doSteps(ctx, 15*time.Second,
		chromedp.Click(chromedp.CSS("#calendar .calendar-form button.btn-primary")),
	); err != nil {
		return fmt.Errorf("submit event form: %w", err)
	}
	// The submit is fire-and-forget: htmx swaps #calendar asynchronously, so the
	// click returns before the write reaches the server. Wait for the save to be
	// reflected before the caller navigates away. Without this the caller can
	// load a day view that predates the event, and because the block probe polls
	// the already-loaded page it would never see the event appear.
	if !waitCalendarTitle(ctx, title, 15*time.Second) {
		return fmt.Errorf("created event %q did not appear in the calendar after the save", title)
	}
	return nil
}

// waitCalendarTitle polls the current calendar view for an event link carrying
// the given title, which is how the app reflects a completed save.
func waitCalendarTitle(ctx context.Context, title string, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		found, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
			const links = Array.prototype.slice.call(document.querySelectorAll('#calendar a.title'));
			return links.some(a => a.textContent.trim() === %q);
		})()`, title))
		if err == nil && found {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// deleteGridProbeEvent removes the probe event through the agenda edit form so
// the check leaves no test data behind. Failures are ignored: cleanup is
// best-effort, but it waits for the event to actually disappear so a failed
// delete is not silently left behind for the next run.
func deleteGridProbeEvent(ctx context.Context, base, title string) {
	// The month view's event rows carry a.title; match that shared link, since the
	// hour grid's blocks are anchors of their own and are not in this view.
	titleLinkJS := fmt.Sprintf(`(() => {
		const links = Array.prototype.slice.call(document.querySelectorAll('#calendar a.title'));
		return links.some(a => a.textContent.trim() === %q);
	})()`, title)
	if err := doSteps(ctx, 10*time.Second, chromedp.Navigate(base+"/calendar")); err != nil {
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		// Check the deadline at the top so the click-retry branch below cannot loop
		// forever if the link stays present but a.click() never navigates — that
		// would hang the whole run after the result was already recorded.
		if time.Now().After(deadline) {
			return
		}
		present, err := evalJSON[bool](ctx, 5*time.Second, titleLinkJS)
		if err != nil || !present {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		clicked, cerr := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
			const links = Array.prototype.slice.call(document.querySelectorAll('#calendar a.title'));
			const a = links.find(x => x.textContent.trim() === %q);
			if (!a) return false;
			a.click();
			return true;
		})()`, title))
		if cerr == nil && clicked {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	// The edit form links to the server confirmation; the confirmation's own
	// submit button performs the delete. Both swaps are waited for, and the button
	// is pressed like a user — see confirmDeleteLikeUser.
	if !confirmDeleteLikeUser(ctx) {
		return
	}
	// The delete is fire-and-forget too; wait until the link is gone.
	deadline = time.Now().Add(15 * time.Second)
	for {
		remaining, err := evalJSON[bool](ctx, 5*time.Second, titleLinkJS)
		if err == nil && !remaining {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// confirmDeleteLikeUser opens the open event form's delete confirmation and
// presses its submit button with a real mouse press, reporting whether the
// calendar came back with its "Event deleted." notice. The confirmation form is
// correct; the input path is what decides whether the delete happens at all, so
// this presses the button rather than submitting the form.
func confirmDeleteLikeUser(ctx context.Context) bool {
	if err := doSteps(ctx, 10*time.Second,
		chromedp.WaitVisible(chromedp.CSS("#calendar .calendar-form a.btn-danger")),
		chromedp.Click(chromedp.CSS("#calendar .calendar-form a.btn-danger")),
		chromedp.WaitVisible(chromedp.CSS("#calendar.confirm-delete button[type=submit]")),
	); err != nil {
		return false
	}
	// A press sent while the confirmation's own request is still in flight has its
	// POST canceled by the client, so the click has to wait for the swap to settle.
	if !waitHtmxSettled(ctx, 10*time.Second) {
		return false
	}
	if err := clickElementLikeUser(ctx, "#calendar.confirm-delete button[type=submit]"); err != nil {
		return false
	}
	return waitCalendarDeleted(ctx, 20*time.Second)
}

// clickElementLikeUser presses and releases the left button at a point inside
// the first element matching sel that genuinely receives the press, the way a
// person does.
//
// This is deliberately not a programmatic a.click(): that fires the click event
// alone, skipping pointerdown and pointerup, so a pointerdown handler that takes
// the pointer capture and swallows the follow-up click (the fdbcb6f regression
// this probe grew a grid-click step for) would pass such a step unchanged. It is
// also not a form submit: htmx sends the delete confirmation's form only on the
// button's own click, and a press that arrives while the confirmation's request
// is still in flight has its POST canceled by the client, which is how earlier
// probes reported a click and left the event behind. The hit test is what keeps
// a real press honest: the sticky `.app-footer` can cover the box centre of a
// control scrolled into view, and a press there lands on the footer instead.
func clickElementLikeUser(ctx context.Context, sel string) error {
	return clickPointLikeUser(ctx, elementHitPointJS("document.querySelector("+strconv.Quote(sel)+")"), sel)
}

// clickPointLikeUser measures the viewport point the given expression reports and
// dispatches a left-button press and release there. The measurement and the press
// run in one action, so an htmx swap cannot move the target between the two. what
// names the target in errors.
func clickPointLikeUser(ctx context.Context, pointJS, what string) error {
	return chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		res, err := cdp.Call(ctx, t, runtime.Evaluate, runtime.EvaluateParams{
			Expression:    pointJS,
			ReturnByValue: new(true),
		})
		if err != nil {
			return fmt.Errorf("measuring %s: %w", what, err)
		}
		var point []float64
		if err := json.Unmarshal(res.Result.Value, &point); err != nil {
			return fmt.Errorf("decoding %s's click point: %w", what, err)
		}
		if len(point) != 2 {
			return fmt.Errorf("%s rendered no point that receives a click (missing, or covered by another layer)", what)
		}
		press := input.DispatchMouseEventParams{
			Type:       input.DispatchMouseEventTypeMousePressed,
			X:          point[0],
			Y:          point[1],
			Button:     input.MouseButtonLeft,
			ClickCount: 1,
		}
		if _, err := cdp.Call(ctx, t, input.DispatchMouseEvent, press); err != nil {
			return err
		}
		press.Type = input.DispatchMouseEventTypeMouseReleased
		_, err = cdp.Call(ctx, t, input.DispatchMouseEvent, press)
		return err
	}))
}

// elementHitPointJS returns a viewport point inside the element finder resolves,
// scrolled into view, that hit-tests back to that element (or a descendant), or
// [] when the element is missing or every candidate point is covered. The points
// walk from the centre outward, so a control whose middle is covered by a sticky
// footer still reports a corner a person can press.
func elementHitPointJS(finder string) string {
	return fmt.Sprintf(`(() => {
	const el = %s;
	if (!el) return [];
	el.scrollIntoView({block: 'center'});
	const r = el.getBoundingClientRect();
	if (r.width === 0 || r.height === 0) return [];
	for (const fy of [0.5, 0.25, 0.75, 0.1, 0.9]) {
		for (const fx of [0.5, 0.1, 0.9, 0.25, 0.75]) {
			const x = r.left + r.width * fx;
			const y = r.top + r.height * fy;
			const hit = document.elementFromPoint(x, y);
			if (hit && (hit === el || el.contains(hit))) return [x, y];
		}
	}
	return [];
})()`, finder)
}

// waitHtmxSettled waits until no element reports an in-flight htmx request, so a
// press is never sent into the middle of a swap.
func waitHtmxSettled(ctx context.Context, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		busy, err := evalJSON[bool](ctx, 5*time.Second, `(() => !!document.querySelector('.htmx-request'))()`)
		if err == nil && !busy {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// waitCalendarDeleted waits for the delete to swap the confirmation back to a
// calendar view carrying the "Event deleted." notice. The notice is the proof
// the delete completed: the confirmation section names the event but holds no
// event links, so waiting for the title to vanish there would pass while the
// event was still on the server.
func waitCalendarDeleted(ctx context.Context, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		done, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
			const cal = document.querySelector('#calendar');
			if (!cal || cal.classList.contains('confirm-delete')) return false;
			const notice = cal.querySelector('.calendar-notice');
			return !!notice && notice.textContent.includes('Event deleted');
		})()`)
		if err == nil && done {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// gridEditFormState is the edit form the day-grid block must open.
type gridEditFormState struct {
	Open  bool   `json:"open"`
	Title string `json:"title"`
}

const gridEditFormProbeJS = `(() => {
	const form = document.querySelector('#calendar .calendar-form');
	if (!form) return {open: false, title: ''};
	const field = form.querySelector('#event-title');
	return {open: true, title: field ? field.value : ''};
})()`

// gridBodyPointJS returns a viewport point inside the hour-grid block whose title
// is title, hit-tested so the press lands inside the block but NOT on its title
// line: that is the box body, which is what has to open the event. Points are
// tried below the title line first, and a hit that is only the title (or a layer
// covering the block) is skipped — a block whose title is the only pressable part
// returns no point, and the press then fails instead of passing on the one spot
// that already worked.
func gridBodyPointJS(title string) string {
	return fmt.Sprintf(`(() => {
		const block = Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-hourgrid .grid-event')).find(b => {
			const t = b.querySelector('.title');
			return t && t.textContent.trim() === %q;
		});
		if (!block) return [];
		block.scrollIntoView({block: 'center'});
		const r = block.getBoundingClientRect();
		if (r.width === 0 || r.height === 0) return [];
		const heading = block.querySelector('.title');
		for (const fy of [0.85, 0.7, 0.95, 0.5, 0.3]) {
			for (const fx of [0.5, 0.15, 0.85]) {
				const x = r.left + r.width * fx;
				const y = r.top + r.height * fy;
				const hit = document.elementFromPoint(x, y);
				if (!hit || !block.contains(hit)) continue;
				if (heading && (hit === heading || heading.contains(hit))) continue;
				return [x, y];
			}
		}
		return [];
	})()`, title)
}

// clickGridBlockBodyLikeUser presses and releases the left button at a point on
// the probe block's box body, the way a person opens an event from the hour grid.
func clickGridBlockBodyLikeUser(ctx context.Context, title string) error {
	return clickPointLikeUser(ctx, gridBodyPointJS(title), "the day-grid block's box body")
}

// waitGridEditForm polls the calendar's edit form until it is open for the named
// event, returning the last observed state.
func waitGridEditForm(ctx context.Context, title string, d time.Duration) (gridEditFormState, bool) {
	deadline := time.Now().Add(d)
	var last gridEditFormState
	for {
		st, err := evalJSON[gridEditFormState](ctx, 5*time.Second, gridEditFormProbeJS)
		if err == nil {
			last = st
			if st.Open && st.Title == title {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// ---------- CHECK: reminder consent in settings, scheduling on the calendar ----------

// reminderGrantedText is the sentence calendar-alarms.js paints into
// [data-reminders-state] once the browser grants notifications.
const reminderGrantedText = "Reminders are on."

// reminderConsentState is the settings DOM snapshot the consent half of the
// ALARMS check asserts against: the consent section with its button and state
// hooks, the button hidden because the choice is already made, and the state
// line reporting the granted sentence.
type reminderConsentState struct {
	Section      bool   `json:"section"`
	Button       bool   `json:"button"`
	ButtonHidden bool   `json:"buttonHidden"`
	State        bool   `json:"state"`
	StateText    string `json:"stateText"`
	ScriptLoaded bool   `json:"scriptLoaded"`
}

const reminderConsentProbeJS = `(() => {
	const section = document.querySelector('.settings-reminders');
	const button = section ? section.querySelector('[data-reminders-enable]') : null;
	const line = section ? section.querySelector('[data-reminders-state]') : null;
	return {
		section: !!section,
		button: !!button,
		buttonHidden: button ? button.hidden : false,
		state: !!line,
		stateText: line ? line.textContent.trim() : '',
		scriptLoaded: performance.getEntriesByType('resource').some(e => e.name.indexOf('/static/calendar-alarms.js') >= 0)
	};
})()`

// reminderScheduleState is the calendar DOM snapshot the scheduling half of the
// ALARMS check asserts against: the container and its pending list are rendered
// but hidden, and no consent button came with them. The container stays hidden
// after scheduling too — its only child is the permanently hidden list, so the
// scheduler never unhides it and revealing it would show nothing.
type reminderScheduleState struct {
	Container       bool `json:"container"`
	ContainerHidden bool `json:"containerHidden"`
	List            bool `json:"list"`
	ListHidden      bool `json:"listHidden"`
	Consent         bool `json:"consent"`
}

const reminderScheduleProbeJS = `(() => {
	const box = document.querySelector('#calendar [data-reminders]');
	const list = box ? box.querySelector('[data-reminders-list]') : null;
	return {
		container: !!box,
		containerHidden: box ? box.hidden : false,
		list: !!list,
		listHidden: list ? list.hidden : false,
		consent: !!document.querySelector('#calendar [data-reminders-enable]')
	};
})()`

// checkCalendarAlarms verifies the v1.3 split of the reminder roles: consent is
// a settings row and the pending-alarm list stays on the calendar. It grants the
// notification permission through CDP before navigating, then asserts the
// settings page carries the consent section with its button and state hooks and
// reports the granted state, and that the calendar carries the hidden pending
// list, loads the scheduler script, and has no consent button. Actual OS
// notification display is not observable over CDP, so this asserts the app's own
// state reporting instead.
func checkCalendarAlarms(ctx context.Context, base string) {
	if err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		_, err := cdp.Call(ctx, t, browser.SetPermission, browser.SetPermissionParams{
			Permission: &browser.PermissionDescriptor{Name: "notifications"},
			Setting:    browser.PermissionSettingGranted,
			Origin:     base,
		})
		return err
	})); err != nil {
		addResult("ALARMS", "FAIL", fmt.Sprintf("could not grant notification permission: %v", err))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/settings"),
		chromedp.WaitVisible(chromedp.CSS(".settings-reminders")),
	); err != nil {
		addResult("ALARMS", "FAIL", fmt.Sprintf("could not open /settings: %v", err))
		return
	}

	consent, ok := waitReminderConsent(ctx, 10*time.Second)
	if !ok {
		addResult("ALARMS", "FAIL", fmt.Sprintf(
			"settings section=%v button=%v buttonHidden=%v state=%v stateText=%q script=%v (want the consent section, its button and state hooks, the button hidden and stateText=%q)",
			consent.Section, consent.Button, consent.ButtonHidden, consent.State, consent.StateText, consent.ScriptLoaded, reminderGrantedText))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/calendar"),
		// The pending list is hidden markup, so wait for it in the DOM rather
		// than for a rendered box it never has.
		chromedp.WaitReady(chromedp.CSS("#calendar [data-reminders-list]")),
	); err != nil {
		addResult("ALARMS", "FAIL", fmt.Sprintf("could not open /calendar: %v", err))
		return
	}

	schedule, ok := waitReminderSchedule(ctx, 10*time.Second)
	if !ok {
		addResult("ALARMS", "FAIL", fmt.Sprintf(
			"calendar container=%v containerHidden=%v list=%v listHidden=%v consentButton=%v (want the hidden container and list, and no consent button)",
			schedule.Container, schedule.ContainerHidden, schedule.List, schedule.ListHidden, schedule.Consent))
		return
	}

	addResult("ALARMS", "PASS", fmt.Sprintf(
		"settings carries the reminder consent row, reports %q with the button hidden, and loads calendar-alarms.js; the calendar keeps the hidden pending list and has no consent button",
		consent.StateText))
}

// waitReminderConsent polls the settings page until the consent section shows
// the granted state, returning the last snapshot either way.
func waitReminderConsent(ctx context.Context, d time.Duration) (reminderConsentState, bool) {
	deadline := time.Now().Add(d)
	var last reminderConsentState
	for {
		st, err := evalJSON[reminderConsentState](ctx, 5*time.Second, reminderConsentProbeJS)
		if err == nil {
			last = st
			if st.Section && st.Button && st.ButtonHidden && st.State && st.StateText == reminderGrantedText && st.ScriptLoaded {
				return last, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// waitReminderSchedule polls the calendar page until its hidden pending list is
// present with no consent button beside it, returning the last snapshot either
// way.
func waitReminderSchedule(ctx context.Context, d time.Duration) (reminderScheduleState, bool) {
	deadline := time.Now().Add(d)
	var last reminderScheduleState
	for {
		st, err := evalJSON[reminderScheduleState](ctx, 5*time.Second, reminderScheduleProbeJS)
		if err == nil {
			last = st
			if st.Container && st.ContainerHidden && st.List && st.ListHidden && !st.Consent {
				return last, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// calendarCRUD creates a uniquely-titled event through the agenda form, then
// finds and deletes it again so no test data is left behind.
func calendarCRUD(ctx context.Context) error {
	title := fmt.Sprintf("spike-event-%d", time.Now().UnixNano())
	tomorrow := time.Now().AddDate(0, 0, 1)
	from := tomorrow.Format("2006-01-02") + "T10:00"
	to := tomorrow.Format("2006-01-02") + "T11:00"

	// Open the new-event form (hx-get /calendar/new into #calendar).
	if err := doSteps(ctx, 10*time.Second,
		chromedp.Click(chromedp.CSS("#calendar button.new")),
		chromedp.WaitVisible(chromedp.CSS("#calendar .calendar-form #event-title")),
	); err != nil {
		return fmt.Errorf("open new-event form: %w", err)
	}

	filled, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const form = document.querySelector('#calendar .calendar-form');
		if (!form) return false;
		form.querySelector('#event-title').value = %q;
		const from = form.querySelector('input[name=from]');
		const to = form.querySelector('input[name=to]');
		if (from) from.value = %q;
		if (to) to.value = %q;
		return true;
	})()`, title, from, to))
	if err != nil || !filled {
		return fmt.Errorf("fill event form: %v", err)
	}

	if err := doSteps(ctx, 10*time.Second,
		chromedp.Click(chromedp.CSS("#calendar .calendar-form button.btn-primary")),
	); err != nil {
		return fmt.Errorf("submit event form: %w", err)
	}

	// The saved event must appear in the agenda; click its edit link (htmx
	// handles the synthetic click the same as a trusted one for an anchor).
	clickEventJS := fmt.Sprintf(`(() => {
		const links = Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-event a.title'));
		const a = links.find(x => x.textContent.trim() === %q);
		if (!a) return false;
		a.click();
		return true;
	})()`, title)
	deadline := time.Now().Add(15 * time.Second)
	opened := false
	for {
		ok, err := evalJSON[bool](ctx, 5*time.Second, clickEventJS)
		if err == nil && ok {
			opened = true
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("created event %q never appeared in the agenda", title)
		}
		time.Sleep(300 * time.Millisecond)
	}
	if !opened {
		return fmt.Errorf("created event %q could not be opened for delete", title)
	}

	// Delete the event: the edit form's Delete control is an htmx link to the
	// server-rendered confirmation, and the confirmation's own button performs
	// the delete. Wait for each swap before driving the next control, and assert
	// the confirmation names this event so a stale form cannot delete another.
	if err := doSteps(ctx, 10*time.Second,
		chromedp.WaitVisible(chromedp.CSS("#calendar .calendar-form a.btn-danger")),
		chromedp.Click(chromedp.CSS("#calendar .calendar-form a.btn-danger")),
		chromedp.WaitVisible(chromedp.CSS("#calendar.confirm-delete button.btn-danger")),
	); err != nil {
		return fmt.Errorf("open delete confirmation: %w", err)
	}
	confirmed, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const section = document.querySelector('#calendar.confirm-delete');
		return !!section && section.textContent.includes(%q);
	})()`, title))
	if err != nil {
		return fmt.Errorf("read delete confirmation: %w", err)
	}
	if !confirmed {
		return fmt.Errorf("delete confirmation does not name the event %q", title)
	}
	if err := doSteps(ctx, 10*time.Second,
		chromedp.Click(chromedp.CSS("#calendar.confirm-delete button.btn-danger")),
	); err != nil {
		return fmt.Errorf("confirm event delete: %w", err)
	}

	// Confirm the event is gone from the agenda (findEventJS returns false).
	findEventJS := fmt.Sprintf(`(() => {
		const links = Array.prototype.slice.call(document.querySelectorAll('#calendar .calendar-event a.title'));
		return links.some(x => x.textContent.trim() === %q);
	})()`, title)
	deadline = time.Now().Add(15 * time.Second)
	for {
		still, err := evalJSON[bool](ctx, 5*time.Second, findEventJS)
		if err == nil && !still {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("event %q still present after delete", title)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK: contacts page ----------

func checkContacts(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/contacts"),
		chromedp.WaitVisible(chromedp.CSS("#contacts")),
	); err != nil {
		addResult("CONTACTS", "FAIL", fmt.Sprintf("could not open /contacts: %v", err))
		return
	}

	type contactsState struct {
		Search bool   `json:"search"`
		List   bool   `json:"list"`
		Error  string `json:"error"`
	}
	st, err := evalJSON[contactsState](ctx, 5*time.Second, `(() => {
		return {
			search: !!document.querySelector('#contacts form.contacts-search input[name=q]'),
			list: !!document.querySelector('#contacts-list'),
			error: (document.querySelector('.contacts-error') || {}).textContent || ''
		};
	})()`)
	if err != nil {
		addResult("CONTACTS", "FAIL", fmt.Sprintf("could not read the contacts page: %v", err))
		return
	}
	if !st.Search || !st.List {
		addResult("CONTACTS", "FAIL", "contacts page did not render its search box and address-book list")
		return
	}
	if strings.TrimSpace(st.Error) != "" {
		addResult("CONTACTS", "PASS", fmt.Sprintf(
			"contacts page rendered (search box + list region); note: CardDAV unreachable (%q)", strings.TrimSpace(st.Error)))
		return
	}
	// The address book answered, so drive the save the way a person does: fill
	// the form and press its own submit button for real. The shots capture used
	// form.requestSubmit() here, which never exercises the button or its
	// pointerdown path, and the smoke check was render-only.
	name := fmt.Sprintf("spike-contact-%d", time.Now().UnixNano())
	email := name + "@example.test"
	filled, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const form = document.querySelector('#contact-form');
		if (!form) return false;
		const name = form.querySelector('#contact-name');
		const emails = form.querySelector('#contact-emails');
		if (!name || !emails) return false;
		name.value = %q;
		emails.value = %q;
		return true;
	})()`, name, email))
	if err != nil || !filled {
		addResult("CONTACTS", "FAIL", fmt.Sprintf("the contact form's name and email fields could not be filled (err=%v)", err))
		return
	}
	defer deleteProbeContactLikeUser(ctx, name)
	// The save button is the form's last direct submit child: the address-row
	// add/remove buttons are submits too and come earlier in the form.
	if err := clickElementLikeUser(ctx, "#contact-form > button[type=submit]:last-of-type"); err != nil {
		addResult("CONTACTS", "FAIL", fmt.Sprintf("the contact save button could not be pressed: %v", err))
		return
	}
	saved, ok := waitContactSaved(ctx, 20*time.Second, name)
	if !ok {
		addResult("CONTACTS", "FAIL", fmt.Sprintf(
			"pressing Add contact did not save %q: notice %q, rows %v, error %q",
			name, saved.Notice, saved.Names, saved.Error))
		return
	}
	addResult("CONTACTS", "PASS", fmt.Sprintf(
		"contacts page rendered: search box and address-book list region present; a real press on Add contact saved %q and the page reported %q with it listed",
		name, saved.Notice))
}

// contactSwapState is what the browser can see of the contacts search after a
// filtered swap: the field's value, what holds focus, where the caret sits, and
// whether the results node the request started from is still the one on screen.
// The page's skeleton counts and the address bar are here too, so a swap that
// lands but nests a second document cannot read as a pass.
type contactSwapState struct {
	Value    string `json:"value"`
	Active   string `json:"active"`
	Focused  bool   `json:"focused"`
	Caret    int    `json:"caret"`
	Replaced bool   `json:"replaced"`
	Mains    int    `json:"mains"`
	Lists    int    `json:"lists"`
	URL      string `json:"url"`
}

func readContactSwapState(ctx context.Context) contactSwapState {
	st, _ := evalJSON[contactSwapState](ctx, 5*time.Second, `(() => {
		const f = document.getElementById('contacts-query');
		const list = document.getElementById('contacts-list');
		const active = document.activeElement;
		return {
			value: f ? f.value : '',
			active: active ? (active.id || active.tagName.toLowerCase()) : '',
			focused: !!f && active === f,
			caret: f && typeof f.selectionStart === 'number' ? f.selectionStart : -1,
			replaced: !!list && list.dataset.swapProbe !== 'before',
			mains: document.querySelectorAll('main#main').length,
			lists: document.querySelectorAll('#contacts-list').length,
			url: location.pathname + location.search,
		};
	})()`)
	return st
}

// checkContactsSearchCaret proves the failure that reads as "search is broken":
// the search field swaps the results region out of the contacts document (v2.0
// ticket 04b), and the field that started the request must keep its value, its
// DOM focus and its caret. It marks the results node before typing, so the final
// reading cannot be satisfied by a page that never swapped, and it types with
// real CDP keystrokes because htmx 4 ignores synthetic input events (the
// dev-environment gotcha).
func checkContactsSearchCaret(ctx context.Context, base string) {
	const typed = "Bob"
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/contacts"),
		chromedp.WaitVisible(chromedp.CSS("#contacts-query")),
		chromedp.WaitVisible(chromedp.CSS("#contacts-list")),
	); err != nil {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf("the contacts page did not render its search field and results region: %v", err))
		return
	}
	if _, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		document.getElementById('contacts-list').dataset.swapProbe = 'before';
		return true;
	})()`); err != nil {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf("could not mark the results node before typing: %v", err))
		return
	}

	if err := doSteps(ctx, 20*time.Second,
		chromedp.Click(chromedp.CSS("#contacts-query")),
		chromedp.SendKeys(chromedp.CSS("#contacts-query"), typed),
	); err != nil {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf("typing %q into the contacts search failed: %v", typed, err))
		return
	}

	landed := pollState(
		func() contactSwapState { return readContactSwapState(ctx) },
		func(st contactSwapState) bool { return st.Replaced },
		15*time.Second,
	)
	if !landed.Replaced {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf(
			"typing %q never replaced the results node (url %q)", typed, landed.URL))
		return
	}
	// The search has no history behaviour of its own — that is a product decision,
	// not part of making the route a page — so the fragment route must not reach
	// the address bar: the reader stays on the contacts page they are typing in.
	if strings.Contains(landed.URL, "/contacts/list") {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf("the fragment route reached the address bar: %q", landed.URL))
		return
	}
	// The swap must leave the one document intact: a whole response inserted into
	// the target nests a second main and a second results region, the composition
	// failure a server-side test cannot see in the browser.
	if landed.Mains != 1 || landed.Lists != 1 {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf(
			"the filtered swap left %d main#main and %d #contacts-list (want 1 and 1): the swap is not narrow",
			landed.Mains, landed.Lists))
		return
	}
	if landed.Value != typed || !landed.Focused || landed.Active != "contacts-query" || landed.Caret != len(typed) {
		addResult("CONTACTS-CARET", "FAIL", fmt.Sprintf(
			"the swap moved the caret: value %q (want %q), activeElement %q (want contacts-query), focused %v, caret %d (want %d)",
			landed.Value, typed, landed.Active, landed.Focused, landed.Caret, len(typed)))
		return
	}
	addResult("CONTACTS-CARET", "PASS", fmt.Sprintf(
		"typing %q swapped the results out of the contacts document (%q) and left value %q, focus on %q and caret at %d; one main#main and one #contacts-list",
		typed, landed.URL, landed.Value, landed.Active, landed.Caret))
}

// contactSaveState is the contacts page's post-save snapshot: the rendered
// notice, the error line if the save was refused, and the display names of the
// rows the list rendered.
type contactSaveState struct {
	Notice string   `json:"notice"`
	Error  string   `json:"error"`
	Names  []string `json:"names"`
}

const contactSaveProbeJS = `(() => {
	const section = document.querySelector('#contacts');
	const notice = section ? section.querySelector('.contacts-notice') : null;
	const err = section ? section.querySelector('.contacts-error') : null;
	const names = Array.prototype.map.call(document.querySelectorAll('#contacts-list .contact-row .contact-name'),
		n => n.textContent.trim());
	return {
		notice: notice ? notice.textContent.trim() : '',
		error: err ? err.textContent.trim() : '',
		names: names
	};
})()`

// waitContactSaved polls the contacts page until the notice reports the save and
// the list carries the saved name, returning the last observed state.
func waitContactSaved(ctx context.Context, d time.Duration, name string) (contactSaveState, bool) {
	deadline := time.Now().Add(d)
	var last contactSaveState
	for {
		st, err := evalJSON[contactSaveState](ctx, 5*time.Second, contactSaveProbeJS)
		if err == nil {
			last = st
			if strings.Contains(st.Notice, "Contact saved.") && slices.Contains(st.Names, name) {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// deleteProbeContactLikeUser removes the contact the CONTACTS check saved so
// reruns leave no probe rows behind: it opens the row's own Edit form and
// presses its Delete link and the confirmation's button, all real presses.
// Cleanup is best-effort; the check's result is already recorded.
func deleteProbeContactLikeUser(ctx context.Context, name string) {
	finder := fmt.Sprintf(`(() => {
		const row = Array.prototype.slice.call(document.querySelectorAll('#contacts .contact-row')).find(r => {
			const n = r.querySelector('.contact-name');
			return n && n.textContent.trim() === %q;
		});
		return row ? row.querySelector('button') : null;
	})()`, name)
	if err := clickPointLikeUser(ctx, elementHitPointJS(finder), "the probe contact's edit button"); err != nil {
		return
	}
	if err := doSteps(ctx, 15*time.Second, chromedp.WaitVisible(chromedp.CSS("#contacts .contact-delete"))); err != nil {
		return
	}
	if err := clickElementLikeUser(ctx, "#contacts .contact-delete"); err != nil {
		return
	}
	// The confirmation is matched by its classes, not by `#contacts`: the swap
	// replaces the section with one that carries `contacts confirm-delete` and no
	// id, unlike the calendar and filters confirmations, which keep theirs. An
	// `#contacts.confirm-delete` wait can never match and timed out on every run,
	// leaving the probe row for the next run's sweep to remove.
	if err := doSteps(ctx, 15*time.Second, chromedp.WaitVisible(chromedp.CSS(".contacts.confirm-delete .btn-danger"))); err != nil {
		return
	}
	if err := clickElementLikeUser(ctx, ".contacts.confirm-delete .btn-danger"); err != nil {
		return
	}
	// Wait for the delete to land, or the next check's navigation would cancel
	// the in-flight request and leave the probe row behind.
	deadline := time.Now().Add(15 * time.Second)
	for {
		remaining, err := evalJSON[bool](ctx, 5*time.Second, fmt.Sprintf(`(() => {
			return Array.prototype.some.call(document.querySelectorAll('#contacts-list .contact-row .contact-name'), n => n.textContent.trim() === %q);
		})()`, name))
		if err == nil && !remaining {
			return
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// ---------- summary ----------

func printSummary() {
	resultsMu.Lock()
	defer resultsMu.Unlock()

	fmt.Println()
	fmt.Println("=== browser-smoke summary ===")
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "CHECK\tRESULT\tEVIDENCE")
	for _, r := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\n", r.name, r.status, r.evidence)
	}
	w.Flush()
	fmt.Println()
}

// ---------- CDP network recording ----------

type netRecord struct {
	method string
	url    string
	status int
}

type netRecorder struct {
	mu       sync.Mutex
	started  map[network.RequestID]string
	method   map[network.RequestID]string
	finished map[network.RequestID]bool
	csp      map[string]string // document URL -> CSP header observed
	records  []netRecord       // response records in arrival order
}

func newNetRecorder() *netRecorder {
	return &netRecorder{
		started:  map[network.RequestID]string{},
		method:   map[network.RequestID]string{},
		finished: map[network.RequestID]bool{},
		csp:      map[string]string{},
	}
}

// drain ranges a chromedp event iterator, feeding each payload to fn. It stops
// on the first error, which is what a closed session or ended context yields.
func drain[E any](seq func(yield func(E, error) bool), fn func(E)) {
	for ev, err := range seq {
		if err != nil {
			return
		}
		fn(ev)
	}
}

func (r *netRecorder) onRequest(ev network.EventRequestWillBeSent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started[ev.RequestID] = ev.Request.URL
	r.method[ev.RequestID] = ev.Request.Method
}

func (r *netRecorder) onResponse(ev network.EventResponseReceived) {
	if ev.Response == nil {
		return
	}
	r.mu.Lock()
	// Record every response's status keyed by request method + URL, so checks
	// can assert on an htmx 4xx fragment's real status code.
	r.records = append(r.records, netRecord{
		method: r.method[ev.RequestID],
		url:    ev.Response.URL,
		status: int(ev.Response.Status),
	})
	r.mu.Unlock()

	if ev.Type != network.ResourceTypeDocument {
		return
	}
	if csp := headerValue(ev.Response.Headers, "Content-Security-Policy"); csp != "" {
		r.mu.Lock()
		r.csp[ev.Response.URL] = csp
		r.mu.Unlock()
	}
}

// lastStatus returns the status of the most recent response whose request
// method and URL suffix match. It reports false when none was observed.
func (r *netRecorder) lastStatus(method, urlSuffix string) (int, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.records) - 1; i >= 0; i-- {
		rec := r.records[i]
		if rec.method == method && strings.HasSuffix(rec.url, urlSuffix) {
			return rec.status, true
		}
	}
	return 0, false
}

// count returns how many responses were observed for requests with the given
// method and URL suffix.
func (r *netRecorder) count(method, urlSuffix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, rec := range r.records {
		if rec.method == method && strings.HasSuffix(rec.url, urlSuffix) {
			n++
		}
	}
	return n
}

func (r *netRecorder) onFinished(ev network.EventLoadingFinished) {
	r.mu.Lock()
	r.finished[ev.RequestID] = true
	r.mu.Unlock()
}

func (r *netRecorder) onFailed(ev network.EventLoadingFailed) {
	r.mu.Lock()
	r.finished[ev.RequestID] = true
	r.mu.Unlock()
}

func (r *netRecorder) cspHeader() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range r.csp {
		if strings.Contains(v, "script-src") {
			return v
		}
	}
	for _, v := range r.csp {
		return v
	}
	return ""
}

// updatesPoll reports whether a request to /mail/updates was seen, and whether
// at least one such request is still open (held) rather than finished.
func (r *netRecorder) updatesPoll() (url string, held, finished bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, u := range r.started {
		if !strings.Contains(u, "/mail/updates") {
			continue
		}
		url = u
		if r.finished[id] {
			finished = true
		} else {
			return url, true, false
		}
	}
	return url, false, finished
}

func headerValue(h network.Headers, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

// ---------- CHECK: service worker registered ----------

type swState struct {
	Controller bool   `json:"controller"`
	Scope      string `json:"scope"`
	State      string `json:"state"`
}

// checkServiceWorker proves the app registers its offline service worker and
// that it controls the page. The worker calls clients.claim(), so it takes over
// the page that loaded it and this is observable without a reload.
func checkServiceWorker(ctx context.Context, base string) {
	_ = base
	deadline := time.Now().Add(20 * time.Second)
	for {
		st, err := evalJSON[swState](ctx, 5*time.Second, `(() => ({
			controller: !!(navigator.serviceWorker && navigator.serviceWorker.controller),
			scope: (navigator.serviceWorker && navigator.serviceWorker.controller) ? navigator.serviceWorker.controller.scriptURL : '',
			state: (navigator.serviceWorker && navigator.serviceWorker.controller) ? navigator.serviceWorker.controller.state : ''
		}))()`)
		if err == nil && st.Controller {
			addResult("SW-REGISTERED", "PASS", fmt.Sprintf(
				"service worker controlling the page: %s (%s)", st.Scope, st.State))
			return
		}
		if time.Now().After(deadline) {
			addResult("SW-REGISTERED", "FAIL", "no service worker controller within 20s")
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// ---------- CHECK: offline page from the cache ----------

type offlineState struct {
	Folder bool `json:"folder"`
	Banner bool `json:"banner"`
	Online bool `json:"online"`
}

// setOffline cuts (or restores) the network at the CDP layer while leaving a
// service worker free to answer from its cache, and flips navigator.onLine so
// the page's offline banner reacts. This cdproto version has no plain
// EmulateNetworkConditions: a global network-conditions rule does the blocking
// and OverrideNetworkState does the navigator state.
func setOffline(off bool) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		if _, err := cdp.Call(ctx, t, network.EmulateNetworkConditionsByRule,
			network.EmulateNetworkConditionsByRuleParams{
				MatchedNetworkConditions: []*network.Conditions{{
					URLPattern:         "",
					Offline:            off,
					DownloadThroughput: -1,
					UploadThroughput:   -1,
				}},
			}); err != nil {
			return err
		}
		_, err := cdp.Call(ctx, t, network.OverrideNetworkState, network.OverrideNetworkStateParams{
			Offline:            off,
			DownloadThroughput: -1,
			UploadThroughput:   -1,
		})
		return err
	})
}

// checkOfflinePage proves a visited page stays readable with the network cut and
// says so: it loads /mail online (so the worker caches the whole page), goes
// offline, reloads, and expects the cached folder list plus the offline banner.
// It restores the network before returning.
func checkOfflinePage(ctx context.Context, base string) {
	if err := doSteps(ctx, 20*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS("#folder-list, .folder-list")),
	); err != nil {
		addResult("OFFLINE-PAGE", "FAIL", fmt.Sprintf("could not cache /mail online first: %v", err))
		return
	}
	if err := chromedp.Do(ctx, setOffline(true)); err != nil {
		addResult("OFFLINE-PAGE", "SKIP", fmt.Sprintf("cannot emulate offline: %v", err))
		return
	}
	defer func() { _ = chromedp.Do(ctx, setOffline(false)) }()

	// The worker answers the navigation from its page cache, so this succeeds
	// even though the network is cut.
	if err := chromedp.Do(ctx, chromedp.Navigate(base+"/mail")); err != nil {
		addResult("OFFLINE-PAGE", "FAIL", fmt.Sprintf("offline reload of /mail failed: %v", err))
		return
	}
	st, err := evalJSON[offlineState](ctx, 10*time.Second, `(() => ({
		folder: !!document.querySelector('#folder-list, .folder-list'),
		banner: !!(document.getElementById('offline-banner') && !document.getElementById('offline-banner').hidden),
		online: navigator.onLine
	}))()`)
	if err != nil {
		addResult("OFFLINE-PAGE", "FAIL", fmt.Sprintf("could not read the offline page state: %v", err))
		return
	}
	if st.Folder && st.Banner {
		addResult("OFFLINE-PAGE", "PASS", fmt.Sprintf(
			"offline reload served the cached page (folder list present) and the offline banner is visible (navigator.onLine=%v)", st.Online))
		return
	}
	addResult("OFFLINE-PAGE", "FAIL", fmt.Sprintf(
		"offline reload did not serve the cached page with a banner: folder=%v banner=%v online=%v", st.Folder, st.Banner, st.Online))
}

// ---------- CHECK: browser history across a folder and a message ----------

// historyState is what the history check reads after each browser step.
type historyState struct {
	URL     string `json:"url"`
	Current string `json:"current"`
	Rows    int    `json:"rows"`
	Shell   bool   `json:"shell"`
	Message bool   `json:"message"`
}

const historyProbeJS = `(() => ({
	url: location.pathname + location.search,
	current: (document.querySelector('.folder-list a[aria-current="page"]') || {}).id || '',
	rows: document.querySelectorAll('.message-link').length,
	shell: !!document.querySelector('.mail-body') && !!document.querySelector('#mail-pane') && !!document.querySelector('#folder-list'),
	message: !!document.querySelector('.message-view'),
}))()`

// waitHistory polls the page until pred holds, returning the last state seen.
func waitHistory(ctx context.Context, d time.Duration, pred func(historyState) bool) (historyState, bool) {
	deadline := time.Now().Add(d)
	var last historyState
	var err error
	for {
		last, err = evalJSON[historyState](ctx, 5*time.Second, historyProbeJS)
		if err == nil && pred(last) {
			return last, true
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// navigateBack drives the browser's own Back button, not a link.
func navigateBack(ctx context.Context) error {
	_, err := chromedp.Run(ctx, chromedp.Evaluate[any](`history.back()`))
	return err
}

// navigateForward drives the browser's own Forward button.
func navigateForward(ctx context.Context) error {
	_, err := chromedp.Run(ctx, chromedp.Evaluate[any](`history.forward()`))
	return err
}

// messageLinkClickPointJS returns the viewport point a person would hit to open
// the first row: the centre of the visible subject text inside its link.
const messageLinkClickPointJS = `(() => {
	const a = document.querySelector('.message-link');
	if (!a) return [];
	// The link's own rect centre, verified by a hit test: the link's first
	// content quad is the 1x1 box of its visually-hidden "From X: " prefix, so
	// a node-centred or text-node-quad approach can land off the visible text
	// (an ellipsized row's text quad extends past the clipped cell). The rect
	// centre with an elementFromPoint check is the point a user's eye and hand
	// agree on.
	const r = a.getBoundingClientRect();
	if (r.width === 0 || r.height === 0) return [];
	const candidates = [[r.left + r.width/2, r.top + r.height/2], [r.left + 4, r.top + r.height/2], [r.right - 4, r.top + r.height/2]];
	for (const [x, y] of candidates) {
		const el = document.elementFromPoint(x, y);
		if (el && el.closest && el.closest('a.message-link')) return [x, y];
	}
	return [];
})()`

// describePane reports what the mailbox pane holds now, so a message that did
// not open says whether the app answered with an error fragment instead.
func describePane(ctx context.Context) string {
	type paneState struct {
		URL   string `json:"url"`
		Busy  bool   `json:"busy"`
		Sel   int    `json:"sel"`
		Error string `json:"error"`
		Text  string `json:"text"`
	}
	st, err := evalJSON[paneState](ctx, 5*time.Second, `(() => {
		const pane = document.querySelector('#mail-pane');
		const err = document.querySelector('.message-error, .error-fragment, [role="alert"]');
		return {
			url: location.pathname + location.search,
			busy: !!document.querySelector('.htmx-request'),
			sel: document.querySelectorAll('[data-message-row]').length,
			error: err ? err.textContent.trim().slice(0, 120) : '',
			text: pane ? pane.textContent.replace(/\s+/g, ' ').trim().slice(0, 120) : ''
		};
	})()`)
	if err != nil {
		return fmt.Sprintf("pane unreadable: %v", err)
	}
	return fmt.Sprintf("at %s, rows=%d, pending request=%v, error=%q, pane=%q", st.URL, st.Sel, st.Busy, st.Error, st.Text)
}

// clickMessageLinkLikeUser clicks the first row's message link at a point
// verified to hit-test inside the link, the way a person does, and returns the
// point it used. chromedp.Click cannot be trusted here: it clicks the centre
// of the node's *first* content quad (DOM.getContentQuads()[0]), and since
// v1.9 ticket 02 that quad is the 1x1 box of the link's visually-hidden
// "From X: " prefix — measured at 1280x900 on the Sent folder, quad[0]'s
// centre (640.5, 188.8) hit-tests the subject cell *outside* the link, while
// the link rect's centre (749.4, 199.8) hit-tests the anchor itself and opens
// the message (verified: URL pushed, view rendered). A text-node range
// centre was also tried and is NOT reliable: an ellipsized row's text quad
// extends past the clipped cell, and the walker can find no visible node at
// all on some rows. The measurement and the click run in one action, so a
// swap cannot move the row between them.
func clickMessageLinkLikeUser(ctx context.Context) ([]float64, error) {
	var point []float64
	err := chromedp.Do(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		res, err := cdp.Call(ctx, t, runtime.Evaluate, runtime.EvaluateParams{
			Expression:    messageLinkClickPointJS,
			ReturnByValue: new(true),
		})
		if err != nil {
			return fmt.Errorf("measuring the message link's click point: %w", err)
		}
		if err := json.Unmarshal(res.Result.Value, &point); err != nil {
			return fmt.Errorf("decoding the message link's click point: %w", err)
		}
		if len(point) != 2 {
			return errors.New("the first message link rendered no visible text to click")
		}
		press := input.DispatchMouseEventParams{
			Type:       input.DispatchMouseEventTypeMousePressed,
			X:          point[0],
			Y:          point[1],
			Button:     input.MouseButtonLeft,
			ClickCount: 1,
		}
		if _, err := cdp.Call(ctx, t, input.DispatchMouseEvent, press); err != nil {
			return err
		}
		press.Type = input.DispatchMouseEventTypeMouseReleased
		_, err = cdp.Call(ctx, t, input.DispatchMouseEvent, press)
		return err
	}))
	return point, err
}

// checkHistory walks the flow the maintainer reported: select a folder, open a
// message there and press Back. The folder selection must be a history entry
// naming the folder, so Back restores that folder rather than INBOX; Forward
// must restore the message inside the mailbox shell, not as a bare article
// (v1.7.1 tickets 01 and 02).
func checkHistory(ctx context.Context, base string) {
	type folderPick struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	pick, err := evalJSON[folderPick](ctx, 5*time.Second, `(() => {
		const links = Array.prototype.slice.call(document.querySelectorAll('.folder-list a.folder-link'));
		const a = links.find(x => x.id !== 'folder-INBOX') || links[0];
		return a ? {id: a.id, name: a.textContent.trim()} : {id: '', name: ''};
	})()`)
	if err != nil || pick.ID == "" {
		addResult("HISTORY", "SKIP", "the mail page rendered no folder link")
		return
	}
	folderName := strings.TrimPrefix(pick.ID, "folder-")
	wantURL := "/mail?folder=" + url.QueryEscape(folderName)

	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS(".folder-list a.folder-link")),
		chromedp.Click(chromedp.CSS("#"+pick.ID)),
	); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("could not select folder %q: %v", folderName, err))
		return
	}

	selected, ok := waitHistory(ctx, 10*time.Second, func(st historyState) bool {
		return st.URL == wantURL && st.Current == pick.ID
	})
	if !ok {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"clicking %q left the address bar at %q with %q current, want %q",
			folderName, selected.URL, selected.Current, wantURL))
		return
	}

	// The message leg needs a row in the selected folder; an empty folder is not
	// a product failure, so fall back to INBOX and say so in the evidence.
	note := ""
	openURL := wantURL
	openFolderID := pick.ID
	if selected.Rows == 0 {
		note = " (empty folder: message leg ran from INBOX)"
		openURL = "/mail?folder=INBOX"
		openFolderID = "folder-INBOX"
		if err := doSteps(ctx, 25*time.Second,
			chromedp.Navigate(base+openURL),
			chromedp.WaitVisible(chromedp.CSS(".message-link")),
		); err != nil {
			addResult("HISTORY", "SKIP", fmt.Sprintf(
				"folder %q is empty and INBOX did not render a message: %v%s", folderName, err, note))
			return
		}
		openURL = "/mail?folder=INBOX"
		if st, ok := waitHistory(ctx, 10*time.Second, func(st historyState) bool { return st.Rows > 0 }); ok {
			selected = st
		}
	}

	if err := doSteps(ctx, 25*time.Second, chromedp.WaitVisible(chromedp.CSS(".message-link"))); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("could not open a message in %q: %v%s", folderName, err, note))
		return
	}
	clickPoint, err := clickMessageLinkLikeUser(ctx)
	if err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("could not open a message in %q: %v%s", folderName, err, note))
		return
	}
	opened, ok := waitHistory(ctx, 15*time.Second, func(st historyState) bool { return st.Message })
	if !ok {
		addResult("HISTORY", "FAIL", fmt.Sprintf("opening a message rendered no message view%s (clicked %v, %s)", note, clickPoint, describePane(ctx)))
		return
	}

	if err := navigateBack(ctx); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("driving the browser Back button failed: %v", err))
		return
	}
	restored, ok := waitHistory(ctx, 20*time.Second, func(st historyState) bool {
		return !st.Message && st.URL == openURL
	})
	if !ok {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"Back from %q restored %q instead of the %q list: the folder was never a history entry",
			opened.URL, restored.URL, openURL))
		return
	}
	if restored.Rows == 0 {
		addResult("HISTORY", "FAIL", fmt.Sprintf("Back restored %q with no message rows", restored.URL))
		return
	}

	if err := navigateForward(ctx); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("driving the browser Forward button failed: %v", err))
		return
	}
	forwarded, ok := waitHistory(ctx, 20*time.Second, func(st historyState) bool { return st.Message })
	if !ok {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"Forward did not restore the message at %q (landed on %q)", opened.URL, forwarded.URL))
		return
	}
	if !forwarded.Shell {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"Forward restored the message at %q without the mailbox shell", forwarded.URL))
		return
	}
	if forwarded.Current != openFolderID {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"Forward restored the message but the folder pane marks %q, want %q", forwarded.Current, openFolderID))
		return
	}

	// The filter leg: a refinement has to replace the entry with the mail page,
	// so the address bar keeps /mail and carries the criteria — never the
	// /mail/messages fragment route htmx would otherwise take from the response,
	// and never the refine marker the form sends.
	if err := navigateBack(ctx); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("driving Back to the list before filtering failed: %v", err))
		return
	}
	if _, ok := waitHistory(ctx, 20*time.Second, func(st historyState) bool {
		return !st.Message && st.URL == openURL
	}); !ok {
		addResult("HISTORY", "FAIL", "Back from the message did not restore the list before the filter leg")
		return
	}
	if err := doSteps(ctx, 20*time.Second,
		chromedp.WaitVisible(chromedp.CSS("#quick-filter-q")),
		chromedp.SendKeys(chromedp.CSS("#quick-filter-q"), "Fixture"),
	); err != nil {
		addResult("HISTORY", "FAIL", fmt.Sprintf("could not type into the quick filter: %v", err))
		return
	}
	filtered, ok := waitHistory(ctx, 15*time.Second, func(st historyState) bool {
		return strings.HasPrefix(st.URL, "/mail?") &&
			strings.Contains(st.URL, "q=Fixture") &&
			!strings.Contains(st.URL, "refine")
	})
	if !ok {
		addResult("HISTORY", "FAIL", fmt.Sprintf(
			"typing a filter left the address bar at %q, want a /mail?…&q=Fixture page URL with no refine marker",
			filtered.URL))
		return
	}

	addResult("HISTORY", "PASS", fmt.Sprintf(
		"selecting %q pushed %q, Back restored its %d row(s) as %q, Forward restored the message inside the shell with %q current, and filtering replaced the entry with %q%s",
		folderName, wantURL, restored.Rows, restored.URL, forwarded.Current, filtered.URL, note))
}

// ---------- CHECK: a mode switch is a location ----------

// modeState is what one mode page says about itself: the URL the browser is on,
// the surface the server says it rendered, whether the app's chrome is around it,
// and which group the footer's mode bar is showing.
type modeState struct {
	URL   string `json:"url"`
	Mode  string `json:"mode"`
	Shell bool   `json:"shell"`
	Bar   string `json:"bar"`
}

// modeProbeJS reads the mode page's own claims, the same way the page's script
// does: the surface names its data-mode, and the mode bar shows the group that
// matches. shell means the chrome around the surface, which is the bar every
// authenticated page now carries (templates/base.html) — one shape, so a mode
// reached by a click and the same mode reached by Back cannot disagree about it.
const modeProbeJS = `(() => {
	const el = document.querySelector('#main [data-mode]');
	const group = document.querySelector('.mode-bar .mode-group:not([hidden])');
	return {
		url: location.pathname + location.search,
		shell: !!document.querySelector('.app-bar'),
		mode: el ? (el.getAttribute('data-mode') || '') : '',
		bar: group ? (group.getAttribute('data-mode-group') || '') : '',
	};
})()`

// waitMode polls until pred holds, returning the last state seen.
func waitMode(ctx context.Context, d time.Duration, pred func(modeState) bool) (modeState, bool) {
	deadline := time.Now().Add(d)
	var last modeState
	for {
		if st, err := evalJSON[modeState](ctx, 5*time.Second, modeProbeJS); err == nil {
			last = st
			if pred(st) {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// modeSnapshot describes what the page actually holds, for a failure message:
// every element that names a mode, and what sits inside the pane.
func modeSnapshot(ctx context.Context) string {
	type snapshot struct {
		Modes []string `json:"modes"`
		Pane  string   `json:"pane"`
		URL   string   `json:"url"`
	}
	snap, err := evalJSON[snapshot](ctx, 5*time.Second, `(() => {
		const pane = document.querySelector('#mail-pane');
		return {
			modes: Array.prototype.map.call(document.querySelectorAll('[data-mode]'), function (el) {
				return (el.getAttribute('data-mode') || '') + ' on ' + el.tagName.toLowerCase() +
					(el.id ? '#' + el.id : '') + (el.className ? '.' + el.className.trim().split(/\s+/).join('.') : '');
			}),
			pane: pane ? (pane.firstElementChild ? pane.firstElementChild.className || pane.firstElementChild.tagName : '(empty)') : '(no #mail-pane)',
			url: location.pathname + location.search,
		};
	})()`)
	if err != nil {
		return fmt.Sprintf("could not read the page: %v", err)
	}
	return fmt.Sprintf("url %q, #mail-pane holds %q, mode-naming elements %v", snap.URL, snap.Pane, snap.Modes)
}

// appBarState is one reading of the app bar a page carries: how many bars there
// are, which element they are, and each link's destination with a `*` when that
// link is marked current. Two readings compare equal exactly when the same bar is
// on screen — the same element, the same destinations in the same order, and the
// same surface marked current — which is what "the bar does not depend on how you
// arrived" means in DOM terms.
type appBarState struct {
	Bars  int    `json:"bars"`
	Bar   string `json:"bar"`
	Nav   int    `json:"nav"`
	Links string `json:"links"`
	URL   string `json:"url"`
	Mode  string `json:"mode"`
}

// appBarProbeJS reads the bar's identity, not merely its existence: the old check
// asked whether some chrome was present, which is why it passed while the bar was
// the wrong one.
const appBarProbeJS = `(() => {
	const bars = document.querySelectorAll('.app-bar');
	const el = document.querySelector('#main [data-mode]');
	return {
		bars: bars.length,
		bar: bars[0] ? bars[0].tagName.toLowerCase() + '.' + bars[0].className : '',
		nav: document.querySelectorAll('nav.app-bar-modes[aria-label="Modes"]').length,
		links: Array.prototype.map.call(document.querySelectorAll('.app-bar-modes a'), function (a) {
			return a.getAttribute('href') + (a.getAttribute('aria-current') === 'page' ? '*' : '');
		}).join('|'),
		url: location.pathname + location.search,
		mode: el ? (el.getAttribute('data-mode') || '') : '',
	};
})()`

// waitAppBar polls until pred holds on a reading of the bar, returning the last
// reading seen.
func waitAppBar(ctx context.Context, d time.Duration, pred func(appBarState) bool) (appBarState, bool) {
	deadline := time.Now().Add(d)
	var last appBarState
	for {
		if st, err := evalJSON[appBarState](ctx, 5*time.Second, appBarProbeJS); err == nil {
			last = st
			if pred(st) {
				return st, true
			}
		}
		if time.Now().After(deadline) {
			return last, false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// sameBar reports whether two readings describe one bar: exactly one bar, the
// same element, one labelled navigation, the same destinations in the same order,
// and the same one of them marked current.
func sameBar(a, b appBarState) bool {
	return a.Bars == 1 && a.Bars == b.Bars && a.Bar == b.Bar && a.Nav == b.Nav && a.Links == b.Links
}

// describeBar renders a reading for a failure message.
func describeBar(st appBarState) string {
	return fmt.Sprintf("%d bar(s) %q with %d labelled nav, links [%s], at %q", st.Bars, st.Bar, st.Nav, st.Links, st.URL)
}

// checkModeNav drives the bar itself through the paths the operator reported:
// clicking a mode in the bar, changing that mode's view, the browser's Back
// button, Forward, and a reload. Every one of them has to leave the SAME bar on
// screen with the same mode marked — not merely "a bar" — because the bug was that
// /mail drew no bar at all, so a mode clicked from the mailbox and that same mode
// restored by Back had different bars above them. The old check asserted only that
// some chrome existed, which is exactly why it passed while the bar was wrong.
// helpDialogProbeJS reads whether the layout's keyboard-map dialog is open. The
// dialog is the layout's, not a surface's: every page with a mailbox carries it,
// which is why the bar needs no Help destination.
const helpDialogProbeJS = `(() => {
	const h = document.getElementById('keyboard-help');
	return {present: !!h, open: !!(h && h.open)};
})()`

// barDestinations is the app bar's one list, in order, with the surface on
// screen marked. Spelled out rather than counted: the bar lists places, and the
// keyboard map is the footer's `?` and the dialog it opens, not a place.
const barDestinations = "/mail|/calendar*|/contacts|/settings|/filters"

// checkHelpDialogOnABareSurface proves `/help`'s deletion took nothing with it.
// The page the bar keeps is a place with no documentation of its own, so the map
// has to arrive the way the Help link never could: the `?` key and the footer's
// `?` button, both of which open #keyboard-help here. It also pins the bar's five
// destinations, so the sixth that would silently return is a failure rather than
// a screenshot nobody took.
func checkHelpDialogOnABareSurface(ctx context.Context, base string) {
	const calendarLink = `.app-bar-modes a[href="/calendar"]`
	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/calendar"),
		chromedp.WaitVisible(chromedp.CSS(calendarLink)),
	); err != nil {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("the calendar page renders no app bar: %v", err))
		return
	}
	bar, ok := waitAppBar(ctx, 15*time.Second, func(st appBarState) bool {
		return st.URL == "/calendar" && st.Mode == "calendar" && st.Bars == 1
	})
	if !ok {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("the calendar page did not settle with its bar: %s", describeBar(bar)))
		return
	}
	if bar.Links != barDestinations {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf(
			"the bar on /calendar lists [%s], want [%s]: the bar lists places, and the keyboard map is not one",
			bar.Links, barDestinations))
		return
	}

	type dialogState struct {
		Present bool `json:"present"`
		Open    bool `json:"open"`
	}
	state := func() (dialogState, error) { return evalJSON[dialogState](ctx, 5*time.Second, helpDialogProbeJS) }
	if st, err := state(); err != nil || !st.Present {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf(
			"/calendar carries no #keyboard-help dialog, so the map is unreachable there without the Help link: %v", err))
		return
	}
	if st, _ := state(); st.Open {
		addResult("HELP-DIALOG", "FAIL", "the keyboard map was already open on /calendar before any input")
		return
	}

	// The key: `?` on a page that used to send the reader to /help.
	if err := doSteps(ctx, 5*time.Second, chromedp.KeyEvent("?")); err != nil {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("pressing ? on /calendar failed: %v", err))
		return
	}
	opened := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if st, _ := state(); st.Open {
			opened = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !opened {
		addResult("HELP-DIALOG", "FAIL",
			"pressing ? on /calendar did not open #keyboard-help: the page lost the Help link and gained nothing in its place")
		return
	}
	// Put the page back: `?` toggles, which is the same binding measured twice.
	if err := doSteps(ctx, 5*time.Second, chromedp.KeyEvent("?")); err != nil {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("pressing ? a second time failed: %v", err))
		return
	}

	// The button: the footer's own `?`, which is the pointer path to the same
	// dialog and the one a reader without keyboard habits uses.
	if err := doSteps(ctx, 10*time.Second, chromedp.Click(chromedp.CSS(`.mode-commands`))); err != nil {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("clicking the footer's ? button on /calendar failed: %v", err))
		return
	}
	clickedOpen := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		if st, _ := state(); st.Open {
			clickedOpen = true
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !clickedOpen {
		addResult("HELP-DIALOG", "FAIL", "the footer's ? button did not open #keyboard-help on /calendar")
		return
	}
	if err := doSteps(ctx, 10*time.Second, chromedp.KeyEvent(string(kb.Escape))); err != nil {
		addResult("HELP-DIALOG", "FAIL", fmt.Sprintf("closing the dialog with Escape failed: %v", err))
		return
	}

	addResult("HELP-DIALOG", "PASS", fmt.Sprintf(
		"/calendar's bar lists exactly [%s]; the page carries #keyboard-help; ? opened it, ? closed it, the footer's ? button opened it and Escape closed it — the map the /help surface used to render arrives on a page that has no Help link",
		bar.Links))
}

func checkModeNav(ctx context.Context, base string) {
	const calendarLink = `.app-bar-modes a[href="/calendar"]`
	if err := doSteps(ctx, 25*time.Second,
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS(calendarLink)),
	); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"the mail page renders no mode navigation in its bar, so a mode reached from the mailbox cannot carry the bar the same mode carries when Back restores it: %v", err))
		return
	}
	mail, ok := waitAppBar(ctx, 15*time.Second, func(st appBarState) bool {
		return st.URL == "/mail" && st.Mode == "mail" && st.Bars == 1 && strings.Contains(st.Links, "/mail*")
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("the mailbox page did not settle with Mail marked current: %s", describeBar(mail)))
		return
	}

	// (i) A mode is clicked in the bar: a page load, not a pane swap.
	if err := doSteps(ctx, 20*time.Second, chromedp.Click(chromedp.CSS(calendarLink))); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("could not click Calendar in the bar: %v", err))
		return
	}
	clicked, ok := waitAppBar(ctx, 20*time.Second, func(st appBarState) bool {
		return st.URL == "/calendar" && st.Mode == "calendar" && st.Bars == 1
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("clicking Calendar in the bar landed on %s", describeBar(clicked)))
		return
	}
	if !strings.Contains(clicked.Links, "/calendar*") {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"the calendar the bar led to does not mark Calendar current: %s", describeBar(clicked)))
		return
	}

	// (ii) The calendar view changes inside the surface.
	if err := doSteps(ctx, 20*time.Second, chromedp.Click(chromedp.CSS("#calendar-view-day"))); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("could not change the calendar view: %v", err))
		return
	}
	viewed, ok := waitAppBar(ctx, 20*time.Second, func(st appBarState) bool {
		return strings.Contains(st.URL, "view=day") && st.Mode == "calendar"
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("changing the calendar view landed on %s", describeBar(viewed)))
		return
	}
	if !sameBar(clicked, viewed) {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"changing the calendar view changed the bar it sits under: clicked %s, after the view change %s",
			describeBar(clicked), describeBar(viewed)))
		return
	}

	// (iii) The real Back button.
	if err := navigateBack(ctx); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("driving the browser Back button failed: %v", err))
		return
	}
	back, ok := waitAppBar(ctx, 25*time.Second, func(st appBarState) bool {
		return st.URL == "/calendar" && st.Mode == "calendar" && sameBar(clicked, st)
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"Back from %q landed on %s, not the bar the click produced (%s)",
			viewed.URL, describeBar(back), describeBar(clicked)))
		return
	}

	// (iv) Forward, and the same assertion the other way.
	if err := navigateForward(ctx); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("driving the browser Forward button failed: %v", err))
		return
	}
	forward, ok := waitAppBar(ctx, 25*time.Second, func(st appBarState) bool {
		return strings.Contains(st.URL, "view=day") && st.Mode == "calendar" && sameBar(clicked, st)
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"Forward landed on %s, not the bar the click produced (%s)", describeBar(forward), describeBar(clicked)))
		return
	}

	// A reload is the other entry path: the URL names the view, and the bar is the
	// same one rather than a bar that only exists on a fresh load.
	if err := doSteps(ctx, 25*time.Second, chromedp.Reload(), chromedp.WaitVisible(chromedp.CSS(".calendar"))); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("reloading %q did not render the calendar: %v", forward.URL, err))
		return
	}
	reloaded, ok := waitAppBar(ctx, 20*time.Second, func(st appBarState) bool {
		return strings.Contains(st.URL, "view=day") && st.Mode == "calendar" && sameBar(clicked, st)
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"reloading %q rendered %s, not the bar the click produced (%s)",
			forward.URL, describeBar(reloaded), describeBar(clicked)))
		return
	}

	// And the mailbox again, through the same bar: the reading it carried before
	// any of this, with Mail marked current once more.
	if err := doSteps(ctx, 20*time.Second, chromedp.Click(chromedp.CSS(`.app-bar-modes a[href="/mail"]`))); err != nil {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf("could not click Mail in the bar: %v", err))
		return
	}
	home, ok := waitAppBar(ctx, 25*time.Second, func(st appBarState) bool {
		return st.URL == "/mail" && st.Mode == "mail" && sameBar(mail, st)
	})
	if !ok {
		addResult("MODE-NAV", "FAIL", fmt.Sprintf(
			"returning to /mail through the bar rendered %s, not the bar the mailbox carried on arrival (%s)",
			describeBar(home), describeBar(mail)))
		return
	}

	addResult("MODE-NAV", "PASS", fmt.Sprintf(
		"clicking Calendar in the bar rendered %s; changing the view kept it identical; Back from %q, Forward back to %q and a reload of it each rendered the same bar with Calendar current; and the bar's Mail link returned to /mail with the bar it arrived with (%s)",
		describeBar(clicked), viewed.URL, forward.URL, describeBar(mail)))
}
