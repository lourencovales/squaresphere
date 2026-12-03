package server_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
)

// mailRegion returns the mail surface's declarations: from the mail banner to
// the sheet's one width query. The phone block is checked separately, because
// below 48rem the surfaces keep the shape v1.6 shipped and only inherit tokens.
func mailRegion(t *testing.T, css string) string {
	t.Helper()
	const banner = "/* == surface: mail == */"
	start := strings.Index(css, banner)
	if start < 0 {
		t.Fatal("app.css has no /* == surface: mail == */ banner")
	}
	end := strings.Index(css[start:], "@media (max-width: 48rem) {")
	if end < 0 {
		t.Fatal("the mail region runs past the sheet's one width query")
	}
	return css[start : start+end]
}

// TestAppCSSMailSurfacesSpaceOnTheLadder proves the mail, list, message and
// search rules take their spacing from the grammar's ladder instead of a fresh
// number: every gap and every panel inset is a rung (or the pane gap, itself a
// rung). The list's row cells keep their own padding — density is their
// business — but the blocks that compose the panes do not invent one.
func TestAppCSSMailSurfacesSpaceOnTheLadder(t *testing.T) {
	css := servedStylesheet(t)

	for _, sel := range []string{
		".mail",
		".list-controls",
		".folder-pane,\n.mail-pane",
		".folder-link",
		".folder-quota",
		".search-page",
		".search-form",
		".search-more-body",
		".mail-count-row",
		".quick-filter",
		".quick-filter-chips",
		".message-view",
		".message-meta-row",
		".message-actions",
		".message-nav",
	} {
		rule := cssRule(t, css, sel)
		for line := range strings.SplitSeq(rule, "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "gap:") && !strings.HasPrefix(line, "padding:") &&
				!strings.HasPrefix(line, "margin:") && !strings.HasPrefix(line, "margin-top:") &&
				!strings.HasPrefix(line, "margin-bottom:") && !strings.HasPrefix(line, "padding-top:") &&
				!strings.HasPrefix(line, "padding-left:") {
				continue
			}
			if strings.Contains(line, "var(--space-") || strings.Contains(line, "var(--pane-gap)") ||
				strings.Contains(line, "auto") || line == "padding: 0;" || strings.Contains(line, "var(--measure") {
				continue
			}
			t.Errorf("%s states %q instead of a rung of the spacing ladder:\n%s", sel, line, rule)
		}
	}
}

// TestAppCSSHeaderHoldsTheSessionOnItsTrailingEdge proves the one bar reads as
// two groups (v2.0 ticket 08): the destinations on the leading edge, the session
// on the trailing one, instead of a run-on line with empty space after the last
// destination. The session group moved here from the mailbox toolbar, which is
// why the rule names the header's element and not the toolbar's.
//
// Above the phone breakpoint the session is the inline line it has always been,
// drawn from one disclosure whose details and body flatten (display: contents)
// and whose summary is hidden: the identity and Sign out sit on the trailing edge
// with no control between them (v2.0 ticket 08b). That shape is what the two
// rules below assert; the phone's is TestAppCSSPhoneBarCarriesOneSessionControl.
func TestAppCSSHeaderHoldsTheSessionOnItsTrailingEdge(t *testing.T) {
	css := servedStylesheet(t)

	bar := cssRule(t, css, ".app-bar")
	for _, want := range []string{"display: flex", "align-items: baseline", "gap: var(--space-2) var(--space-4)"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the app bar is not one row holding two groups; missing %q:\n%s", want, bar)
		}
	}

	session := cssRule(t, css, ".app-bar-session")
	for _, want := range []string{"display: flex", "align-items: center", "margin-left: auto"} {
		if !strings.Contains(session, want) {
			t.Errorf("the session group is not held on the bar's trailing edge; missing %q:\n%s", want, session)
		}
	}

	// The disclosure is invisible above the breakpoint: flattened, not merely
	// hidden, so the two controls it holds become the group's own children and
	// keep the inline line's gap.
	for sel, want := range map[string]string{
		".app-bar-menu":                  "display: contents",
		".app-bar-menu::details-content": "content-visibility: visible",
		".app-bar-menu > summary":        "display: none",
		".app-bar-menu-body":             "display: contents",
	} {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, want) {
			t.Errorf("%s does not flatten the disclosure above the breakpoint; missing %q:\n%s", sel, want, rule)
		}
	}

	// Nothing hides the identity any more: on a phone it is inside the menu, not
	// dropped off the bar (v2.0 ticket 08b).
	if strings.Contains(css, ".app-bar-session > .identity") {
		t.Error("the sheet still carries a rule for the identity outside the menu; the phone's identity is the menu's")
	}
}

