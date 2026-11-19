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

// TestAppCSSCalendarStackedCellShowsItsDayAndKeepsCreate proves the stacked cell
// names its day. The date the wide grid gets from the weekday header column now
// comes from the cell's own label, which the wide grid clips to assistive tech
// only; the day number the wide grid shows would repeat it, so the create link
// takes the hour grid's plus sign instead and the create path survives.
func TestAppCSSCalendarStackedCellShowsItsDayAndKeepsCreate(t *testing.T) {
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
	if add := phoneRule(t, css, ".calendar-cell .cell-add"); !strings.Contains(add, "display: inline") {
		t.Errorf("the stacked cell hides the create affordance:\n%s", add)
	}

	// The plus sign belongs to the stacked list alone: the wide grid shows the
	// day number in the cell's leading corner and never both.
	if wide := cssRule(t, css, ".cell-add"); !strings.Contains(wide, "display: none") {
		t.Errorf("the wide month cell shows the stacked list's plus sign:\n%s", wide)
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
