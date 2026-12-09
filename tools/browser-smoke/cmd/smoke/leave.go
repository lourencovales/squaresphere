package main

// This file is ticket 23's browser half: it drives the real click path out of a
// message body and back. The main module's tests pin the markup and the rewrite;
// only a browser can prove that the sandbox's two popup tokens are enough for a
// message link to open the same-origin leave warning, that the warning's
// Continue control navigates to the destination it named, and that Go back
// returns to the message.
//
// The destination is this app's own /login page rather than a host on the
// internet: the probe VM has no outbound network, and a same-origin http URL is
// validated, warned about and navigated to exactly like a foreign one, while
// leaving an observable load behind.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

// imapLinkScript appends one HTML-only message whose body carries a single
// external link. SPIKE_DEST is the destination the link points at. The link's
// text is non-breaking spaces only: the probe account renders plain text first,
// and a body whose visible text collapses to "" is the one case the reader keeps
// the sandboxed frame for, so the link has to carry no words to be seen in one.
const imapLinkScript = `
import imaplib, os, sys, time
host=os.environ["SPIKE_IMAP_HOST"]; port=int(os.environ["SPIKE_IMAP_PORT"])
user=os.environ["SPIKE_IMAP_USER"]; pw=os.environ["SPIKE_IMAP_PASS"]
subj=os.environ["SPIKE_SUBJECT"]; dest=os.environ["SPIKE_DEST"]
msg=("From: Spike Sender <spike@example.test>\r\n"
     "To: "+user+"\r\n"
     "Subject: "+subj+"\r\n"
     "Date: "+imaplib.Time2Internaldate(time.time())+"\r\n"
     "Message-ID: <"+subj+"@spike.example>\r\n"
     "MIME-Version: 1.0\r\n"
     "Content-Type: text/html; charset=utf-8\r\n"
     "\r\n"
     "<!doctype html><html><head><title>spike link</title></head><body>"
     "<p><a href=\""+dest+"\">"+("&nbsp;"*40)+"</a></p>"
     "</body></html>\r\n").encode("utf-8")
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

// leavePageState is what the probe reads from the warning page.
type leavePageState struct {
	Heading  string `json:"heading"`
	URL      string `json:"url"`
	Continue string `json:"contHref"`
	Target   string `json:"contTarget"`
	Rel      string `json:"contRel"`
	Back     string `json:"back"`
}

// checkLeaveLink appends a message with one external link, opens it, clicks the
// link inside the sandboxed frame and follows the warning page both ways.
func checkLeaveLink(ctx context.Context, base string, env map[string]string) {
	if env["SQUARESPHERE_IMAP_HOST"] == "" || env["SQUARESPHERE_TEST1_PASS"] == "" {
		addResult("LEAVE-LINK", "SKIP", "IMAP settings missing from dev.env")
		return
	}
	dest := base + "/login?probe=leave"
	subject := fmt.Sprintf("spike-link-%d", time.Now().UnixNano())
	defer func() { _, _ = runIMAP(env, imapCleanupScript, subject) }()

	if out, err := runIMAP(env, imapLinkScript, subject, "SPIKE_DEST="+dest); err != nil {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("IMAP APPEND failed: %v (%s)", err, out))
		return
	}
	if err := openMessageWithFrame(ctx, base, subject); err != nil {
		addResult("LEAVE-LINK", "FAIL", err.Error())
		return
	}

	// The rewrite is observable in the parent: srcdoc is an attribute, so the
	// frame's sandbox does not hide it.
	srcdoc, err := evalJSON[string](ctx, 5*time.Second, `(() => {
		const f = document.querySelector('iframe[data-message-frame]');
		return f ? f.getAttribute('srcdoc') : '';
	})()`)
	if err != nil {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("could not read the frame's srcdoc: %v", err))
		return
	}
	if !strings.Contains(srcdoc, `href="/leave?`) || !strings.Contains(srcdoc, "url="+url.QueryEscape(dest)) {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf(
			"the frame's external link was not rewritten to /leave carrying %q; srcdoc head: %s",
			url.QueryEscape(dest), truncate(srcdoc, 240)))
		return
	}
	if strings.Contains(srcdoc, `href="`+dest) {
		addResult("LEAVE-LINK", "FAIL", "the frame still carries the bare external href")
		return
	}
	sandbox, _ := evalJSON[string](ctx, 5*time.Second, `(() => {
		const f = document.querySelector('iframe[data-message-frame]');
		return f ? f.getAttribute('sandbox') : '';
	})()`)

	// First pass: a real mouse click on the link inside the frame, then Go back.
	warnID, warnURL, ok := clickFrameLinkAndFindWarning(ctx)
	if !ok {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf(
			"clicking the link inside the frame (sandbox=%q) opened no /leave page; tabs: %v", sandbox, targetURLs(ctx)))
		return
	}
	var warn leavePageState
	var backURL string
	err = withWarningTab(ctx, warnID, func(tctx context.Context, st leavePageState) error {
		warn = st
		switch {
		case st.Heading != "You are about to leave webmail":
			return fmt.Errorf("warning page heading = %q", st.Heading)
		case !strings.Contains(st.URL, dest):
			return fmt.Errorf("warning page does not name the destination %q: it shows %q", dest, st.URL)
		case st.Continue != dest || st.Target != "_blank" ||
			!strings.Contains(st.Rel, "noopener") || !strings.Contains(st.Rel, "noreferrer"):
			return fmt.Errorf("Continue control = %q target=%q rel=%q, want the destination, _blank, noopener noreferrer",
				st.Continue, st.Target, st.Rel)
		case !strings.Contains(st.Back, "/mail/message?"):
			return fmt.Errorf("Go back points at %q, not the message view", st.Back)
		}
		if err := clickElement(tctx, "a.btn-secondary"); err != nil {
			return err
		}
		u, ok := waitTargetURL(ctx, func(u string) bool { return strings.Contains(u, "/mail/message?") }, 20*time.Second)
		if !ok {
			return fmt.Errorf("Go back did not return to the message; tabs: %v", targetURLs(ctx))
		}
		backURL = u
		return nil
	})
	if err != nil {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("%v (warning tab was %q)", err, warnURL))
		return
	}
	_ = warn

	// Second pass, from the message tab: click the link again and follow
	// Continue, which must open the destination in a tab of its own.
	if err := openMessageWithFrame(ctx, base, subject); err != nil {
		addResult("LEAVE-LINK", "FAIL", err.Error())
		return
	}
	warnID, _, ok = clickFrameLinkAndFindWarning(ctx)
	if !ok {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf(
			"the second click opened no /leave page; tabs: %v", targetURLs(ctx)))
		return
	}
	err = withWarningTab(ctx, warnID, func(tctx context.Context, st leavePageState) error {
		if st.Continue != dest {
			return fmt.Errorf("Continue control = %q, want %q", st.Continue, dest)
		}
		if err := clickElement(tctx, "a.btn-primary"); err != nil {
			return err
		}
		if _, ok := waitTargetURL(ctx, func(u string) bool { return strings.Contains(u, dest) }, 20*time.Second); !ok {
			return fmt.Errorf("Continue opened no tab at %q; tabs: %v", dest, targetURLs(ctx))
		}
		return nil
	})
	if err != nil {
		addResult("LEAVE-LINK", "FAIL", err.Error())
		return
	}

	addResult("LEAVE-LINK", "PASS", fmt.Sprintf(
		"message link in sandbox=%q clicked -> %q; Continue opened %q in a new tab; Go back returned to %q",
		sandbox, warnURL, dest, backURL))
}

