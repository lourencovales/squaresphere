package server_test

import (
	"strings"
	"testing"
)

// calendarCSSSection returns the served stylesheet's calendar section: from its
// surface banner up to the next banner, the way composeCSSSection bounds the
// compose section, so an assertion cannot pass on a rule from a neighbour.
func calendarCSSSection(t *testing.T, css string) string {
	t.Helper()
	banner := strings.Index(css, "/* == surface: calendar == */")
	if banner < 0 {
		t.Fatalf("app.css has no /* == surface: calendar == */ banner")
	}
	section := css[banner:]
	if next := strings.Index(section[1:], "/* == "); next >= 0 {
		section = section[:next+1]
	}
	return section
}

// TestAppCSSCalendarFieldsTakeTheFormMeasure proves the event form is a form
// surface: it stops at --measure-form instead of running its rows across a wide
// pane, and its rows are the shared .field primitive rather than a label column
// of their own, so every label sits above its control the way it does on every
// other form.
//
// The cap is half of the rule, as it is for .search-form and .page: the calendar
// section is a column flex container, so a form carrying the measure and no auto
// margin sat against the leading edge of a full-width surface with the window's
// remainder empty beside it. It is centred in what holds it, on the width the
// margin needs to centre — an auto inline margin on a flex item suppresses the
// stretch, so without the explicit width the form would settle to its content.
func TestAppCSSCalendarFieldsTakeTheFormMeasure(t *testing.T) {
	css := servedStylesheet(t)
	form := cssRule(t, css, ".calendar-form")
	for _, want := range []string{
		"max-width: var(--measure-form)",
		"margin-inline: auto",
		"width: 100%",
	} {
		if !strings.Contains(form, want) {
			t.Errorf(".calendar-form does not state %q; the form must be centred at the form measure:\n%s", want, form)
		}
	}

	// The form's rows are the primitive, so the surface states no row of its own
	// and no label column: nothing here can drift from the compose or settings
	// rows the way a second field implementation would.
	section := calendarCSSSection(t, css)
	if sectionStatesLength(section, "7rem") {
		t.Errorf("the calendar section still states a label column width:\n%s", section)
	}
	for _, sel := range []string{".calendar-field", ".calendar-field-wide"} {
		if strings.Contains(section, sel) {
			t.Errorf("the calendar section still carries %s; its rows are .field rows", sel)
		}
	}
}

// TestAppCSSCalendarAgendaKeepsTheProseMeasure proves the reading surfaces of
// the calendar — a day's heading and its event rows — keep --measure-prose, and
// that the day view's single hour column does too: one day left at the pane's
// width reads as an empty field rather than a day. The week grid keeps the
// width, because seven columns is what the width is for.
//
// The cap is half of the rule: the calendar section is a column flex container,
// so a cap with no margin left 681px of content against the leading inset and the
// window's remainder empty beside it. Each of the three is centred in what holds
// it, and the width is what the auto margins centre — a flex item with neither
// settles to its content instead of to the measure.
func TestAppCSSCalendarAgendaKeepsTheProseMeasure(t *testing.T) {
	css := servedStylesheet(t)
	for _, sel := range []string{".calendar-events", ".calendar-day"} {
		if rule := cssRule(t, css, sel); !strings.Contains(rule, "max-width: var(--measure-prose)") {
			t.Errorf("%s runs the full pane width instead of the prose measure:\n%s", sel, rule)
		}
	}
	day := cssRule(t, css, `.calendar-hourgrid[data-single-day="1"]`)
	if !strings.Contains(day, "max-width: var(--measure-prose)") {
		t.Errorf("the day view's hour grid is uncapped:\n%s", day)
	}
	if !strings.Contains(day, "margin-inline: auto") {
		t.Errorf("the day view's hour grid is pinned to the leading edge of the section instead of centred in it:\n%s", day)
	}
	if week := cssRule(t, css, ".calendar-hourgrid"); strings.Contains(week, "max-width") {
		t.Errorf("the week hour grid is capped, so seven columns lose their width:\n%s", week)
	}

	// The agenda's heading and list are the section's own children, so they are
	// the flex items the auto margins centre, and the width is what makes the
	// centring the measure rather than the longest event title.
	agenda := cssRule(t, css, ".calendar > .calendar-day,\n.calendar > .calendar-events")
	for _, want := range []string{"width: 100%", "margin-inline: auto"} {
		if !strings.Contains(agenda, want) {
			t.Errorf("the agenda's heading and rows are not a centred column; missing %q:\n%s", want, agenda)
		}
	}
}