// TestAppCSSPhoneBarCarriesOneSessionControl proves the phone's shape (v2.0
// ticket 08b): the five destinations and one compact control in one row, the bar
// on the phone inset, and the session — who you are and Sign out — folded into the
// disclosure that control opens rather than dropped off the bar.
//
// The spacing numbers are the fit, measured in chrome-headless-shell at 390x844
// and 360x640: the five labels total 259.6px, --space-1 between them is 275.6px,
// and with the bar's --space-2 column gap and the control's 44px touch box the
// content is 327.6px of a 374px track at 390 (46.4px spare) and of a 344px track
// at 360 (16.4px spare). --space-2 between the labels alone would cost 8px more and
// leave 0.4px at 360, and the control may not go below 44x44: the touch floor is
// not a fitting trick.
//
// The bar's inset and destination gap keep the layout's 48rem width; the session
// control has a breakpoint of its own at 44rem, where the inline line stops
// fitting. The last assertion here pins that the two queries stay apart: a tablet
// at 768x900 has a 752px track and room for the identity line, so folding the
// session away there spends a 360px phone's compromise on a width that never
// needed it.
func TestAppCSSPhoneBarCarriesOneSessionControl(t *testing.T) {
	css := servedStylesheet(t)
	const (
		phone = "(max-width: 48rem)"
		// The menu's own breakpoint: below it the inline identity and Sign out do
		// not fit one row, so the bar carries the disclosure instead.
		menuBreakpoint = "(max-width: 44rem)"
	)

	bar := cssRuleInMedia(t, css, phone, ".app-bar")
	if !strings.Contains(bar, "padding: var(--space-2)") {
		t.Errorf("the phone bar does not take the phone inset:\n%s", bar)
	}
	if !strings.Contains(bar, "gap: var(--space-2)") {
		t.Errorf("the phone bar's column gap is not --space-2:\n%s", bar)
	}

	modes := cssRuleInMedia(t, css, phone, ".app-bar-modes")
	if !strings.Contains(modes, "gap: var(--space-1)") {
		t.Errorf("the phone destinations keep a wider gap than the row can afford:\n%s", modes)
	}

	// The group dissolves so the disclosure itself takes the row and its trailing
	// edge; open, it takes a row of its own in flow.
	if session := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-session"); !strings.Contains(session, "display: contents") {
		t.Errorf("the phone session group is still a box, so the menu cannot take the bar's row:\n%s", session)
	}
	menu := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu")
	for _, want := range []string{"display: block", "margin-left: auto"} {
		if !strings.Contains(menu, want) {
			t.Errorf("the phone menu is not on the bar's trailing edge; missing %q:\n%s", want, menu)
		}
	}
	if open := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu[open]"); !strings.Contains(open, "flex: 1 0 100%") {
		t.Errorf("the opened menu does not take a row of its own; it would squeeze the destinations:\n%s", open)
	}

	// The control is a 44x44 touch box, and it is the touch step of the control
	// scale rather than a number of its own.
	summary := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu > summary")
	for _, want := range []string{
		"display: flex",
		"width: var(--control-height-touch)",
		"height: var(--control-height-touch)",
		"cursor: pointer",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("the phone's session control is not a 44x44 touch box; missing %q:\n%s", want, summary)
		}
	}

	// Closed means closed: the flattened desktop reveal must not leave the menu
	// painted, and opening must reveal it again.
	if body := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu::details-content"); !strings.Contains(body, "content-visibility: hidden") {
		t.Errorf("the phone menu draws its contents while closed:\n%s", body)
	}
	if open := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu[open]::details-content"); !strings.Contains(open, "content-visibility: visible") {
		t.Errorf("the opened phone menu never reveals its contents:\n%s", open)
	}
	if body := cssRuleInMedia(t, css, menuBreakpoint, ".app-bar-menu-body"); !strings.Contains(body, "flex-direction: column") {
		t.Errorf("the opened menu does not stack the identity over Sign out:\n%s", body)
	}

	// The breakpoint boundary itself: the menu is narrower than the phone bar, so
	// a 768px tablet keeps the inline line. Stated as its own query rather than
	// left on the layout constant by accident.
	if !strings.Contains(css, "@media "+menuBreakpoint+" {") {
		t.Errorf("the session menu has no %s query of its own; it is riding the layout's breakpoint", menuBreakpoint)
	}
}

