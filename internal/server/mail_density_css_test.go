package server_test

import (
	"net/http"
	"strings"
	"testing"
)

// TestAppCSSAutoDensityDeclaresNothing proves auto has no declarations of its
// own: the row anatomy and its pitch are the sheet's default, so a density block
// for auto would be a second, drifting source for the same rule.
func TestAppCSSAutoDensityDeclaresNothing(t *testing.T) {
	css := servedStylesheet(t)
	if strings.Contains(css, `[data-density="auto"]`) {
		t.Error("app.css declares an auto density block; auto is the default pitch and must not restate it")
	}
	row := cssRule(t, css, ".message-row")
	for _, want := range []string{"display: grid", "min-height: 2.75rem"} {
		if !strings.Contains(row, want) {
			t.Errorf("the default row is not the anatomy's own; missing %q:\n%s", want, row)
		}
	}
}

// TestAppCSSDensityAdjustsOnlyThePitch proves the two explicit densities retune
// the row pitch and nothing else (v1.9 ticket 02): the row is one grid at every
// width, so a density that rearranged it would be a second design. Compact is
// shorter than the default, comfortable taller, and neither touches the tracks.
func TestAppCSSDensityAdjustsOnlyThePitch(t *testing.T) {
	css := servedStylesheet(t)
	base := strings.TrimSuffix(cssValue(t, cssRule(t, css, ".message-row"), "min-height"), ";")
	if base != "2.75rem" {
		t.Fatalf("default row pitch = %q, want 2.75rem (~44px)", base)
	}

	compact := cssRule(t, css, `.message-list[data-density="compact"] .message-row`)
	if got, want := strings.TrimSuffix(cssValue(t, compact, "min-height"), ";"), "2rem"; got != want {
		t.Errorf("compact row pitch = %q, want %q", got, want)
	}
	comfortable := cssRule(t, css, `.message-list[data-density="comfortable"] .message-row`)
	if got, want := strings.TrimSuffix(cssValue(t, comfortable, "min-height"), ";"), "3.25rem"; got != want {
		t.Errorf("comfortable row pitch = %q, want %q", got, want)
	}

	for _, rule := range []string{compact, comfortable} {
		for _, banned := range []string{"grid-template", "display:", "border-", "grid-area"} {
			if strings.Contains(rule, banned) {
				t.Errorf("a density declares %q; densities retune the pitch only:\n%s", banned, rule)
			}
		}
	}
}

// TestAppCSSPhoneCollapsesTheFilterCriteria proves the phone spends one row on
// the quick filter until the user asks for the criteria: the block is a native
// disclosure whose summary is a touch-target row, so the caption, field and
// chips it holds stop costing the fold every load — ~107px, measured as 200px
// closed against 307px open at 390×844 (v1.10 ticket 04).
// Above the breakpoint the summary is not rendered at all — the desktop keeps
// the whole block on screen with no disclosure chrome and no extra click.
func TestAppCSSPhoneCollapsesTheFilterCriteria(t *testing.T) {
	css := servedStylesheet(t)

	base := cssRule(t, css, ".list-filters > summary")
	if !strings.Contains(base, "display: none") {
		t.Errorf("the disclosure summary is drawn above the breakpoint; the desktop shows the criteria open:\n%s", base)
	}

	phone := phoneRule(t, css, ".list-filters > summary")
	for _, want := range []string{
		"display: flex",
		"min-height: var(--control-height-touch)",
		"border: 1px solid var(--border-control)",
		"background: var(--surface-muted)",
		"cursor: pointer",
	} {
		if !strings.Contains(phone, want) {
			t.Errorf("the phone summary is not a control row; missing %q:\n%s", want, phone)
		}
	}
	// The stranded field and the chips are what the disclosure holds: their own
	// phone rules stay, so opening it gives back the criteria unchanged.
	if !strings.Contains(phoneRule(t, css, ".quick-filter-label"), "flex: 1 1 100%") {
		t.Error("the phone dropped the search field's full-row treatment inside the disclosure")
	}
	if !strings.Contains(phoneRule(t, css, ".quick-filter-chips"), "overflow-x: auto") {
		t.Error("the phone chip row no longer scrolls inside itself")
	}
}

// TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip proves the quota stops owning a
// third line under the folder strip: the pane becomes one row whose strip takes
// the width and whose quota is a trailing, muted segment (v1.10 ticket 04).
func TestAppCSSPhoneFoldsTheQuotaIntoTheFolderStrip(t *testing.T) {
	css := servedStylesheet(t)

	pane := phoneRule(t, css, ".folder-pane")
	for _, want := range []string{"display: flex", "align-items: center", "gap: var(--space-2)"} {
		if !strings.Contains(pane, want) {
			t.Errorf("the phone folder pane is not one row; missing %q:\n%s", want, pane)
		}
	}
	strip := phoneRule(t, css, ".folder-list")
	for _, want := range []string{"flex: 1 1 auto", "min-width: 0"} {
		if !strings.Contains(strip, want) {
			t.Errorf("the phone folder strip does not take the row's spare width; missing %q:\n%s", want, strip)
		}
	}
	quota := phoneRule(t, css, ".folder-quota")
	for _, want := range []string{"flex: 0 0 auto", "margin-top: 0", "flex-direction: row"} {
		if !strings.Contains(quota, want) {
			t.Errorf("the phone quota is still a line of its own; missing %q:\n%s", want, quota)
		}
	}

	// A quota with nothing to report gives the row back to the chips: measured
	// at 390px, the "Quota unavailable" segment took 109px of the strip's row,
	// which clipped the fourth chip and hid the fifth. The segment still keeps
	// a real usage/limit, and the notice still shows above the breakpoint.
	empty := phoneRule(t, css, ".folder-quota--unavailable")
	if !strings.Contains(empty, "display: none") {
		t.Errorf("the phone still spends the chip strip's row on an unavailable quota:\n%s", empty)
	}
}

// TestAppCSSPhoneCompressesTheChrome proves the title card stops spending the
// ladder on itself: at phone width it is one control-height row carrying the
// title, Compose and Menu, on rungs rather than the literals it shipped with.
func TestAppCSSPhoneCompressesTheChrome(t *testing.T) {
	css := servedStylesheet(t)
	toolbar := phoneRule(t, css, ".mail-toolbar")
	if !strings.Contains(toolbar, "min-height: var(--control-height-touch)") {
		t.Errorf("the phone title card is not a control-height row:\n%s", toolbar)
	}
	for _, banned := range []string{"0.4rem", "0.5rem"} {
		if strings.Contains(toolbar, banned) {
			t.Errorf("the phone title card still states the literal %q instead of a rung:\n%s", banned, toolbar)
		}
	}
}

// TestNavScriptClosesTheFilterDisclosureOnAPhone proves the one line of
// progressive enhancement exists and is keyed to the same width query the sheet
// uses: the markup renders the disclosure open so the desktop (and a phone with
// the script off) keeps the criteria, and static/nav.js closes it on a narrow
// viewport. A summary the user opened is left alone, and a filter the page
// marked active keeps it open.
func TestNavScriptClosesTheFilterDisclosureOnAPhone(t *testing.T) {
	rec := get(t, "/static/nav.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/nav.js status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"(max-width: 48rem)",
		".list-filters",
		"open = false",
		"data-filter-active",
		"htmx:after:settle",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/static/nav.js does not close the filter disclosure on a phone; missing %q", want)
		}
	}
}

// TestNavScriptFollowsTheBreakpointWhenTheWindowChanges proves the phone shape is
// a function of the width the page has now, not of the width it loaded at:
// rotating a phone crosses the 48rem breakpoint without a page load, and the
// summary is drawn only below it, so a disclosure the phone closed would be
// unreachable in landscape until a swap replaced the header or the page
// reloaded (v1.10 ticket 04 follow-up). Above the breakpoint the block is simply
// open, which cannot fight the user because there is no summary to click.
func TestNavScriptFollowsTheBreakpointWhenTheWindowChanges(t *testing.T) {
	rec := get(t, "/static/nav.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/nav.js status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"window.matchMedia(NARROW)",
		`addEventListener("change"`,
		"details.open = true",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/static/nav.js does not re-shape the disclosure when the width changes; missing %q", want)
		}
	}
}

