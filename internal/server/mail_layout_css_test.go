package server_test

import (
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
		".mail-toolbar",
		".mail-toolbar-actions",
		".mail-menu nav",
		".folder-pane,\n.mail-pane",
		".folder-link",
		".folder-quota",
		".search-page",
		".search-form",
		".search-more-body",
		".mail-count-row",
		".quick-filter",
		".quick-filter-chips",
		".list-header",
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

// TestAppCSSMailBarPutsTheSessionControlsAtItsEnd proves the app bar reads as
// two groups: where you are and what you can do on the leading edge, the
// session on the trailing one, instead of a run-on line with empty space after
// it.
func TestAppCSSMailBarPutsTheSessionControlsAtItsEnd(t *testing.T) {
	css := servedStylesheet(t)
	rule := cssRule(t, css, ".mail-toolbar > .identity")
	if !strings.Contains(rule, "margin-left: auto") {
		t.Errorf("the session controls are not pushed to the trailing edge of the bar:\n%s", rule)
	}

	// The phone query hides both, so the placement never reaches the narrow
	// shell and cannot widen it.
	phone := phoneRule(t, css, ".mail-toolbar-actions a,\n  .mail-toolbar > .identity,\n  .mail-toolbar > .signout")
	if !strings.Contains(phone, "display: none") {
		t.Errorf("the phone bar keeps the session controls outside the menu:\n%s", phone)
	}
}

// TestAppCSSSearchPageComposesFormBesideResults proves the search page is built
// from the grammar's pane proportions rather than stacked blocks: a column of
// the form measure beside the result pane's flexible column, spaced by the pane
// gap, with the page bar spanning both. Below 48rem one column remains, which
// is the shape the phone shipped with.
func TestAppCSSSearchPageComposesFormBesideResults(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".search-page")
	for _, want := range []string{
		"display: grid",
		"grid-template-columns: minmax(0, var(--measure-form)) minmax(var(--pane-list-min), 1fr)",
		"gap: var(--pane-gap)",
		"align-items: start",
	} {
		if !strings.Contains(page, want) {
			t.Errorf(".search-page does not compose the form measure beside the result pane; missing %q:\n%s", want, page)
		}
	}
	// The form track shrinks below the measure instead of the page overflowing:
	// the result column keeps its 24rem floor, so a fixed form track would put a
	// floor of its own on the whole grid just above the 48rem stacking point.
	if !strings.Contains(page, "minmax(0, var(--measure-form))") {
		t.Errorf("the search form's column cannot shrink below its measure, so the grid overflows the page:\n%s", page)
	}
	if !strings.Contains(page, "minmax(var(--pane-list-min), 1fr)") {
		t.Errorf("the result column lost its 24rem floor:\n%s", page)
	}
	if strings.Contains(page, "42rem") || strings.Contains(page, "30rem") {
		t.Errorf(".search-page restates a measure the grammar already names:\n%s", page)
	}

	if bar := cssRule(t, css, ".search-toolbar"); !strings.Contains(bar, "grid-column: 1 / -1") {
		t.Errorf("the search page's bar does not span both columns:\n%s", bar)
	}

	phone := phoneRule(t, css, ".search-page")
	for _, want := range []string{"grid-template-columns: 1fr", "padding: var(--space-2)"} {
		if !strings.Contains(phone, want) {
			t.Errorf("the phone search page is not one inset column; missing %q:\n%s", want, phone)
		}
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

	// A wrapped criteria field takes a width floor; the form's own column axis
	// must not, or the primary field opens a blank band under itself.
	if fields := cssRule(t, css, ".search-field"); strings.Contains(fields, "flex:") {
		t.Errorf("the primary criteria field carries a flex basis on the form's column axis:\n%s", fields)
	}
	if wrapped := cssRule(t, css, ".search-more-body .search-field"); !strings.Contains(wrapped, "flex: 1 1 10rem") {
		t.Errorf("the wrapped criteria fields do not share their row evenly:\n%s", wrapped)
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
func TestAppCSSMessageContentHoldsTheProseMeasure(t *testing.T) {
	css := servedStylesheet(t)
	column := cssRule(t, css, ".message-notice,\n.message-invite,\n.message-attachments,\n.message-nav")
	if !strings.Contains(column, "max-width: var(--measure-prose)") {
		t.Errorf("the message content column does not hold the reading measure:\n%s", column)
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

// TestAppCSSSearchResultsRowsComposeOnAFixedGrid proves the result table does
// not size itself from its widest subject: a fixed layout gives the sender and
// the date fixed lanes, both keeping one line and ellipsising, and lets the
// subject take the rest. Left automatic in the narrower result column, one long
// subject squeezed the sender to a two-word strip. The mail list's table keeps
// the automatic layout it shipped with.
func TestAppCSSSearchResultsRowsComposeOnAFixedGrid(t *testing.T) {
	css := servedStylesheet(t)
	table := cssRule(t, css, ".search-table")
	if !strings.Contains(table, "table-layout: fixed") {
		t.Errorf("the result table is laid out from its widest subject:\n%s", table)
	}

	lanes := cssRule(t, css, ".search-table .message-from,\n.search-table .message-date")
	for _, want := range []string{"white-space: nowrap", "overflow: hidden", "text-overflow: ellipsis"} {
		if !strings.Contains(lanes, want) {
			t.Errorf("the result table's metadata lanes are not held to one line; missing %q:\n%s", want, lanes)
		}
	}
	if from := cssRule(t, css, ".search-table th:nth-child(1)"); !strings.Contains(from, "width: 10rem") {
		t.Errorf("the sender lane is not fixed:\n%s", from)
	}
	// The date lane carries the folder name as well as the timestamp, so it is
	// widest of the two metadata lanes and wide enough not to clip its own text.
	date := cssRule(t, css, ".search-table th:nth-child(3)")
	dateWidth := strings.TrimSuffix(cssValue(t, date, "width"), ";")
	if !strings.HasSuffix(dateWidth, "rem") {
		t.Errorf("the date lane is not a fixed rem lane: %q", dateWidth)
	}
	if from := cssRule(t, css, ".search-table th:nth-child(1)"); strings.TrimSuffix(cssValue(t, from, "width"), ";") == dateWidth {
		t.Errorf("both metadata lanes are the same width (%s), so one of them clips its text", dateWidth)
	}

	if base := cssRule(t, css, ".message-table"); strings.Contains(base, "table-layout") {
		t.Errorf("the mail list's table changed layout; only the result table is fixed:\n%s", base)
	}
	if subject := cssRule(t, css, ".message-table .message-subject"); !strings.Contains(subject, "overflow-wrap: anywhere") {
		t.Errorf("the subject column does not absorb a long subject:\n%s", subject)
	}
}

// TestAppCSSMeasureLiteralsMatchTheirTokens is the ticket-01 debt paid forward:
// the two rules that predate the tokens still state a literal (their own tests
// pin the value), so each literal is held equal to the token it restates. A
// surface that drifts from the token fails here instead of in a screenshot
// review, and every surface this ticket owns consumes the token directly.
func TestAppCSSMeasureLiteralsMatchTheirTokens(t *testing.T) {
	css := servedStylesheet(t)
	root := cssRule(t, css, ":root")

	prose := cssValue(t, root, "--measure-prose")
	// .help still states the literal; the message view consumes the token
	// directly, so it is checked with the surfaces below.
	if rule := cssRule(t, css, ".help"); !strings.Contains(rule, "max-width: "+prose) {
		t.Errorf(".help restates a measure that is not --measure-prose (%s):\n%s", prose, rule)
	}

	form := cssValue(t, root, "--measure-form")
	settings := cssRule(t, css, ".settings fieldset")
	if !strings.Contains(settings, "max-width: "+form) {
		t.Errorf(".settings fieldset restates a measure that is not --measure-form (%s):\n%s", form, settings)
	}

	// The surfaces this ticket owns consume the tokens directly, so no literal
	// of theirs is left to drift.
	for _, sel := range []string{
		".search-form",
		".search-page",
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
	for _, sel := range []string{".mail-toolbar", ".mail-body", ".quick-filter", ".search-page"} {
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