// TestAppCSSSearchPageStacksTheFormOverTheResults proves the search page is one
// column: the criteria form at the top on the form measure, centred, and the
// results list beneath it. The maintainer directed this over the form-beside-
// results layout the ticket first assumed — it is a mail client's conventional
// search page, and the results run under the form instead of beside it (ticket
// 17), though they are bounded rather than full-bleed (see the results column
// below).
//
// The page states no column cap of its own; the shell releases its page measure
// for the surface (asserted in TestAppCSSShellIsCappedAndCentred). The form keeps
// --measure-form as its measure: a form is a form, centred on the workspace
// rather than stretched. Below 48rem the phone query keeps the same one column on
// a tighter inset.
func TestAppCSSSearchPageStacksTheFormOverTheResults(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".search-page")
	for _, want := range []string{
		"display: grid",
		"grid-template-columns: 1fr",
		"gap: var(--pane-gap)",
		"align-items: start",
	} {
		if !strings.Contains(page, want) {
			t.Errorf(".search-page is not one column for the form and the results; missing %q:\n%s", want, page)
		}
	}
	// The page is a workspace now, not a page column: a cap or a measure track
	// here is what gave the results 456px of every window above the phone.
	if strings.Contains(page, "max-width") || strings.Contains(page, "margin-inline") {
		t.Errorf(".search-page caps or centres itself as a page; the shell's workspace exception does that now:\n%s", page)
	}
	if strings.Contains(page, "minmax(") {
		t.Errorf(".search-page still splits the page into tracks; the results list takes the full width beneath the form:\n%s", page)
	}
	if strings.Contains(page, "42rem") || strings.Contains(page, "30rem") {
		t.Errorf(".search-page restates a measure the grammar already names:\n%s", page)
	}

	// The form is still a measured column, centred on the workspace.
	form := cssRule(t, css, ".search-form")
	for _, want := range []string{"width: 100%", "max-width: var(--measure-form)", "margin-inline: auto"} {
		if !strings.Contains(form, want) {
			t.Errorf(".search-form is not a centred column of the form measure; missing %q:\n%s", want, form)
		}
	}

	// The heading is the page's own first row on the page inset, and the bar is a
	// row rather than a panel.
	if bar := cssRule(t, css, ".search-toolbar"); strings.Contains(bar, "grid-column") {
		t.Errorf("the search bar still claims grid tracks the one-column page does not have:\n%s", bar)
	}

	phone := phoneRule(t, css, ".search-page")
	if !strings.Contains(phone, "padding: var(--space-2)") {
		t.Errorf("the phone search page is not on the tight inset:\n%s", phone)
	}
	if !strings.Contains(phoneRule(t, css, ".search-form"), "max-width: none") {
		t.Errorf("the phone form is still capped at the form measure, which is wider than the phone:\n%s", phoneRule(t, css, ".search-form"))
	}
}

// TestAppCSSSearchResultsAreABoundedColumn proves the results are a measured
// column rather than a wall across the window. The rows share the mailbox's
// anatomy, but a time, a sender and a subject spread over a 2560 display are a
// line the eye cannot return to, so the column takes the page measure the account
// pages use — two form measures and the pane gap — and is centred in what holds
// it. Scoped to the page on purpose: the same results fragment swapped into the
// mailbox's mail pane is that pane's list and keeps the pane.
//
// This pins the DECLARATION and only the declaration: the test reads the sheet's
// text, so it catches the rule being reverted or restated and cannot catch the
// results running wide while the rule stands. The rendered proof is the geometry
// baseline in tools/browser-smoke (outside CI by design): search.results-fill is
// the column's width over the window's, measured at 1440 and 2560. A layout change
// ships with ./geometry -check green, not this test alone.
func TestAppCSSSearchResultsAreABoundedColumn(t *testing.T) {
	css := servedStylesheet(t)
	results := cssRule(t, css, ".search-page .search-results")
	for _, want := range []string{
		"max-width: calc(var(--measure-form) * 2 + var(--pane-gap))",
		"margin-inline: auto",
	} {
		if !strings.Contains(results, want) {
			t.Errorf("the search results are not a centred page-measure column; missing %q:\n%s", want, results)
		}
	}
	// The shell's workspace exception is the mailbox's now: the search surface is
	// the mail pane's content (v2.0 ticket 06), so re-capping #main would centre
	// the page twice.
	if !strings.Contains(css, "#main:has(> .mail)") {
		t.Error("app.css no longer releases the shell's page measure for the mailbox")
	}
}