// TestAppCSSCalendarHourRowsKeepTheirPitch proves the hour column's floor is a
// pitch and not a magic height: a timed event is drawn as a share of the day
// column, so the least an hour may be worth is the grammar's --hour-row-min, and
// the day's 24 hours are what the column may not compress under. At 1440x900 the
// 24rem floor this replaced gave 22px an hour — a stack of hairlines an event could
// not carry a title in — and the floor now scrolls the page instead.
//
// This pins the DECLARATION and only the declaration: a stylesheet test reads the
// sheet's text, so it catches a plain revert to 24rem and cannot catch the defect
// it fixes — rows compressed while the rule stood — because whatever compresses
// them next leaves this CSS intact. The rendered proof lives in the geometry
// baseline in tools/browser-smoke (outside CI by design): calendar.hour-row-height
// is the day's 24-hour row ÷ 24, the pitch this rule states, and
// calendar.day-grid-left and calendar.agenda-left are the centring its sibling
// asserts. A layout change ships with ./geometry -check green, not this test alone.
func TestAppCSSCalendarHourRowsKeepTheirPitch(t *testing.T) {
	css := servedStylesheet(t)
	if got := rootTokens(t, css)["--hour-row-min"]; got != "2.5rem" {
		t.Errorf(":root --hour-row-min = %q, want 2.5rem: the pitch one hour of the day is worth", got)
	}
	row := cssRule(t, css, ".calendar-hourgrid .hourgrid-hours td")
	if want := "height: calc(24 * var(--hour-row-min))"; !strings.Contains(row, want) {
		t.Errorf("the hour row's height is not the day's 24 hours at the grammar's pitch; missing %q:\n%s", want, row)
	}
}

// TestAppCSSCalendarCellEventsAreSeparated proves a busy month cell reads as a
// stack of rows instead of one wall of blue, and that the height one busy day can
// take is bounded by one rule rather than two. Consecutive events take the
// sheet's row rule — the 1px --border edge v1.9's phone rows already use — so two
// events read as two rows; the rows past the first are display: none, which is the
// whole of the bound, so eighteen events cannot stretch the week row while six
// sibling columns stay empty. The count the cell does not show is its "+M more"
// control, which the template renders from the day's event count.
func TestAppCSSCalendarCellEventsAreSeparated(t *testing.T) {
	css := servedStylesheet(t)

	sep := cssRule(t, css, ".calendar-cell .calendar-event + .calendar-event")
	if want := "border-top: 1px solid var(--border)"; !strings.Contains(sep, want) {
		t.Errorf("consecutive events in a day cell are not separated; missing %q:\n%s", want, sep)
	}

	// One bound on one quantity. The nth-child rule below leaves a single visible
	// row, so a max-height and its clip on the list would never bind; a second
	// bound is the pair a later retune gets wrong — someone raises the cap alone
	// and the cell silently cuts a mid-glyph line the row hiding had prevented.
	list := cssRule(t, css, ".calendar-cell .calendar-events")
	if strings.Contains(list, "max-height:") || strings.Contains(list, "overflow:") {
		t.Errorf("the month cell's event list carries a second, inert bound:\n%s", list)
	}

	// The cell keeps the wide grid's pitch: the cap is the list's, so the fix is
	// not a second cell height the grid would then have to clip.
	if cell := cssRule(t, css, ".calendar-cell"); !strings.Contains(cell, "height: 5rem") {
		t.Errorf("the wide month cell lost its pitch, so the list's cap has nothing to fit:\n%s", cell)
	}
}