// openMessageWithFrame navigates to /mail, waits for the appended message to be
// reconciled into the list, opens it and waits for the sandboxed frame.
func openMessageWithFrame(ctx context.Context, base, subject string) error {
	if err := ensureMailRows(ctx, base); err != nil {
		return fmt.Errorf("could not open /mail: %w", err)
	}
	clickJS := fmt.Sprintf(`(() => {
		const link = Array.prototype.slice.call(document.querySelectorAll('#message-list a.message-link'))
			.find(a => a.textContent.indexOf(%q) !== -1);
		if (!link) return false;
		link.click();
		return true;
	})()`, subject)
	deadline := time.Now().Add(35 * time.Second)
	for {
		clicked, _ := evalJSON[bool](ctx, 5*time.Second, clickJS)
		if clicked {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("appended message %q was not reconciled into the list", subject)
		}
		time.Sleep(400 * time.Millisecond)
	}
	waitForIframe(ctx, 10*time.Second)
	present, _ := evalJSON[bool](ctx, 5*time.Second, `!!document.querySelector('iframe[data-message-frame]')`)
	if !present {
		return fmt.Errorf("the opened message rendered no sandboxed frame")
	}
	return nil
}

// clickFrameLinkAndFindWarning clicks the redirector link inside the message
// frame with a real mouse press — a script click would be a popup without user
// activation — and returns the tab that opened.
func clickFrameLinkAndFindWarning(ctx context.Context) (target.ID, string, bool) {
	x, y, err := frameLinkPoint(ctx)
	if err != nil {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("could not locate the link inside the frame: %v", err))
		return "", "", false
	}
	if err := clickPoint(ctx, x, y); err != nil {
		addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("could not click the link inside the frame at (%.0f,%.0f): %v", x, y, err))
		return "", "", false
	}
	return findTarget(ctx, func(u string) bool { return strings.Contains(u, "/leave?") }, 15*time.Second)
}

