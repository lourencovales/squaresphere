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
// give way to each cell's own date label.
func TestAppCSSCalendarStacksTheMonthGridOnAPhone(t *testing.T) {
	css := servedStylesheet(t)
	for sel, wants := range map[string][]string{
		".calendar-grid":         {"display: block"},
		".calendar-grid caption": {"display: block"},
		".calendar-grid thead":   {"display: none"},
		".calendar-cell":         {"display: block", "height: auto", "overflow: visible"},
	} {
		rule := phoneRule(t, css, sel)
		for _, want := range wants {
			if !strings.Contains(rule, want) {
				t.Errorf("the phone %s is not the stacked day list; missing %q:\n%s", sel, want, rule)
			}
		}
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
// cell no longer clips its titles across the column edge: a flex item refuses to
// shrink below its content by default, so a long title ran past the cell's width
// and an unbreakable word was cut mid-letter. The title takes a zero minimum
// width and may break inside a word, so it wraps within the cell instead.
func TestAppCSSCalendarCellTitlesStayInsideTheirColumn(t *testing.T) {
	css := servedStylesheet(t)
	title := cssRule(t, css, ".calendar-cell .calendar-event .title")
	for _, want := range []string{"min-width: 0", "overflow-wrap: anywhere"} {
		if !strings.Contains(title, want) {
			t.Errorf("the month cell's title can still overflow its column; missing %q:\n%s", want, title)
		}
	}
}
