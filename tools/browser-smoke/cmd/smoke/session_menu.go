// The app bar's session menu (v2.0 ticket 08b): on a phone the bar carries one
// compact control in place of the inline identity and Sign out, and the control
// opens the menu that holds them.
//
// The check drives the real thing at the two phone widths a build is specified
// at: it reads the rendered bar, taps the control with a hit-tested click, reads
// what the tap revealed, presses Escape, and reads what that closed — then
// repeats the layout half at 360x640 and at a desktop width, where the bar must
// be the inline line it has always been. No screenshot is involved: the numbers
// are the evidence.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// sessionMenuState is everything one reading of the bar reports: who is drawn,
// in which shape, and what the menu is doing.
type sessionMenuState struct {
	// The bar it drew, and whether the five destinations are in it.
	BarHeight         float64 `json:"barHeight"`
	Rows              int     `json:"rows"`
	Destinations      int     `json:"destinations"`
	DestinationsShown int     `json:"destinationsShown"`
	// MinDestination is the shortest destination link's block size: the touch
	// target the bar owes every place it leads to.
	MinDestination float64 `json:"minDestination"`
	Overflow       int     `json:"overflow"`

	// The phone's control, and the menu it opens.
	SummaryShown     bool    `json:"summaryShown"`
	SummaryWidth     float64 `json:"summaryWidth"`
	SummaryHeight    float64 `json:"summaryHeight"`
	SummaryName      string  `json:"summaryName"`
	MenuOpen         bool    `json:"menuOpen"`
	Expanded         string  `json:"expanded"`
	Controls         string  `json:"controls"`
	ControlsResolved bool    `json:"controlsResolved"`

	// What the menu holds: the inline line's own two controls.
	Identity      string `json:"identity"`
	IdentityShown bool   `json:"identityShown"`
	SignoutShown  bool   `json:"signoutShown"`
	FormPost      bool   `json:"formPost"`
	FormAction    string `json:"formAction"`
	CSRF          bool   `json:"csrf"`

	// Where focus went when the menu closed.
	FocusOnSummary bool `json:"focusOnSummary"`
}

const sessionMenuJS = `(() => {
	const bar = document.querySelector('.app-bar');
	const menu = bar && bar.querySelector('.app-bar-menu');
	const summary = menu && menu.querySelector('summary');
	const menuBody = document.getElementById('app-bar-menu-body');
	const identity = menuBody && menuBody.querySelector('.identity');
	const form = menuBody && menuBody.querySelector('form.signout');
	const signout = form && form.querySelector('button[type=submit]');
	// painted answers what the browser actually draws. A closed disclosure's
	// content is laid out but skipped: the box has a width and a height and no
	// ancestor to blame, because the skipping is the details' ::details-content
	// box, a pseudo-element, so the disclosure's own computed content-visibility is
	// asked separately.
	const foldedAway = (el) => {
		for (let n = el; n; n = n.parentElement) {
			if (n.tagName !== 'DETAILS') continue;
			// The summary is the control, not the content: it sits outside the
			// ::details-content box the closed disclosure skips.
			const sum = n.querySelector(':scope > summary');
			if (sum && (el === sum || sum.contains(el))) continue;
			const cs = getComputedStyle(n, '::details-content');
			if (cs.contentVisibility === 'hidden' || cs.display === 'none') return true;
		}
		return false;
	};
	const painted = (el) => {
		if (!el || foldedAway(el)) return false;
		for (let n = el; n; n = n.parentElement) {
			const cs = getComputedStyle(n);
			if (cs.display === 'none' || cs.visibility === 'hidden') return false;
		}
		return el.getBoundingClientRect().width > 0 && el.getBoundingClientRect().height > 0;
	};
	const links = bar ? [...bar.querySelectorAll('.app-bar-modes a')] : [];
	const tops = new Set();
	for (const a of links) tops.add(Math.round(a.getBoundingClientRect().top));
	if (painted(summary)) tops.add(Math.round(summary.getBoundingClientRect().top));
	const r = summary ? summary.getBoundingClientRect() : {width: 0, height: 0};
	return {
		barHeight: bar ? +bar.getBoundingClientRect().height.toFixed(2) : -1,
		rows: tops.size,
		destinations: links.length,
		destinationsShown: links.filter(painted).length,
		minDestination: links.length ? +Math.min(...links.map((a) => a.getBoundingClientRect().height)).toFixed(2) : -1,
		overflow: document.documentElement.scrollWidth - window.innerWidth,
		summaryShown: painted(summary),
		summaryWidth: +r.width.toFixed(2),
		summaryHeight: +r.height.toFixed(2),
		summaryName: summary ? summary.textContent.replace(/\s+/g, ' ').trim() : '',
		menuOpen: !!(menu && menu.open),
		expanded: summary ? summary.getAttribute('aria-expanded') : '',
		controls: summary ? (summary.getAttribute('aria-controls') || '') : '',
		controlsResolved: !!(summary && menuBody && summary.getAttribute('aria-controls') === menuBody.id),
		identity: identity ? identity.textContent.trim() : '',
		identityShown: painted(identity),
		signoutShown: painted(signout),
		formPost: !!form && form.getAttribute('method').toLowerCase() === 'post',
		formAction: form ? form.getAttribute('action') : '',
		csrf: !!(form && form.querySelector('input[name=csrf_token]')),
		focusOnSummary: !!(summary && document.activeElement === summary),
	};
})()`