// TestAppCSSCalendarCellShowsOneRowAndCountsTheRest proves the wide cell shows a
// bounded number of event rows and states how many it hides. The rows past the
// first are display: none (the limit monthCellEvents names), so the cell's 5rem
// pitch holds and the row stays half-empty instead of one day setting the week's
// height; the "+M more" anchor is the cell's own line under the list, in the
// list's type size, so it reads as part of the cell and its count is the link's
// own text — the accessible name — rather than an icon or a title attribute.
func TestAppCSSCalendarCellShowsOneRowAndCountsTheRest(t *testing.T) {
	css := servedStylesheet(t)

	hidden := cssRule(t, css, ".calendar-cell .calendar-event:nth-child(n+2)")
	if !strings.Contains(hidden, "display: none") {
		t.Errorf("the wide cell renders every event row, so its cap clips them silently:\n%s", hidden)
	}

	more := cssRule(t, css, ".calendar-cell .cell-more")
	for _, want := range []string{"font-size: 0.8rem", "white-space: nowrap"} {
		if !strings.Contains(more, want) {
			t.Errorf("the cell's count is not a line of the cell's own; missing %q:\n%s", want, more)
		}
	}
	// No colour of its own: the count is a link, so it takes the sheet's one
	// anchor treatment (the accent ink and the hover thickness step).
	for _, banned := range []string{"color:", "text-decoration", "background"} {
		if strings.Contains(more, banned) {
			t.Errorf("the cell's count restates the link treatment with %q:\n%s", banned, more)
		}
	}
}

// TestAppCSSCalendarGridEventAnswersThePointer proves the hour grid's event block
// answers the pointer. The block is an anchor wrapping its whole box, so the
// `a:hover` underline step would land on text that has its underline off; it
// takes the calendar's one pointer idiom, the inset accent ring its per-day
// create link already draws, rather than a second one.
func TestAppCSSCalendarGridEventAnswersThePointer(t *testing.T) {
	css := servedStylesheet(t)
	hover := cssRule(t, css, ".calendar-cell .cell-date:hover,\n.hourgrid-day .cell-date:hover,\n.grid-event:hover")
	for _, want := range []string{
		"outline: 2px solid var(--accent)",
		"outline-offset: -2px",
	} {
		if !strings.Contains(hover, want) {
			t.Errorf("the grid event block's hover missing %q:\n%s", want, hover)
		}
	}
}

// TestAppCSSCalendarIsInsetWithoutDoublePadding proves the calendar owes the
// page an inset where it is the page's only surface and none where an htmx swap
// has already put it inside the padded mail pane, and that the delete
// confirmation — a dialog panel with its own padding — is not caught by either
// rule.
func TestAppCSSCalendarIsInsetWithoutDoublePadding(t *testing.T) {
	css := servedStylesheet(t)
	page := cssRule(t, css, ".calendar:not(.confirm-delete)")
	if !strings.Contains(page, "padding: var(--space-3)") {
		t.Errorf("the calendar page states no inset:\n%s", page)
	}
	pane := cssRule(t, css, ".mail-pane > .calendar:not(.confirm-delete)")
	if !strings.Contains(pane, "padding: 0") {
		t.Errorf("the in-pane calendar pads a panel that is already padded:\n%s", pane)
	}
	if strings.Contains(page, "confirm-delete:not") || strings.Contains(pane, "confirm-delete:not") {
		t.Error("the page-inset selectors no longer exclude the delete confirmation panel")
	}

	// The confirmation is a panel with its own padding, so it takes the page
	// inset as a margin and gives it back inside the pane.
	confirm := cssRule(t, css, ".calendar.confirm-delete")
	if !strings.Contains(confirm, "margin: var(--space-3)") {
		t.Errorf("the delete confirmation is not inset as a page-level panel:\n%s", confirm)
	}
	inPane := cssRule(t, css, ".mail-pane > .calendar.confirm-delete")
	if !strings.Contains(inPane, "margin: 0") {
		t.Errorf("the in-pane delete confirmation moves out of its v1.6 placement:\n%s", inPane)
	}

	// As the page's only surface it is the page column and states its placement,
	// and it states no cap of its own (ticket 13): the shell already yields to a
	// workspace, so a second page cap here was the surface that wasted the most —
	// 972px of a 2560 window, 38%. A month grid's seven day columns are the one
	// thing in the app that wants the width.
	column := cssRule(t, css, "#main > .calendar:not(.confirm-delete)")
	if strings.Contains(column, "max-width") {
		t.Errorf("the calendar page is capped a second time on top of the shell:\n%s", column)
	}
	if !strings.Contains(column, "margin-inline: auto") {
		t.Errorf("the calendar page does not centre itself as the page column:\n%s", column)
	}

	// On a phone every page takes the one small inset, so the calendar's heading
	// edges agree with the account pages' there too.
	phone := phoneRule(t, css, "#main > .calendar:not(.confirm-delete)")
	if !strings.Contains(phone, "padding: var(--space-2)") {
		t.Errorf("the phone calendar page does not take the phone's one inset:\n%s", phone)
	}

	// The heading is the surface's only larger-than-body text, at the one step
	// the typography scale has for it — the shared title token, so the calendar
	// reads at the size settings, contacts, filters, search and compose do.
	heading := cssRule(t, css, ".calendar h1")
	if !strings.Contains(heading, "font-size: var(--text-title)") {
		t.Errorf(".calendar h1 is not the surface heading step:\n%s", heading)
	}
}

