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

// TestAppCSSPhoneCollapsesTheFilterCriteria proves the phone spends one segment of
// the row on the filter's toggles until the user asks for them: they are a native
// disclosure whose summary is a touch-target control, so the chips stop costing
// the fold every load — ~87px, measured as 200px closed against 307px open at
// 390×844 before the field moved onto the row (v1.10 ticket 04; v2.0 ticket 08d
// took the field out of the disclosure and left only the toggles in it).
// Above the breakpoint the summary is not rendered at all — the desktop keeps
// the chips on screen with no disclosure chrome and no extra click.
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
	// The chips are what the disclosure holds: their own phone rule stays, so
	// opening it gives back the criteria unchanged.
	if !strings.Contains(phoneRule(t, css, ".quick-filter-chips"), "overflow-x: auto") {
		t.Error("the phone chip row no longer scrolls inside itself")
	}
}

// TestAppCSSPhoneCompressesTheChrome proves the list's control row stops
// spending the ladder on itself: at phone width it is one control-height row
// carrying Compose, Search, the filter's field and the toggles' summary, on rungs
// rather than the literals it shipped with.
func TestAppCSSPhoneCompressesTheChrome(t *testing.T) {
	css := servedStylesheet(t)
	row := phoneRule(t, css, ".list-controls")
	if !strings.Contains(row, "min-height: var(--control-height-touch)") {
		t.Errorf("the phone's control row is not a control-height row:\n%s", row)
	}
	for _, banned := range []string{"0.4rem", "0.5rem"} {
		if strings.Contains(row, banned) {
			t.Errorf("the phone's control row still states the literal %q instead of a rung:\n%s", banned, row)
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
