package server

import (
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
)

// TestCalendarMonthGridDeclaresTheRolesItsStackedLayoutNeeds pins the markup the
// narrow-width stylesheet depends on. Below the one breakpoint the month grid is
// laid out as one column of blocks, and a display change strips a table's native
// semantics, so the table, its rows and its header and data cells declare the
// roles they would otherwise lose; every data cell also carries its own date
// label, which is the only date a reader of the stacked list can see once the
// weekday header row is gone.
func TestCalendarMonthGridDeclaresTheRolesItsStackedLayoutNeeds(t *testing.T) {
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	s := calendarViewServer(t, icsEvent("m", "March Standup", start, start.Add(time.Hour), ""))

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=month&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	for _, want := range []string{
		`<table class="calendar-grid" role="table">`,
		`role="row"`,
		`role="columnheader"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("month grid missing %q:\n%s", want, body)
		}
	}

	cell := cellHTML(t, body, "2026-03-15")
	for _, want := range []string{
		`role="cell"`,
		`class="cell-label visually-hidden">Sun 15 Mar<`,
	} {
		if !strings.Contains(cell, want) {
			t.Errorf("month cell missing %q:\n%s", want, cell)
		}
	}
}

// TestCalendarMonthCellKeepsItsCreatePathInTheStackedList proves the stacked
// cell still opens the create form. The wide cell shows the day number as that
// affordance; stacked, the number would repeat the cell's own date label, so the
// same link carries the plus sign the hour grid's day column already uses.
func TestCalendarMonthCellKeepsItsCreatePathInTheStackedList(t *testing.T) {
	s := calendarViewServer(t, "")

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=month&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	cell := cellHTML(t, body, "2026-03-15")
	for _, want := range []string{
		`href="/calendar/new?date=2026-03-15`,
		`aria-label="New event on Sun 15 Mar"`,
		`<span class="cell-number">15</span>`,
		`<span class="cell-add" aria-hidden="true">+</span>`,
	} {
		if !strings.Contains(cell, want) {
			t.Errorf("month cell missing %q:\n%s", want, cell)
		}
	}
}

// TestCalendarEventDotsAreDecorative proves every colour dot the calendar draws
// is marked decorative. A dot repeats a colour the row's own text already names —
// the calendar's name in the legend, the event's title beside it — so a screen
// reader that announced it would read the colour twice and describe nothing a
// reader can act on. The count is pinned so a new dot cannot slip in unmarked.
func TestCalendarEventDotsAreDecorative(t *testing.T) {
	body, err := fs.ReadFile(webmail.Templates(), "partials/calendar.html")
	if err != nil {
		t.Fatalf("read partials/calendar.html: %v", err)
	}

	var dots int
	for line := range strings.SplitSeq(string(body), "\n") {
		start := strings.Index(line, `<span class="dot"`)
		if start < 0 {
			continue
		}
		tag, _, closed := strings.Cut(line[start:], ">")
		if !closed {
			t.Fatalf("unterminated dot span: %q", line)
		}
		dots++
		if !strings.Contains(tag, `aria-hidden="true"`) {
			t.Errorf("dot span is not marked decorative: %s", tag)
		}
	}
	if dots != 3 {
		t.Errorf("calendar.html draws %d dot spans, want 3 (all-day row, month cell, day view); the legend dot moved to settings", dots)
	}
}