// TestAppCSSSearchFormTakesTheFormMeasure proves the criteria form reads at the
// grammar's form measure instead of a 42rem width of its own, and that its one
// action stays a control: stretched to the panel a submit would read as a
// banner above nothing.
func TestAppCSSSearchFormTakesTheFormMeasure(t *testing.T) {
	css := servedStylesheet(t)
	form := cssRule(t, css, ".search-form")
	if !strings.Contains(form, "max-width: var(--measure-form)") {
		t.Errorf(".search-form does not take --measure-form:\n%s", form)
	}
	if strings.Contains(css, "42rem") {
		t.Error("app.css still states the search form's retired 42rem measure")
	}

	submit := cssRule(t, css, `.search-form > button[type="submit"]`)
	if !strings.Contains(submit, "align-self: start") {
		t.Errorf("the search form's submit stretches to the panel instead of staying a control:\n%s", submit)
	}

	// A wrapped criteria field takes a width floor; the field row itself states
	// none, or the primary field opens a blank band under itself on the form's
	// column axis. The row is the shared .field primitive; the floor is a layout
	// rule of this form's grid, which is why it stays here.
	if field := cssRule(t, css, ".field"); strings.Contains(field, "flex:") {
		t.Errorf("the field row carries a flex basis, which is a height on the form's column axis:\n%s", field)
	}
	if wrapped := cssRule(t, css, ".search-more-body .field"); !strings.Contains(wrapped, "flex: 1 1 10rem") {
		t.Errorf("the wrapped criteria fields do not share their row evenly:\n%s", wrapped)
	}
}

// TestAppCSSSearchFormSpacesItsRowsOnce proves the criteria form has one spacing
// authority on the vertical axis: the field row's bottom margin. The form states
// no gap — one here adds to that margin, so the field rows fall a rung apart
// from the blocks between them — and each block that is not a field row states
// the same rung itself.
func TestAppCSSSearchFormSpacesItsRowsOnce(t *testing.T) {
	css := servedStylesheet(t)

	if form := cssRule(t, css, ".search-form"); strings.Contains(form, "gap:") {
		t.Errorf(".search-form states a gap on top of the rows' own margins:\n%s", form)
	}
	for _, sel := range []string{
		".search-form > .search-more,\n.search-form > .search-scope,\n.search-form > .search-hint",
		".search-checks",
	} {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, "margin: 0 0 var(--space-3)") {
			t.Errorf("%q does not take the field row's rung:\n%s", sel, rule)
		}
	}
	// The wrapped criteria rows inside the disclosure space the same way: their
	// own margin, and only the inline gap the wrapped row needs.
	if body := cssRule(t, css, ".search-more-body"); !strings.Contains(body, "gap: 0 var(--space-3)") {
		t.Errorf(".search-more-body rows are not spaced by the field row alone:\n%s", body)
	}
}

// TestAppCSSPagersCloseTheListAsARow proves both pagers compose one deliberate
// row — the way back, the page count in muted tabular figures, the way forward
// at the far end — instead of three inline runs of text under the last row.
func TestAppCSSPagersCloseTheListAsARow(t *testing.T) {
	css := servedStylesheet(t)
	const pagers = ".message-pager,\n.search-pager"
	rule := cssRule(t, css, pagers)
	for _, want := range []string{
		"display: flex",
		"flex-wrap: wrap",
		"align-items: baseline",
		"gap: var(--space-1) var(--space-3)",
		"margin-top: var(--space-2)",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("%s is not a ladder-spaced flex row; missing %q:\n%s", pagers, want, rule)
		}
	}

	page := cssRule(t, css, ".pager-page")
	for _, want := range []string{"color: var(--text-muted)", "font-variant-numeric: tabular-nums"} {
		if !strings.Contains(page, want) {
			t.Errorf(".pager-page missing %q:\n%s", want, page)
		}
	}
	if older := cssRule(t, css, ".pager-older"); !strings.Contains(older, "margin-left: auto") {
		t.Errorf("the way forward is not at the far end of the pager row:\n%s", older)
	}
}

// TestAppCSSMessageContentHoldsTheProseMeasure proves the message view composes
// as chrome plus one content column: the header block spans the pane with its
// date at the trailing edge, while the notices, the invitation, the attachments
// and the navigation hold the reading measure the body already reads at, and the
// message's own navigation closes that column as a ruled row.
//
// The column is centred in the pane rather than pinned to its leading edge: the
// shell no longer caps the mailbox (ticket 13), so a 2560-wide pane leaves the
// reading measure ~1000px of room, and un-centred it would all sit on one side.
func TestAppCSSMessageContentHoldsTheProseMeasure(t *testing.T) {
	css := servedStylesheet(t)
	column := cssRule(t, css, ".message-notice,\n.message-invite,\n.message-attachments,\n.message-nav")
	for _, want := range []string{"width: 100%", "max-width: var(--measure-prose)", "margin-inline: auto"} {
		if !strings.Contains(column, want) {
			t.Errorf("the message content column does not hold the centred reading measure; missing %q:\n%s", want, column)
		}
	}

	body := cssRule(t, css, ".message-body")
	// width: 100% is what makes the centring hold: these are flex items, and an
	// auto inline margin on its own makes a flex item shrink-wrap its content, so
	// each message's text would start on a different left edge.
	for _, want := range []string{"width: 100%", "max-width: var(--measure-prose)"} {
		if !strings.Contains(body, want) {
			t.Errorf("the message body does not hold the reading measure (%q missing):\n%s", want, body)
		}
	}
	if !strings.Contains(body, "margin: var(--space-2) auto") {
		t.Errorf("the message body is not centred inside its content column:\n%s", body)
	}

	if view := cssRule(t, css, ".message-view"); strings.Contains(view, "max-width") {
		t.Errorf(".message-view itself is capped, so the header chrome no longer spans the pane:\n%s", view)
	}

	nav := cssRule(t, css, ".message-nav")
	for _, want := range []string{
		"display: flex",
		"flex-wrap: wrap",
		"gap: var(--space-2) var(--space-3)",
		"padding-top: var(--space-3)",
		"border-top: 1px solid var(--border)",
	} {
		if !strings.Contains(nav, want) {
			t.Errorf(".message-nav is not a ruled footer row; missing %q:\n%s", want, nav)
		}
	}
	if back := cssRule(t, css, ".message-back"); !strings.Contains(back, "margin-left: auto") {
		t.Errorf("Back to list does not end the navigation row:\n%s", back)
	}
}