// checkSessionMenu proves the bar's two shapes at the widths they are for: one
// row with the five destinations and the compact menu control on a phone, the
// menu's own contents behind it, Escape closing them and handing focus back, and
// the inline identity and Sign out on a desktop.
func checkSessionMenu(ctx context.Context, base, user string) {
	const name = "SESSION-MENU"
	const phoneWidth, phoneHeight = 390, 844
	const narrowWidth, narrowHeight = 360, 640
	const desktopWidth, desktopHeight = 1440, 900

	defer func() {
		if err := doSteps(ctx, 5*time.Second, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			_, err := cdp.Call(ctx, t, emulation.ClearDeviceMetricsOverride, cdp.Empty{})
			return err
		})); err != nil {
			fmt.Fprintln(os.Stderr, "restore viewport after SESSION-MENU:", err)
		}
	}()

	read := func() (sessionMenuState, error) {
		return evalJSON[sessionMenuState](ctx, 5*time.Second, sessionMenuJS)
	}

	// ---- the phone: one row, one control, and the menu it opens ----
	if err := doSteps(ctx, 25*time.Second,
		chromedp.EmulateViewport(phoneWidth, phoneHeight),
		chromedp.Navigate(base+"/mail"),
		chromedp.WaitVisible(chromedp.CSS(".app-bar")),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not load /mail at %dx%d: %v", phoneWidth, phoneHeight, err))
		return
	}
	closed, err := read()
	if err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not read the app bar at %dx%d: %v", phoneWidth, phoneHeight, err))
		return
	}
	switch {
	case closed.Destinations != 5 || closed.DestinationsShown != 5:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar draws %d of %d destinations",
			phoneWidth, phoneHeight, closed.DestinationsShown, closed.Destinations))
		return
	case closed.Rows != 1:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar took %d rows (height %.1fpx); the five destinations and the control belong in one",
			phoneWidth, phoneHeight, closed.Rows, closed.BarHeight))
		return
	case !closed.SummaryShown:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the session menu's control is not painted", phoneWidth, phoneHeight))
		return
	case closed.SummaryWidth < 44 || closed.SummaryHeight < 44:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the session control is %.1fx%.1f, under the 44x44 touch floor",
			phoneWidth, phoneHeight, closed.SummaryWidth, closed.SummaryHeight))
		return
	case closed.SummaryName != "Account menu":
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the control's accessible name is %q, want %q",
			phoneWidth, phoneHeight, closed.SummaryName, "Account menu"))
		return
	case !closed.ControlsResolved:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d aria-controls=%q does not resolve to the menu's body",
			phoneWidth, phoneHeight, closed.Controls))
		return
	case closed.MenuOpen || closed.Expanded != "false":
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the menu starts open=%v, aria-expanded=%q",
			phoneWidth, phoneHeight, closed.MenuOpen, closed.Expanded))
		return
	case closed.IdentityShown || closed.SignoutShown:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the identity and Sign out are painted on the bar as well as in the menu",
			phoneWidth, phoneHeight))
		return
	case closed.Overflow > 0:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar overflows the window by %dpx", phoneWidth, phoneHeight, closed.Overflow))
		return
	case closed.MinDestination < 44:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the shortest destination link is %.1fpx tall, under the 44px touch floor; only the account control is 44x44",
			phoneWidth, phoneHeight, closed.MinDestination))
		return
	case closed.BarHeight < 60.5 || closed.BarHeight > 61.5:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar measured %.1fpx, want 61.0 (the 44px account control plus the bar's padding define it, and taller links may not grow it)",
			phoneWidth, phoneHeight, closed.BarHeight))
		return
	}

	// A real tap: chromedp.Click hit-tests the control's centre, so this fails if
	// anything covers it.
	if err := doSteps(ctx, 10*time.Second, chromedp.Click(chromedp.CSS(".app-bar-menu > summary"))); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the session control could not be clicked: %v", phoneWidth, phoneHeight, err))
		return
	}
	// The disclosure's toggle is a queued event, so the attribute it keeps in step
	// is read until it agrees with the state, not once against it.
	opened := sessionMenuState{}
	for deadline := time.Now().Add(5 * time.Second); ; {
		opened, err = read()
		if err == nil && opened.MenuOpen && opened.Expanded == "true" {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	switch {
	case err != nil:
		addResult(name, "FAIL", fmt.Sprintf("could not read the bar after tapping the control: %v", err))
		return
	case !opened.MenuOpen || opened.Expanded != "true":
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d tapping the control left the menu open=%v, aria-expanded=%q",
			phoneWidth, phoneHeight, opened.MenuOpen, opened.Expanded))
		return
	case opened.Identity != "Signed in as "+user || !opened.IdentityShown:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the open menu does not paint the identity (%q, shown=%v)",
			phoneWidth, phoneHeight, opened.Identity, opened.IdentityShown))
		return
	case !opened.SignoutShown || !opened.FormPost || opened.FormAction != "/logout" || !opened.CSRF:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the open menu's Sign out is not the POST /logout form with its token (shown=%v method post=%v action=%q csrf=%v)",
			phoneWidth, phoneHeight, opened.SignoutShown, opened.FormPost, opened.FormAction, opened.CSRF))
		return
	case opened.Overflow > 0:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d opening the menu overflows the window by %dpx", phoneWidth, phoneHeight, opened.Overflow))
		return
	}

	// Escape closes it and hands focus back to the control that opened it.
	if err := doSteps(ctx, 10*time.Second,
		chromedp.KeyEvent(string(kb.Escape)),
		chromedp.Sleep(150*time.Millisecond),
	); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d pressing Escape failed: %v", phoneWidth, phoneHeight, err))
		return
	}
	escaped, err := read()
	if err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not read the bar after Escape: %v", err))
		return
	}
	switch {
	case escaped.MenuOpen || escaped.Expanded != "false":
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d Escape left the menu open=%v, aria-expanded=%q",
			phoneWidth, phoneHeight, escaped.MenuOpen, escaped.Expanded))
		return
	case !escaped.FocusOnSummary:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d Escape did not return focus to the control that opened the menu", phoneWidth, phoneHeight))
		return
	case escaped.BarHeight != closed.BarHeight:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar measured %.1fpx closed and %.1fpx after Escape",
			phoneWidth, phoneHeight, closed.BarHeight, escaped.BarHeight))
		return
	}

	// ---- the narrowest phone: the same row, whatever it costs ----
	if err := doSteps(ctx, 10*time.Second, chromedp.EmulateViewport(narrowWidth, narrowHeight)); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not emulate %dx%d: %v", narrowWidth, narrowHeight, err))
		return
	}
	narrow, err := read()
	if err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not read the bar at %dx%d: %v", narrowWidth, narrowHeight, err))
		return
	}
	switch {
	case narrow.DestinationsShown != 5:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar draws %d of %d destinations",
			narrowWidth, narrowHeight, narrow.DestinationsShown, narrow.Destinations))
		return
	case narrow.Rows != 1:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar took %d rows (height %.1fpx)",
			narrowWidth, narrowHeight, narrow.Rows, narrow.BarHeight))
		return
	case !narrow.SummaryShown || narrow.SummaryWidth < 44 || narrow.SummaryHeight < 44:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the session control is %.1fx%.1f",
			narrowWidth, narrowHeight, narrow.SummaryWidth, narrow.SummaryHeight))
		return
	case narrow.Overflow > 0:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar overflows the window by %dpx", narrowWidth, narrowHeight, narrow.Overflow))
		return
	case narrow.MinDestination < 44:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the shortest destination link is %.1fpx tall, under the 44px touch floor",
			narrowWidth, narrowHeight, narrow.MinDestination))
		return
	case narrow.BarHeight < 60.5 || narrow.BarHeight > 61.5:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar measured %.1fpx, want 61.0", narrowWidth, narrowHeight, narrow.BarHeight))
		return
	}

	// ---- the desktop: the inline line, unchanged ----
	if err := doSteps(ctx, 10*time.Second, chromedp.EmulateViewport(desktopWidth, desktopHeight)); err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not emulate %dx%d: %v", desktopWidth, desktopHeight, err))
		return
	}
	desktop, err := read()
	if err != nil {
		addResult(name, "FAIL", fmt.Sprintf("could not read the bar at %dx%d: %v", desktopWidth, desktopHeight, err))
		return
	}
	switch {
	case desktop.SummaryShown:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the phone's session control is still painted", desktopWidth, desktopHeight))
		return
	case !desktop.IdentityShown || !desktop.SignoutShown:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the identity and Sign out are not inline on the bar (identity=%v signout=%v)",
			desktopWidth, desktopHeight, desktop.IdentityShown, desktop.SignoutShown))
		return
	case desktop.Rows != 1 || desktop.DestinationsShown != 5:
		addResult(name, "FAIL", fmt.Sprintf("at %dx%d the bar took %d rows and drew %d of %d destinations",
			desktopWidth, desktopHeight, desktop.Rows, desktop.DestinationsShown, desktop.Destinations))
		return
	}

	addResult(name, "PASS", fmt.Sprintf(
		"at %dx%d the bar is one row %.1fpx tall: five destinations, no inline identity or Sign out, and one 44x44 control named %q whose aria-controls resolves to the menu's body (aria-expanded=%q, closed); a real tap opens it, painting the identity %q and the POST /logout form with its csrf token, still one row and no horizontal overflow; Escape closes it (aria-expanded=%q) and returns focus to the control; at %dx%d the same row holds at %.1fpx with the control still 44x44 and no overflow; at %dx%d the control is gone and the identity and Sign out are inline on one row",
		phoneWidth, phoneHeight, closed.BarHeight, closed.SummaryName, closed.Expanded,
		opened.Identity, escaped.Expanded,
		narrowWidth, narrowHeight, narrow.BarHeight,
		desktopWidth, desktopHeight))
}
