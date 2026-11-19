package server

import (
	"net/http"
	"strings"
	"testing"
)

// TestCalendarDayViewMarksTheSingleDayGrid proves the day view tells the
// stylesheet it is one column, so the hour grid can take the reading measure
// while the week grid keeps the pane's width. The marker is an attribute rather
// than a class: the table's class list is what the grid tests pin.
func TestCalendarDayViewMarksTheSingleDayGrid(t *testing.T) {
	s := calendarViewServer(t, "")
	day := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	if body := day.Body.String(); !strings.Contains(body, `<table class="calendar-hourgrid" data-single-day="1">`) {
		t.Errorf("the day view's hour grid is not marked single-day:\n%s", body)
	}
	week := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	if body := week.Body.String(); strings.Contains(body, `data-single-day="1"`) {
		t.Errorf("the week view's hour grid claims to be a single day:\n%s", body)
	}
}

// TestCalendarFormPairsEachLabelWithItsControl proves the event form's rows are
// label/control pairs with an explicit for/id association, the shape the label
// column and the accessibility tree both rely on, and that every field the save
// handler reads is still named.
func TestCalendarFormPairsEachLabelWithItsControl(t *testing.T) {
	s := calendarViewServer(t, "")
	rec := calendarRequest(t, http.MethodGet, "/calendar/new?date=2026-03-15&view=month", nil, calendarUser(), s.handleCalendarNew)
	body := rec.Body.String()

	for _, pair := range [][2]string{
		{`<label for="event-title">Title</label>`, `<input id="event-title"`},
		{`<label for="event-calendar">Calendar</label>`, `<select id="event-calendar"`},
		{`<label for="event-allday">All day</label>`, `<input id="event-allday" type="checkbox" name="all_day"`},
		{`<label for="event-from">From</label>`, `<input id="event-from"`},
		{`<label for="event-to">To</label>`, `<input id="event-to"`},
		{`<label for="event-repeats">Repeats</label>`, `<select id="event-repeats"`},
		{`<label for="event-timezone">Timezone</label>`, `<input id="event-timezone"`},
		{`<label for="event-organizer">Organizer</label>`, `<select id="event-organizer"`},
		{`<label for="event-attendees">Attendees</label>`, `<input id="event-attendees"`},
		{`<label for="event-location">Location</label>`, `<input id="event-location"`},
		{`<label for="event-notes">Notes</label>`, `<textarea id="event-notes"`},
	} {
		label, control := pair[0], pair[1]
		if !strings.Contains(body, label) || !strings.Contains(body, control) {
			t.Errorf("event form row is not a label/control pair; missing %q or %q:\n%s", label, control, body)
		}
	}

	// Notes is the form's widest control, so it takes the whole-measure row of the
	// shared .field primitive.
	if !strings.Contains(body, `<div class="field field--wide">`+"\n"+`<label for="event-notes">`) {
		t.Errorf("Notes does not take the form's full-width row:\n%s", body)
	}

	// The names the save handler reads are unchanged by the layout.
	for _, field := range []string{`name="title"`, `name="calendar"`, `name="from"`, `name="to"`,
		`name="repeats"`, `name="timezone"`, `name="organizer"`, `name="attendees"`, `name="location"`, `name="notes"`} {
		if !strings.Contains(body, field) {
			t.Errorf("event form lost %q:\n%s", field, body)
		}
	}
}