// TestAppCSSMessageLeadsWithTheBackLinkOnlyBelowTheBreakpoint proves the view's
// second return link (aerion ticket 12) is a narrow-width affordance and nothing
// else: hidden above the sheet's one width query, so the wide view keeps its
// order and paints only the foot Back link — above 48rem exactly one link is
// painted, while below the query both the leading and the foot link are exposed,
// by design. Inside the query the leading one is shown as a touch-sized link on
// the leading edge. It is a show/hide at either width, not a raise and not a
// motion.
func TestAppCSSMessageLeadsWithTheBackLinkAtEveryWidth(t *testing.T) {
	css := servedStylesheet(t)

	wide := cssRule(t, css, ".message-back-top")
	if strings.Contains(wide, "display: none") {
		t.Errorf("the leading Back link is hidden above the breakpoint, so the wide view has no return affordance above the body (v2.0 UI review, item 1):\n%s", wide)
	}
	if !strings.Contains(wide, "display: inline-flex") {
		t.Errorf("the leading Back link is not painted above the breakpoint:\n%s", wide)
	}

	narrow := phoneRule(t, css, ".message-back-top")

	// The narrow override gets the same ban as the wide rule: a link that
	// becomes sticky, layered or animated below the breakpoint is the same
	// defect the wide assertion rules out.
	for _, rule := range []struct {
		where string
		body  string
	}{{"above the breakpoint", wide}, {"inside the 48rem query", narrow}} {
		for _, banned := range []string{"position:", "z-index:", "transition", "animation"} {
			if strings.Contains(rule.body, banned) {
				t.Errorf("the leading Back link is positioned or moved by %q %s; it is a show/hide:\n%s", banned, rule.where, rule.body)
			}
		}
	}
	for _, want := range []string{
		"display: inline-flex",
		"align-self: flex-start",
		"min-height: var(--control-height-touch)",
	} {
		if !strings.Contains(narrow, want) {
			t.Errorf("the leading Back link is not a touch-sized link on the leading edge; missing %q:\n%s", want, narrow)
		}
	}
	if strings.Contains(narrow, "display: none") {
		t.Errorf("the 48rem query keeps the leading Back link hidden:\n%s", narrow)
	}
}

// TestAppCSSSearchResultsRowsKeepTheRowOrigins proves a result row is the mail
// list's grid row with one change: the time track is wide enough for the folder
// label that precedes the time. The fixed origins are what stop a long subject
// from squeezing the sender, and the subject takes the leftover width — the
// lane the folder label needs is the only difference between the two lists.
func TestAppCSSSearchResultsRowsKeepTheRowOrigins(t *testing.T) {
	css := servedStylesheet(t)

	const origins = "1rem minmax(8rem, min(14rem, 25%)) var(--glyph-slot) var(--glyph-slot) minmax(0, 1fr) "
	results := cssValue(t, cssRule(t, css, ".search-results .message-row"), "grid-template-columns")
	time, ok := strings.CutPrefix(results, origins)
	if !ok {
		t.Fatalf("the result row does not keep the row's fixed origins: %q", results)
	}
	width, ok := strings.CutSuffix(strings.TrimSuffix(time, ";"), "rem")
	if !ok {
		t.Fatalf("the result row's time track is not a rem lane: %q", time)
	}
	rem, err := strconv.ParseFloat(width, 64)
	if err != nil {
		t.Fatalf("parse the result row's time track %q: %v", time, err)
	}
	// The mail list's 3.5rem holds "3h"; a result row holds "Archive 3h".
	if rem <= 3.5 {
		t.Errorf("the result row's time track is %srem, no wider than the mail list's 3.5rem, so the folder label clips", width)
	}
}