// frameLinkPoint returns the viewport coordinates of the redirector link inside
// the sandboxed frame: the iframe's box plus the link's own box, measured in an
// isolated world created inside the frame's document.
func frameLinkPoint(ctx context.Context) (x, y float64, err error) {
	frameID, _, err := srcdocFrame(ctx)
	if err != nil || frameID == "" {
		return 0, 0, fmt.Errorf("no about:srcdoc frame: %w", err)
	}
	type box struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
		W float64 `json:"w"`
		H float64 `json:"h"`
	}
	scrolled, err := evalJSON[bool](ctx, 5*time.Second, `(() => {
		const f = document.querySelector('iframe[data-message-frame]');
		if (!f) return false;
		f.scrollIntoView({block: 'center'});
		return true;
	})()`)
	if err != nil || !scrolled {
		return 0, 0, fmt.Errorf("could not scroll the message frame into view: %v", err)
	}
	outer, err := evalJSON[box](ctx, 5*time.Second, `(() => {
		const f = document.querySelector('iframe[data-message-frame]');
		const r = f.getBoundingClientRect();
		return {x: r.left, y: r.top, w: r.width, h: r.height};
	})()`)
	if err != nil {
		return 0, 0, fmt.Errorf("measure the frame: %w", err)
	}
	inner, err := evalFrame[box](ctx, frameID, `(() => {
		const a = document.querySelector('a[href^="/leave?"]');
		if (!a) return null;
		const r = a.getBoundingClientRect();
		return {x: r.left, y: r.top, w: r.width, h: r.height};
	})()`)
	if err != nil {
		return 0, 0, fmt.Errorf("measure the link inside the frame: %w", err)
	}
	if inner.W == 0 || inner.H == 0 {
		return 0, 0, fmt.Errorf("the frame carries no redirector link")
	}
	x, y = outer.X+inner.X+inner.W/2, outer.Y+inner.Y+inner.H/2
	if x < outer.X || y < outer.Y || x > outer.X+outer.W || y > outer.Y+outer.H {
		return 0, 0, fmt.Errorf("the link's point (%.0f,%.0f) is outside the frame box (%.0f,%.0f %.0fx%.0f)",
			x, y, outer.X, outer.Y, outer.W, outer.H)
	}
	return x, y, nil
}

// withWarningTab attaches to the warning tab, hands the caller its page state and
// a context bound to it, and detaches when the caller is done. The attachment is
// shared because chromedp closes an attached target when the attaching context is
// cancelled: a read and a click on the same tab have to happen under one
// attachment.
func withWarningTab(ctx context.Context, id target.ID, fn func(tctx context.Context, st leavePageState) error) error {
	tctx, cancel := chromedp.NewContext(ctx, chromedp.WithTargetID(id))
	defer cancel()
	if _, err := chromedp.Run(tctx, chromedp.Func(func(context.Context, *chromedp.Target) error { return nil })); err != nil {
		return fmt.Errorf("attach to the warning tab: %w", err)
	}
	var st leavePageState
	st, err := evalJSON[leavePageState](tctx, 8*time.Second, `(() => {
		const h1 = document.querySelector('#leave-title');
		const url = document.querySelector('.leave-url');
		const cont = document.querySelector('a.btn-primary');
		const back = document.querySelector('a.btn-secondary');
		return {
			heading: h1 ? h1.textContent.trim() : '',
			url: url ? url.textContent.trim() : '',
			contHref: cont ? cont.getAttribute('href') : '',
			contTarget: cont ? cont.getAttribute('target') : '',
			contRel: cont ? cont.getAttribute('rel') : '',
			back: back ? back.getAttribute('href') : ''
		};
	})()`)
	if err != nil {
		return fmt.Errorf("read the warning page: %w", err)
	}
	return fn(tctx, st)
}

// clickElement presses the element matching selector with a real mouse event in
// the tab the context is attached to.
func clickElement(ctx context.Context, selector string) error {
	pt, err := evalJSON[struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	}](ctx, 5*time.Second, fmt.Sprintf(`(() => {
		const el = document.querySelector(%q);
		if (!el) return {x: -1, y: -1};
		el.scrollIntoView({block: 'center'});
		const r = el.getBoundingClientRect();
		return {x: r.left + r.width/2, y: r.top + r.height/2};
	})()`, selector))
	if err != nil {
		return fmt.Errorf("measure %s: %w", selector, err)
	}
	if pt.X < 0 || pt.Y < 0 {
		return fmt.Errorf("the warning page has no %s", selector)
	}
	if err := clickPoint(ctx, pt.X, pt.Y); err != nil {
		return fmt.Errorf("click %s: %w", selector, err)
	}
	return nil
}

