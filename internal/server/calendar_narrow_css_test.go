package server_test

import (
	"strings"
	"testing"
)

// TestAppCSSCalendarStacksTheMonthGridOnAPhone proves the seven-column month
// grid becomes one column of days below the one breakpoint. A phone column is
// about three rems wide, so a row holding a time, a dot and a title clipped both
// the time and the title; stacked, every cell is a block at the pane's width,
// the fixed cell height and the overflow clip that the wide grid needs give way
// so nothing is cut off, and the column headers — meaningless with one column —
// give way to each cell's own date label. So does the wide grid's one-row bound:
// a stacked cell is height: auto, so it lists every event instead of showing the
// first row of a 5rem cell.
func TestAppCSSCalendarStacksTheMonthGridOnAPhone(t *testing.T) {
	css := servedStylesheet(t)
	for sel, wants := range map[string][]string{
		".calendar-grid":                  {"display: block"},
		".calendar-grid caption":          {"display: block"},
		".calendar-grid thead":            {"display: none"},
		".calendar-cell":                  {"display: block", "height: auto", "overflow: visible"},
		".calendar-cell .calendar-events": {"font-size: 0.85rem"},
		// The wide grid shows one event row and counts the rest; stacked, every
		// row comes back and the count goes, because nothing is cut at a phone's
		// width.
		".calendar-cell .calendar-event:nth-child(n+2)": {"display: flex"},
		".calendar-cell .cell-more":                     {"display: none"},
	} {
		rule := phoneRule(t, css, sel)
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("the phone %s is not the stacked day list; missing %q:\n%s", sel, want, rule)
			}
		}
	}

	// The wide grid's bound is the nth-child rule, and it is the only one: the
	// stacked list has no cap to give back, so it states no max-height and no
	// overflow reset for a bound that never bound.
	list := phoneRule(t, css, ".calendar-cell .calendar-events")
	if strings.Contains(list, "max-height") || strings.Contains(list, "overflow") {
		t.Errorf("the stacked cell resets a cap the wide grid no longer has:\n%s", list)
	}

	// The grid keeps its table on screen below the breakpoint: a display change
	// strips a table's native semantics, so the wide grid's row-and-cell roles
	// are still what the stacked list is exposed as.
	rows := phoneRule(t, css, ".calendar-grid tbody,\n  .calendar-grid tr,\n  .calendar-grid th")
	if !strings.Contains(rows, "display: block") {
		t.Errorf("the stacked grid's rows and headers are still table boxes:\n%s", rows)
	}
}

// TestAppCSSCalendarStackedCellShowsItsDayAndDropsThePerDayAdd proves the stacked
// cell names its day and carries no add affordance of its own. The date the wide
// grid gets from the weekday header column comes from the cell's own label, which
// the wide grid clips to assistive tech only, and the header's "+ New event" is
// the phone's one way to reach the create form (v2.0 design triage, Phone month):
// a per-day plus made a month of equal rows into a month of equal rows plus one
// exception, so it and the link that carried it go below the breakpoint.
//
// This is the sheet's assertion, not a measurement: the server renders one DOM at
// every width, so "no per-day add control is painted at 390" is exactly what the
// phone query says about `.cell-date` and its two children — there is no browser
// in go test to count painted boxes (tools/browser-smoke is a separate module).
func TestAppCSSCalendarStackedCellShowsItsDayAndDropsThePerDayAdd(t *testing.T) {
	css := servedStylesheet(t)
	label := phoneRule(t, css, ".calendar-cell .cell-label")
	for _, want := range []string{
		"position: static",
		"width: auto",
		"height: auto",
		"overflow: visible",
		"white-space: normal",
	} {
		if !strings.Contains(label, want) {
			t.Errorf("the stacked cell's day label is still clipped away; missing %q:\n%s", want, label)
		}
	}

	if number := phoneRule(t, css, ".calendar-cell .cell-number"); !strings.Contains(number, "display: none") {
		t.Errorf("the stacked cell repeats its day number beside its label:\n%s", number)
	}
	// The create link goes entirely: below the breakpoint its one painted child
	// is hidden, so leaving the anchor would be a tab stop announcing a create
	// form from a row that shows no control.
	if link := phoneRule(t, css, ".calendar-cell .cell-date"); !strings.Contains(link, "display: none") {
		t.Errorf("the stacked cell keeps the per-day create link in the tab order:\n%s", link)
	}

	// The wide grid keeps the day number in the cell's leading corner and its
	// create link: the decision the triage made was about the phone's list.
	if wide := cssRule(t, css, ".calendar-cell .cell-date"); strings.Contains(wide, "display: none") {
		t.Errorf("the wide month cell lost its per-day create link:\n%s", wide)
	}

	// The plus sign's element is gone with its rules: it was the stacked list's
	// alone, so a sheet that still carried a rule for it would be styling a span
	// no template renders.
	if strings.Contains(css, ".cell-add") {
		t.Error("app.css still states a rule for the stacked list's plus sign, which no template renders now")
	}
}