// TestAppCSSMeasureLiteralsMatchTheirTokens is the ticket-01 debt paid forward:
// every rule that predates the tokens is held to the token it restates, so a
// surface that drifts from the token fails here instead of in a screenshot
// review. The `.help` prose column was the last rule restating a literal; it was
// deleted with the surface, so every measure this test can reach consumes the
// token directly.
func TestAppCSSMeasureLiteralsMatchTheirTokens(t *testing.T) {
	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")

	form := cssValue(t, root, "--measure-form")
	settings := cssRule(t, css, ".settings fieldset")
	if !strings.Contains(settings, "max-width: "+form) {
		t.Errorf(".settings fieldset restates a measure that is not --measure-form (%s):\n%s", form, settings)
	}

	// The surfaces this ticket owns consume the tokens directly, so no literal
	// of theirs is left to drift. The search page is not one of them since ticket
	// 17: it is a workspace with no width of its own, and the measure lives on the
	// .search-form inside it (pinned in TestAppCSSSearchPageStacksTheFormOverTheResults).
	for _, sel := range []string{
		".search-form",
		".quick-filter-text",
		".message-body",
		".message-body.message-html",
	} {
		rule := cssRule(t, css, sel)
		if !strings.Contains(rule, "var(--measure-") {
			t.Errorf("%s states a measure on its own instead of consuming the grammar:\n%s", sel, rule)
		}
	}
	if strings.Contains(mailRegion(t, css), "42rem") {
		t.Error("the mail region still states a retired measure literal")
	}
}

// TestAppCSSMailRegionSitsBesideTheMailRules pins where the mail rules live, so
// a later ticket appending to the one sheet cannot leave the mail surface's
// composition somewhere else.
func TestAppCSSMailRegionSitsBesideTheMailRules(t *testing.T) {
	css := servedStylesheet(t)
	start := strings.Index(css, "/* == surface: mail == */")
	if start < 0 {
		t.Fatal("app.css has no /* == surface: mail == */ banner")
	}
	for _, sel := range []string{".list-controls", ".mail-body", ".quick-filter", ".search-page"} {
		if i := strings.Index(css, "\n"+sel+" {\n"); i < start {
			t.Errorf("%s is declared before the mail banner", sel)
		}
	}
	// The banner sits with the surfaces, not at the end of the sheet beside the
	// reset and palette rules.
	if start > len(css)/2 {
		t.Errorf("the mail banner sits past the middle of the sheet (%d of %d)", start, len(css))
	}
}

// TestAppCSSFlattensTheTogglesIntoTheRowAndRestoresThemAtPhoneWidth proves the
// two shapes the filter's toggles take (v2.0 ticket 08d), both of them on the
// disclosure itself rather than on a second row.
//
// Above the breakpoint the details flattens (display: contents, the shape
// .app-bar-menu takes above its own breakpoint) so the chips are an item of the
// list's control row, and Chrome's ::details-content box is flattened and
// revealed too — a flattened details still hides that box while it is closed.
//
// Below 48rem the summary is the toggles' one control and the chips take a line
// of their own when it is opened, which is what keeps them off the field.
//
// Nothing here hides the filter when the pane is not the list: the row lives
// inside #mail-pane now, so a message, a compose form or a confirmation replaces
// it. The rule that used to do that from CSS — the `:has()` selector — is gone,
// and this test asserts its absence rather than its shape.
func TestAppCSSFlattensTheTogglesIntoTheRowAndRestoresThemAtPhoneWidth(t *testing.T) {
	css := servedStylesheet(t)

	if !strings.Contains(cssRule(t, css, ".list-filters"), "display: contents") {
		t.Errorf("the wide shape does not flatten the toggles into the list's control row:\n%s", cssRule(t, css, ".list-filters"))
	}
	box := cssRule(t, css, ".list-filters::details-content")
	for _, want := range []string{"content-visibility: visible", "display: contents"} {
		if !strings.Contains(box, want) {
			t.Errorf("the flattened disclosure still hides its contents; missing %q:\n%s", want, box)
		}
	}
	for _, decl := range cssDeclarations(css) {
		if !strings.Contains(decl.selector, ":has(#message-list)") {
			continue
		}
		t.Errorf("%s hides the filter by the list's presence (%s: %s); the row lives inside the pane, so nothing can outlive the list",
			decl.selector, decl.property, decl.value)
	}

	// The phone restores a real disclosure: closed hides the chips, and an opened
	// one takes a line of the row instead of squeezing the field.
	if phone := phoneRule(t, css, ".list-filters"); !strings.Contains(phone, "display: block") {
		t.Errorf("the phone keeps the flattened disclosure, so it has no row to open:\n%s", phone)
	}
	if closed := phoneRule(t, css, ".list-filters::details-content"); !strings.Contains(closed, "content-visibility: hidden") {
		t.Errorf("the phone's closed toggles still paint their chips:\n%s", closed)
	}
	// Opened, the disclosure spans the row's columns on a line under the field:
	// the chips would otherwise squeeze the field and the two glyph buttons.
	open := gridAreaOf(t, css, ".list-filters[open]")
	if open[0] <= gridRowOf(t, css, ".list-filters") {
		t.Errorf("the opened toggles stay on the summary's own row at line %d; the chips would squeeze the field and the two actions:\n%s", open[0], phoneRule(t, css, ".list-filters[open]"))
	}
}