// TestNavScriptManagesOnlyTheQuickFilter proves nav.js names the one disclosure
// a template renders. `.search-filters` is rendered by no template (and banned by
// TestMailHeaderDropsTheRetiredSearchForm), so carrying it made dead code look
// like the precedent for the ticket's mechanism; the search page's own
// disclosure is `.search-more`, which nav.js does not narrow (v1.10 ticket 04
// follow-up).
func TestNavScriptManagesOnlyTheQuickFilter(t *testing.T) {
	rec := get(t, "/static/nav.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /static/nav.js status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, banned := range []string{"search-filters", "search-more"} {
		if strings.Contains(body, banned) {
			t.Errorf("/static/nav.js manages %q, which is not a disclosure it narrows; the quick filter is the only one", banned)
		}
	}
	if !strings.Contains(body, ".list-filters") {
		t.Error("/static/nav.js no longer narrows the quick filter")
	}
}

// TestAppCSSPhoneSizesTheQuotaBarFromTheRow proves the meter stops resolving a
// percentage of a box its own width decides. The phone turns `.folder-quota`
// into a content-sized row segment (flex: 0 0 auto), so the stacked rule's
// `width: 100%` became a cyclic constraint whose outcome is engine-dependent.
// The row keeps the stack's rule for the sidebar column, gives the meter its own
// intrinsic width in the row, lets it shrink instead of overflowing, and bounds
// the segment by the pane (v1.10 ticket 04 follow-up). A quota-present layout is
// not measurable here — the reference server advertises no QUOTA, so the pane
// renders "Quota unavailable" and no meter — hence the structural pin.
func TestAppCSSPhoneSizesTheQuotaBarFromTheRow(t *testing.T) {
	css := servedStylesheet(t)

	stacked := cssValue(t, cssRule(t, css, ".quota-bar"), "width")
	if got := strings.TrimSuffix(stacked, ";"); got != "100%" {
		t.Errorf("the stacked quota meter = %q, want 100%%: it fills the sidebar column", got)
	}

	bar := phoneRule(t, css, ".folder-quota .quota-bar")
	for _, want := range []string{"width: auto", "min-width: 0", "flex: 0 1 auto"} {
		if !strings.Contains(bar, want) {
			t.Errorf("the phone quota meter is not row-sized; missing %q:\n%s", want, bar)
		}
	}
	if strings.Contains(bar, "100%") {
		t.Errorf("the phone quota meter still states a percentage of the segment its own width decides:\n%s", bar)
	}

	quota := phoneRule(t, css, ".folder-quota")
	for _, want := range []string{"flex: 0 0 auto", "max-width: 100%"} {
		if !strings.Contains(quota, want) {
			t.Errorf("the phone quota segment is not a bounded trailing row segment; missing %q:\n%s", want, quota)
		}
	}
}

// TestNavScriptCentresTheFolderStripOnlyWhenASwapReplacedIt proves the settle
// hook does not re-run the strip's centring on every settlement: a quick-filter
// refinement replaces the message list alone, and snapping a strip the user had
// scrolled would move a control they were using. The centring is keyed to the
// nodes the swap actually inserted (v1.10 ticket 04 follow-up).
func TestNavScriptCentresTheFolderStripOnlyWhenASwapReplacedIt(t *testing.T) {
	body := get(t, "/static/nav.js").Body.String()
	for _, want := range []string{"newContent", "#folder-list", "scrollIntoView"} {
		if !strings.Contains(body, want) {
			t.Errorf("/static/nav.js does not scope the strip's centring to the swap that replaced it; missing %q", want)
		}
	}
}
