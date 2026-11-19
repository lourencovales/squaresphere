package server

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// monthCellEventsFixture builds n displayable events for one day, so a test can
// pose a cell as busy as the fixture's own eighteen-event day.
func monthCellEventsFixture(n int) []agendaEvent {
	events := make([]agendaEvent, n)
	for i := range events {
		events[i] = agendaEvent{
			TimeLabel: "10:00–11:00",
			Title:     fmt.Sprintf("event-%d", i+1),
			Color:     "#1177a6",
			EditURL:   "/calendar/event?path=/c/event.ics&calendar=/c/",
		}
	}
	return events
}

func monthCellDay(t *testing.T, date string, number int, events int) agendaDay {
	t.Helper()
	key, err := time.Parse(anchorLayout, date)
	if err != nil {
		t.Fatalf("parse %q: %v", date, err)
	}
	return agendaDay{
		key:    key,
		Date:   date,
		Label:  "Thursday " + fmt.Sprint(number) + " November",
		Number: number,
		Events: monthCellEventsFixture(events),
	}
}

// TestMonthCellHidEventCountIsTruthful pins the count a month cell shows for the
// events it does not render. A wide month cell is a 5rem pitch and shows
// monthCellEvents rows, so a day with eighteen events hides the rest — and the
// count is read off the day's own event list, not off anything the clip implies.
// A day at or under the limit hides nothing, which is what keeps the control off
// an ordinary cell.
func TestMonthCellHiddenEventCountIsTruthful(t *testing.T) {
	cases := []struct {
		name   string
		events int
		want   int
	}{
		{"empty day", 0, 0},
		{"one event fills the cell", monthCellEvents, 0},
		{"one over the limit", monthCellEvents + 1, 1},
		{"the fixture's busy day", 18, 18 - monthCellEvents},
	}
	for _, tc := range cases {
		day := monthCellDay(t, "2026-11-19", 19, tc.events)
		if got := day.HiddenEvents(); got != tc.want {
			t.Errorf("%s: HiddenEvents() = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// TestMonthCellMoreLinkOpensTheDay proves the count's target: the day view,
// anchored on the cell's own date, where the whole day is listed rather than cut
// to a month cell's rows. It is a plain URL the server renders into the anchor's
// href, so the control works with no script.
func TestMonthCellMoreLinkOpensTheDay(t *testing.T) {
	day := monthCellDay(t, "2026-11-19", 19, 18)
	if got, want := day.MoreURL(), "/calendar?view=day&date=2026-11-19"; got != want {
		t.Errorf("MoreURL() = %q, want %q", got, want)
	}
}

// TestCalendarTemplateCountsTheEventsAMonthCellHides proves the rendered month
// grid says what it is not showing: a day past the row limit carries a link
// whose text is the real count ("+17 more") and whose href is the day view, and
// a day that fits carries no such control. The link is an anchor, not a button
// or a scripted control, so the count and the way to the hidden events survive
// with JavaScript off.
func TestCalendarTemplateCountsTheEventsAMonthCellHides(t *testing.T) {
	page := agendaPage{
		View:        string(viewMonth),
		WindowLabel: "November 2026",
		Weeks: [][]agendaDay{{
			monthCellDay(t, "2026-11-17", 17, 0),
			monthCellDay(t, "2026-11-18", 18, monthCellEvents),
			monthCellDay(t, "2026-11-19", 19, 18),
			monthCellDay(t, "2026-11-20", 20, monthCellEvents+1),
		}},
	}
	body := renderTemplate(t, "calendar", page)

	if want := "+17 more"; !strings.Contains(body, want) {
		t.Errorf("the busy cell does not state how many events it hides; missing %q:\n%s", want, body)
	}
	if want := `<a class="cell-more" href="/calendar?view=day&amp;date=2026-11-19">+17 more</a>`; !strings.Contains(body, want) {
		t.Errorf("the busy cell's count does not link to the day view; missing %q:\n%s", want, body)
	}
	// Two days hide events (18 and 2 events); the empty day and the day that
	// fills the cell carry no control.
	if got := strings.Count(body, `class="cell-more"`); got != 2 {
		t.Errorf("rendered %d more-controls, want 2 (only the days past the limit):\n%s", got, body)
	}
	// The hidden rows are still in the document: a phone has the width to list
	// them, and it is the wide grid's rules that hide them there.
	if got := strings.Count(body, `<li class="calendar-event`); got != 18+monthCellEvents+monthCellEvents+1 {
		t.Errorf("rendered %d event rows, want every event of every day:\n%s", got, body)
	}
}