// TestAppCSSCalendarFillsThePageHeight proves a workspace takes the window on both
// axes (ticket 15). The shell is already a viewport-height column and #main takes
// the slack above the footer, but the calendar page was a content-height block, so
// at 2560x1440 the month grid ended 659px above the footer and the week view's
// 24rem day column ended 719px above it. The chain is stated rule by rule here: the
// shell becomes a column when it holds the calendar page, the surface is its flex
// item and a column itself, and the month grid and the hour grid take the height
// that reaches them — a table shares its extra height across its rows, so the 5rem
// cell pitch stays the floor a short window needs.
func TestAppCSSCalendarFillsThePageHeight(t *testing.T) {
	css := servedStylesheet(t)

	// The shell spends the height it already stretches to on the surface it holds.
	// It states this selector twice — once inside the workspace cap exception's
	// selector list (ticket 13) and once, after it, for the height chain — so the
	// lookup starts past the exception instead of taking its first match.
	exception := strings.Index(css, "\n#main:has(> .mail),")
	if exception < 0 {
		t.Fatal("app.css has no workspace cap exception")
	}
	afterException := css[exception:]
	if end := strings.Index(afterException, "\n}"); end >= 0 {
		afterException = afterException[end:]
	}
	head := "\n#main:has(> .calendar:not(.confirm-delete)) {\n"
	at := strings.Index(afterException, head)
	if at < 0 {
		t.Fatal("app.css states no height chain for the calendar page's shell")
	}
	shell := afterException[at+len(head):]
	if end := strings.Index(shell, "\n}"); end >= 0 {
		shell = shell[:end]
	}
	for _, want := range []string{"display: flex", "flex-direction: column"} {
		if !strings.Contains(shell, want) {
			t.Errorf("the shell is not a column flex container around the calendar page; missing %q:\n%s", want, shell)
		}
	}

	// The surface is that container's one flex item and a column in turn, so the
	// height reaches the grid. width: 100% is load-bearing: an auto inline margin on
	// a flex item makes it shrink-wrap; the auto inline margin stays because it is what
	// the page column states about its placement.
	page := cssRule(t, css, "#main > .calendar:not(.confirm-delete)")
	for _, want := range []string{"flex: 1 0 auto", "width: 100%", "display: flex", "flex-direction: column", "margin-inline: auto"} {
		if !strings.Contains(page, want) {
			t.Errorf("the calendar page does not take the shell's height; missing %q:\n%s", want, page)
		}
	}

	// The hour grid is the content and takes what is left of the section: its hour
	// column is a time axis, so a tall window belongs in the rows.
	if rule := cssRule(t, css, ".calendar-hourgrid"); !strings.Contains(rule, "flex: 1 0 auto") {
		t.Errorf(".calendar-hourgrid does not take the height the section passed down:\n%s", rule)
	}

	// The month grid does not: a table given a definite height shares the surplus
	// across its rows, which inflated the weekday header and stretched the week rows
	// until the last one met the footer. It is content height, and the surplus falls
	// below it.
	if rule := cssRule(t, css, ".calendar-grid"); !strings.Contains(rule, "flex: 0 0 auto") {
		t.Errorf(".calendar-grid still grows into the section's height, which puts the surplus back into its rows:\n%s", rule)
	}

	// The weekday header row holds labels and must never take a share of the
	// surplus again, so it states no height: 0 leaves it at the label's own height.
	if rule := cssRule(t, css, ".calendar-grid thead tr"); !strings.Contains(rule, "height: 0") {
		t.Errorf("the month grid's header row can absorb surplus height:\n%s", rule)
	}

	// A month week row follows the window between its 5rem floor and a 10rem cap,
	// so cells stay readable instead of stretching to a share of a tall window.
	if rule := cssRule(t, css, ".calendar-grid tbody tr"); !strings.Contains(rule, "height: clamp(5rem, 9vh, 10rem)") {
		t.Errorf("the month grid's week rows are not bounded by the readability clamp:\n%s", rule)
	}

	// The hour grid's timed content is the hour column, so the rows that carry none
	// of it are pinned out of the surplus: without this the all-day band took the
	// whole of it and the hour column stayed at 384px.
	rows := cssRule(t, css, "#main > .calendar > .calendar-hourgrid tr:not(.hourgrid-hours)")
	if !strings.Contains(rows, "height: 0") {
		t.Errorf("the hour grid's header and all-day rows still absorb the surplus:\n%s", rows)
	}

	// The phone's month grid is a stacked column of days at the page's own height,
	// and the pane's calendar sits in a padded panel with no height chain above it:
	// the surface's own rule must not make either of them a flex container, or a
	// phone cell would be stretched to a share of a height it does not have.
	if general := cssRule(t, css, ".calendar:not(.confirm-delete)"); strings.Contains(general, "display: flex") {
		t.Errorf("the calendar's own rule makes the in-pane calendar a flex container:\n%s", general)
	}
	if stacked := phoneRule(t, css, ".calendar-grid"); !strings.Contains(stacked, "display: block") {
		t.Errorf("the phone's month grid is no longer a block column:\n%s", stacked)
	}
}