// TestAppCSSCalendarPhoneMarksTodayWithAFilledChip proves today is marked by the
// day's own label taking the accent fill instead of the cell taking an accent
// outline. Below the breakpoint a stacked cell is a full-width row, so an inset
// outline around it read as a focus ring stuck on the row rather than as today;
// the marker moves onto the label, where the wide grid's ring also sits. Both
// themes are served by the palette pair the chips already use, so the mark is not
// colour alone: the row's label is the one thing in the list that carries a fill.
func TestAppCSSCalendarPhoneMarksTodayWithAFilledChip(t *testing.T) {
	css := servedStylesheet(t)

	if cell := phoneRule(t, css, ".calendar-cell.today"); !strings.Contains(cell, "outline: none") {
		t.Errorf("the stacked today row still draws the accent ring that reads as a stuck focus ring:\n%s", cell)
	}

	chip := phoneRule(t, css, ".calendar-cell.today .cell-label")
	for _, want := range []string{"background: var(--accent)", "color: var(--accent-contrast)", "display: inline-block"} {
		if !strings.Contains(chip, want) {
			t.Errorf("today's date chip is not a filled chip; missing %q:\n%s", want, chip)
		}
	}

	// The wide grid's ring stays: the cell there is one of seven columns, not a
	// full-width row, and the ring is what it has always been.
	if wide := cssRule(t, css, ".calendar-cell.today"); !strings.Contains(wide, "outline") {
		t.Errorf("the wide month grid lost today's marker:\n%s", wide)
	}
}

// TestAppCSSCalendarCellTitlesStayInsideTheirColumn proves an event-heavy wide
// cell neither clips its titles across the column edge nor spends a line per
// character: a flex item refuses to shrink below its content by default, so a
// long title ran past the cell's width and an unbreakable word was cut
// mid-letter. The wide title takes a zero minimum width and one line, broken off
// with an ellipsis, so a title cannot become eleven underlined fragments and one
// busy day cannot set the height of the whole week row. Breaking inside a word is
// the stacked cell's job, where the title has the pane's width; there it is what
// keeps a narrow row from overflowing.
func TestAppCSSCalendarCellTitlesStayInsideTheirColumn(t *testing.T) {
	css := servedStylesheet(t)
	title := cssRule(t, css, ".calendar-cell .calendar-event .title")
	for _, want := range []string{
		"min-width: 0",
		"white-space: nowrap",
		"overflow: hidden",
		"text-overflow: ellipsis",
	} {
		if !strings.Contains(title, want) {
			t.Errorf("the month cell's title is not one truncated line; missing %q:\n%s", want, title)
		}
	}
	if strings.Contains(title, "overflow-wrap: anywhere") {
		t.Errorf("the wide month cell still wraps its titles into fragments:\n%s", title)
	}

	// Wrapping is only half of the fallback: the wide rule's clip machinery —
	// overflow: hidden and text-overflow: ellipsis — is otherwise still applied
	// here, inert only by accident. The reset is stated so a later edit to the
	// wide rule cannot leak a clip onto the stacked cell.
	stacked := phoneRule(t, css, ".calendar-cell .calendar-event .title")
	for _, want := range []string{"white-space: normal", "overflow-wrap: anywhere", "overflow: visible"} {
		if !strings.Contains(stacked, want) {
			t.Errorf("the stacked cell's title does not fall back to wrapping; missing %q:\n%s", want, stacked)
		}
	}
}