// clickPoint dispatches a left-button press and release at (x, y) on the tab
// the context is attached to.
func clickPoint(ctx context.Context, x, y float64) error {
	_, err := chromedp.Run(ctx, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		for _, typ := range []input.DispatchMouseEventType{
			input.DispatchMouseEventTypeMousePressed,
			input.DispatchMouseEventTypeMouseReleased,
		} {
			if _, err := cdp.Call(ctx, t, input.DispatchMouseEvent, input.DispatchMouseEventParams{
				Type:       typ,
				X:          x,
				Y:          y,
				Button:     input.MouseButtonLeft,
				ClickCount: 1,
			}); err != nil {
				return err
			}
		}
		return nil
	}))
	return err
}

// waitTargetURL polls the browser's page targets for one whose URL matches want.
func waitTargetURL(ctx context.Context, want func(string) bool, d time.Duration) (string, bool) {
	deadline := time.Now().Add(d)
	for {
		for _, u := range targetURLs(ctx) {
			if want(u) {
				return u, true
			}
		}
		if time.Now().After(deadline) {
			return "", false
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// findTarget returns the first browser target whose URL matches want.
func findTarget(ctx context.Context, want func(string) bool, d time.Duration) (target.ID, string, bool) {
	deadline := time.Now().Add(d)
	for {
		// target.getTargets is a browser-domain command: on a page session it
		// fails, which would read exactly like "no popup opened".
		res, err := chromedp.CallBrowser(ctx, target.GetTargets, target.GetTargetsParams{})
		if err == nil {
			for _, info := range res.TargetInfos {
				if info.Type != "page" {
					continue
				}
				if want(info.URL) {
					return info.TargetID, info.URL, true
				}
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				addResult("LEAVE-LINK", "FAIL", fmt.Sprintf("could not list browser targets: %v", err))
			}
			return "", "", false
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// targetURLs lists the browser's page targets, for evidence lines.
func targetURLs(ctx context.Context) []string {
	res, err := chromedp.CallBrowser(ctx, target.GetTargets, target.GetTargetsParams{})
	if err != nil {
		return []string{"<error: " + err.Error() + ">"}
	}
	var urls []string
	for _, info := range res.TargetInfos {
		if info.Type == "page" {
			urls = append(urls, info.URL)
		}
	}
	return urls
}

// srcdocFrame returns the first (depth-first) frame whose URL is about:srcdoc,
// i.e. the sandboxed message body frame.
func srcdocFrame(ctx context.Context) (cdp.FrameID, string, error) {
	res, err := chromedp.Call(ctx, page.GetFrameTree, cdp.Empty{})
	if err != nil {
		return "", "", err
	}
	var found cdp.FrameID
	var url string
	var walk func(ft *page.FrameTree)
	walk = func(ft *page.FrameTree) {
		if ft == nil || ft.Frame == nil {
			return
		}
		if found == "" && strings.HasPrefix(ft.Frame.URL, "about:srcdoc") {
			found, url = ft.Frame.ID, ft.Frame.URL
			return
		}
		for _, c := range ft.ChildFrames {
			walk(c)
		}
	}
	walk(res.FrameTree)
	return found, url, nil
}

// evalFrame evaluates expr in an isolated world created for frameID. The
// sandboxed message iframe has an opaque origin, so the parent cannot read its
// document; createIsolatedWorld is the supported way to measure inside it.
func evalFrame[T any](ctx context.Context, frameID cdp.FrameID, expr string) (T, error) {
	var zero T
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	w, err := chromedp.Call(tctx, page.CreateIsolatedWorld, page.CreateIsolatedWorldParams{
		FrameID:   frameID,
		WorldName: "smoke-leave",
	})
	if err != nil {
		return zero, err
	}
	res, err := chromedp.Call(tctx, runtime.Evaluate, runtime.EvaluateParams{
		Expression:    expr,
		ContextID:     w.ExecutionContextID,
		ReturnByValue: leaveBoolp(true),
	})
	if err != nil {
		return zero, err
	}
	if res.ExceptionDetails != nil {
		return zero, fmt.Errorf("js exception: %s", res.ExceptionDetails.Text)
	}
	if res.Result == nil || len(res.Result.Value) == 0 {
		return zero, fmt.Errorf("empty evaluation result")
	}
	if err := json.Unmarshal([]byte(res.Result.Value), &zero); err != nil {
		return zero, err
	}
	return zero, nil
}

// leaveBoolp is the pointer CreateIsolatedWorld's ReturnByValue option takes.
func leaveBoolp(b bool) *bool { return &b }

// truncate shortens s to at most n bytes, for evidence lines.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