// TestAppCSSCalendarPanesAndRhythmComeFromTheGrammar proves the calendar's
// structural gaps are rungs of the spacing ladder rather than fresh numbers, so
// its panels and control rows align with every other surface.
func TestAppCSSCalendarPanesAndRhythmComeFromTheGrammar(t *testing.T) {
	css := servedStylesheet(t)
	for sel, wants := range map[string][]string{
		".calendar-toolbar":               {"gap: var(--space-2) var(--space-4)", "margin-bottom: var(--space-2)"},
		".calendar-legend":                {"gap: var(--space-2) var(--space-4)", "margin: 0 0 var(--space-2)"},
		".calendar-nav,\n.calendar-views": {"gap: var(--space-2)"},
		".calendar-form .actions":         {"gap: var(--space-2)", "margin-top: var(--space-3)"},
	} {
		rule := cssRule(t, css, sel)
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("%s does not state the ladder's %q:\n%s", sel, want, rule)
			}
		}
	}

	// The phone's toolbar is the same grid in two deliberate rows, at the
	// ladder's small steps.
	phone := phoneRule(t, css, ".calendar-toolbar")
	if !strings.Contains(phone, "gap: var(--space-1) var(--space-2)") {
		t.Errorf("the phone calendar toolbar restates its own gaps:\n%s", phone)
	}
}