// TestAppCSSListRowSpeaksOneControlLanguage proves the row's two actions are the
// same shape (v2.0): Compose is the primary the button rule already paints, and
// Search is an anchor on the shared control scale, so the row reads as two buttons
// instead of a button and a bare link. The anchor is not turned into a button: it
// navigates.
//
// The assertions are about where the box comes from, not about a rule of the
// surface's own: Search used to carry a `.mail-search-link` block that repeated the
// scale, which is the repair this primitive replaced.
func TestAppCSSListRowSpeaksOneControlLanguage(t *testing.T) {
	css := servedStylesheet(t)

	onScale := slices.ContainsFunc(selectorBranches(controlScaleSelector(t, css)), func(branch string) bool {
		return strings.HasPrefix(branch, "a:") && strings.Contains(branch, ".mail-search-link")
	})
	if !onScale {
		t.Errorf("the Search link is not on the shared control scale, so it resolves to its text height beside Compose")
	}

	paint := ruleBody(t, css, "button, .mail-search-link")
	for _, want := range []string{
		"background: var(--surface-muted)",
		"border: 1px solid var(--border-control)",
		"border-radius: var(--radius)",
	} {
		if !strings.Contains(paint, want) {
			t.Errorf("the Search link does not paint as the row's secondary control; missing %q:\n%s", want, paint)
		}
	}

	// The pointer answer is the sheet's one boxed-control hover, so the link does
	// not state a hover of its own either.
	hover := ruleBody(t, css, "button:hover, .btn-secondary:hover, .btn-danger:hover, .mail-search-link:hover, .message-reply-all:hover, .message-forward:hover, .message-dark-toggle:hover")
	if !strings.Contains(hover, "border-color: var(--accent)") {
		t.Errorf("the boxed link does not answer the pointer like every other boxed control:\n%s", hover)
	}
}

// TestAppCSSPhoneTurnsTheMailActionsIntoGlyphButtons proves the phone's half of
// the row (v2.0 ticket 08d): Compose and Search are 44x44 boxes holding a 1rem
// masked glyph, and the words they carry above the breakpoint fold into the
// controls' accessible names instead of costing the row's width.
//
// The glyph is a mask painted with currentColor, the technique the app bar's
// session glyph uses, so it needs no colour of its own and reads in both schemes.
// The box is the control scale's touch step, not a number this rule invents.
func TestAppCSSPhoneTurnsTheMailActionsIntoGlyphButtons(t *testing.T) {
	css := servedStylesheet(t)
	const menuBreakpoint = "(max-width: 44rem)"

	boxes := cssRuleInMedia(t, css, menuBreakpoint, ".mail-compose,\n  .mail-search-link")
	for _, want := range []string{
		"width: var(--control-height-touch)",
		"height: var(--control-height-touch)",
		"justify-content: center",
		"padding: 0",
	} {
		if !strings.Contains(boxes, want) {
			t.Errorf("the phone's mail actions are not 44x44 glyph buttons; missing %q:\n%s", want, boxes)
		}
	}
	if labels := cssRuleInMedia(t, css, menuBreakpoint, ".mail-action-label"); !strings.Contains(labels, "display: none") {
		t.Errorf("the phone still draws the actions' words, so the row pays for both shapes:\n%s", labels)
	}
	glyph := cssRuleInMedia(t, css, menuBreakpoint, ".mail-action-glyph")
	for _, want := range []string{
		"display: block",
		"background-color: currentColor",
		"mask: var(--glyph)",
	} {
		if !strings.Contains(glyph, want) {
			t.Errorf("the phone's action glyph is not a currentColor mask; missing %q:\n%s", want, glyph)
		}
	}
	for _, action := range []struct{ rule, icon string }{
		{".mail-compose .mail-action-glyph", "icon-compose.svg"},
		{".mail-search-link .mail-action-glyph", "icon-search.svg"},
	} {
		if rule := cssRuleInMedia(t, css, menuBreakpoint, action.rule); !strings.Contains(rule, action.icon) {
			t.Errorf("%s does not point at %s:\n%s", action.rule, action.icon, rule)
		}
	}
}

// TestAppCSSPhoneSpendsOneRowOnTheField proves the phone's row is two rows: the
// field takes one to itself, so a phone refines the list it is reading without a
// tap (v2.0 design triage, Phone mailbox) and the field is the width of the pane
// rather than the width three controls left it. The caption is visually hidden
// rather than drawn at any width, so the field's own box is the whole of what it
// costs the row.
func TestAppCSSPhoneSpendsOneRowOnTheField(t *testing.T) {
	css := servedStylesheet(t)

	// Zero minimum width and no floor of its own: the field is placed on the
	// row's second line and takes the columns the glyph buttons above it start,
	// up to the summary's column.
	field := phoneRule(t, css, ".quick-filter-text")
	for _, want := range []string{"min-width: 0"} {
		if !strings.Contains(field, want) {
			t.Errorf("the phone's field states no zero minimum width, so it can overflow its row; missing %q:\n%s", want, field)
		}
	}
	area := gridAreaOf(t, css, ".quick-filter-text")
	if area[0] == gridRowOf(t, css, ".mail-compose") {
		t.Errorf("the field is on row %d with Compose; it takes a row of its own under the two glyph buttons:\n%s", area[0], field)
	}
	row := phoneRule(t, css, ".list-controls")
	for _, want := range []string{"gap: var(--space-1)", "min-height: var(--control-height-touch)"} {
		if !strings.Contains(row, want) {
			t.Errorf("the phone's control row is not one control-height row; missing %q:\n%s", want, row)
		}
	}
}

// cssOptional returns the value a rule states for prop with its terminating
// semicolon dropped, or "" when the rule says nothing about it — for the
// assertions that a rule must state *none*.
func cssOptional(rule, prop string) string {
	i := strings.Index(rule, prop+": ")
	if i < 0 {
		return ""
	}
	value := rule[i+len(prop)+2:]
	if end := strings.Index(value, "\n"); end >= 0 {
		value = value[:end]
	}
	return strings.TrimSuffix(strings.TrimSpace(value), ";")
}

// TestAppCSSSearchHeadingSharesTheFormAxis proves the search page's heading and
// its criteria form agree on one axis. Before this the heading sat at the pane's
// leading inset while the form was a centred column, so the page read as two
// alignments stacked (design triage 2026-12-02 §3.2; decision 4 rules the heading
// becomes centred with the form panel while the results keep the pane's width).
//
// The assertion is the relationship, not a declaration restated: the form's axis
// is a column at the grammar's form measure centred in its row, the toolbar is a
// plain row of that same column with no measure or centring of its own, and the
// heading is centred inside it — so the heading's centre is the form's centre, and
// no rule can move it onto a second axis without this failing. It is a
// sheet-text test because nothing in `go test` lays out CSS; the rendered proof of
// the shared axis is the geometry baseline in tools/browser-smoke, which is
// outside CI by design.
func TestAppCSSSearchHeadingSharesTheFormAxis(t *testing.T) {
	css := servedStylesheet(t)

	// The form's axis, read from the sheet rather than restated: a column capped
	// at the form measure and centred. This ticket leaves the form as it is.
	form := cssRule(t, css, ".search-form")
	if got := cssOptional(form, "max-width"); got != "var(--measure-form)" {
		t.Errorf(".search-form is no longer capped at the form measure (max-width: %s), so the heading has no axis to share:\n%s", got, form)
	}
	if got := cssOptional(form, "margin-inline"); got != "auto" {
		t.Errorf(".search-form is no longer centred (margin-inline: %s):\n%s", got, form)
	}

	// The toolbar is a row of the page's one column: a measure or a centring of its
	// own would put the heading on a second axis beside the form's.
	bar := cssRule(t, css, ".search-toolbar")
	for _, prop := range []string{"max-width", "margin-inline", "margin-left", "margin-right", "justify-self"} {
		if got := cssOptional(bar, prop); got != "" {
			t.Errorf(".search-toolbar states %s: %s, so its heading sits on an axis of its own:\n%s", prop, got, bar)
		}
	}

	heading := cssRule(t, css, ".search-toolbar h1")
	if got := cssOptional(heading, "margin-inline"); got != "auto" {
		t.Errorf("the heading is a flex item of the row, so it shrink-wraps at the row's leading edge and text-align cannot move it onto the form's axis (margin-inline: %q):\n%s", got, heading)
	}
	if got := cssOptional(heading, "text-align"); got != "center" {
		t.Errorf("the search heading is not centred on the form's axis (text-align: %q):\n%s", got, heading)
	}
}
