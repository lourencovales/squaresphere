package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
)

// dateAt builds a midnight in the given location, so window assertions are free
// of the test machine's own timezone.
func dateAt(t *testing.T, loc *time.Location, y int, m time.Month, d int) time.Time {
	t.Helper()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

func TestWeekStartIsMonday(t *testing.T) {
	utc := time.UTC
	cases := []struct {
		name string
		in   time.Time
		want time.Time
	}{
		{"wednesday", dateAt(t, utc, 2026, time.March, 11), dateAt(t, utc, 2026, time.March, 9)},
		{"sunday", dateAt(t, utc, 2026, time.March, 15), dateAt(t, utc, 2026, time.March, 9)},
		{"monday", dateAt(t, utc, 2026, time.March, 9), dateAt(t, utc, 2026, time.March, 9)},
	}
	for _, tc := range cases {
		if got := weekStart(tc.in); !got.Equal(tc.want) {
			t.Errorf("%s: weekStart(%s) = %s, want %s", tc.name, tc.in.Format(anchorLayout), got.Format(anchorLayout), tc.want.Format(anchorLayout))
		}
	}
}

func TestViewWindowDay(t *testing.T) {
	anchor := dateAt(t, time.UTC, 2026, time.March, 15)
	from, to := viewWindow(viewDay, anchor)
	if !from.Equal(anchor) || !to.Equal(anchor.AddDate(0, 0, 1)) {
		t.Errorf("day window = [%s, %s), want [%s, %s)",
			from.Format(time.RFC3339), to.Format(time.RFC3339), anchor.Format(time.RFC3339), anchor.AddDate(0, 0, 1).Format(time.RFC3339))
	}
}

func TestViewWindowWeekStartsMonday(t *testing.T) {
	// 2026-03-15 is a Sunday, so its week runs Monday 2026-03-09 to Sunday 15.
	from, to := viewWindow(viewWeek, dateAt(t, time.UTC, 2026, time.March, 15))
	wantFrom := dateAt(t, time.UTC, 2026, time.March, 9)
	wantTo := dateAt(t, time.UTC, 2026, time.March, 16)
	if !from.Equal(wantFrom) || !to.Equal(wantTo) {
		t.Errorf("week window = [%s, %s), want [%s, %s)",
			from.Format(anchorLayout), to.Format(anchorLayout), wantFrom.Format(anchorLayout), wantTo.Format(anchorLayout))
	}
}

func TestViewWindowMonthIsFortyTwoDayGrid(t *testing.T) {
	// March 2026 starts on a Sunday, so the grid opens on Monday 2026-02-23 and
	// six weeks later closes the day before 2026-04-06.
	from, to := viewWindow(viewMonth, dateAt(t, time.UTC, 2026, time.March, 15))
	wantFrom := dateAt(t, time.UTC, 2026, time.February, 23)
	wantTo := dateAt(t, time.UTC, 2026, time.April, 6)
	if !from.Equal(wantFrom) || !to.Equal(wantTo) {
		t.Fatalf("month window = [%s, %s), want [%s, %s)",
			from.Format(anchorLayout), to.Format(anchorLayout), wantFrom.Format(anchorLayout), wantTo.Format(anchorLayout))
	}

	days := materializeDays(nil, from, to, false)
	if len(days) != monthGridDays {
		t.Fatalf("materialized %d days, want %d", len(days), monthGridDays)
	}
	// Leading days from February and trailing days from April are present.
	if got := days[0].key; !got.Equal(wantFrom) || got.Month() != time.February {
		t.Errorf("first grid day = %s, want a February leading day", got.Format(anchorLayout))
	}
	if got := days[len(days)-1].key; got.Month() != time.April {
		t.Errorf("last grid day = %s, want an April trailing day", got.Format(anchorLayout))
	}
}

func TestViewWindowDayKeepsLocalMidnightsAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load America/New_York: %v", err)
	}
	cases := []struct {
		name   string
		anchor time.Time
		hours  time.Duration
	}{
		// Spring forward 2026-03-08: a local day is 23 real hours.
		{"spring forward", dateAt(t, loc, 2026, time.March, 8), 23 * time.Hour},
		// Fall back 2026-11-01: a local day is 25 real hours.
		{"fall back", dateAt(t, loc, 2026, time.November, 1), 25 * time.Hour},
	}
	for _, tc := range cases {
		from, to := viewWindow(viewDay, tc.anchor)
		if !to.Equal(from.AddDate(0, 0, 1)) {
			t.Errorf("%s: to %s is not the next local midnight after %s",
				tc.name, to.Format(time.RFC3339), from.Format(time.RFC3339))
		}
		if from.Hour() != 0 || from.Minute() != 0 {
			t.Errorf("%s: from %s is not local midnight", tc.name, from.Format(time.RFC3339))
		}
		if got := to.Sub(from); got != tc.hours {
			t.Errorf("%s: window spans %s, want %s (the local day, not a fixed 24h)", tc.name, got, tc.hours)
		}
	}
}

func TestMaterializeDaysFillsEveryDayAndPlacesOccurrences(t *testing.T) {
	from := dateAt(t, time.UTC, 2026, time.March, 9)
	to := from.AddDate(0, 0, 3)
	entries := []agendaEntry{{
		day:   dateAt(t, time.UTC, 2026, time.March, 10),
		start: dateAt(t, time.UTC, 2026, time.March, 10).Add(9 * time.Hour),
		view:  agendaEvent{Title: "Standup"},
	}}
	days := materializeDays(entries, from, to, false)
	if len(days) != 3 {
		t.Fatalf("materialized %d days, want 3", len(days))
	}
	if len(days[0].Events) != 0 || len(days[2].Events) != 0 {
		t.Errorf("empty days should have no events: %+v", days)
	}
	if len(days[1].Events) != 1 || days[1].Events[0].Title != "Standup" {
		t.Errorf("occurrence not placed on its day: %+v", days[1].Events)
	}
}

func TestMaterializeDaysPlacesAllDayEventByDateAcrossLocations(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	// An all-day event keeps its authored UTC date; the viewer is in New York,
	// so the placement must still land on that date's local cell.
	from, to := viewWindow(viewDay, dateAt(t, loc, 2026, time.March, 15))
	entries := []agendaEntry{{
		day:   dateAt(t, time.UTC, 2026, time.March, 15),
		start: dateAt(t, time.UTC, 2026, time.March, 15),
		view:  agendaEvent{Title: "Holiday"},
	}}
	days := materializeDays(entries, from, to, false)
	if len(days) != 1 || len(days[0].Events) != 1 || days[0].Events[0].Title != "Holiday" {
		t.Fatalf("all-day event not placed in its local cell: %+v", days)
	}
}

func TestShiftAnchorMovesOneViewUnit(t *testing.T) {
	loc := time.UTC
	cases := []struct {
		name  string
		view  calendarView
		from  time.Time
		steps int
		want  time.Time
	}{
		{"day", viewDay, dateAt(t, loc, 2026, time.March, 15), 1, dateAt(t, loc, 2026, time.March, 16)},
		{"week", viewWeek, dateAt(t, loc, 2026, time.March, 15), 1, dateAt(t, loc, 2026, time.March, 22)},
		{"month from mid-month", viewMonth, dateAt(t, loc, 2026, time.March, 15), 1, dateAt(t, loc, 2026, time.April, 1)},
		{"month clamps from month end", viewMonth, dateAt(t, loc, 2026, time.January, 31), 1, dateAt(t, loc, 2026, time.February, 1)},
		{"month back", viewMonth, dateAt(t, loc, 2026, time.March, 15), -1, dateAt(t, loc, 2026, time.February, 1)},
	}
	for _, tc := range cases {
		if got := shiftAnchor(tc.view, tc.from, tc.steps); !got.Equal(tc.want) {
			t.Errorf("%s: shiftAnchor = %s, want %s", tc.name, got.Format(anchorLayout), tc.want.Format(anchorLayout))
		}
	}
}

func TestWindowLabelNamesEachView(t *testing.T) {
	utc := time.UTC
	today := dateAt(t, utc, 2026, time.March, 15)
	day, _ := viewWindow(viewDay, dateAt(t, utc, 2026, time.March, 2))
	week, weekTo := viewWindow(viewWeek, dateAt(t, utc, 2026, time.March, 4))
	month, _ := viewWindow(viewMonth, dateAt(t, utc, 2026, time.March, 15))
	crossing, crossingTo := viewWindow(viewWeek, dateAt(t, utc, 2026, time.April, 1))
	cases := []struct {
		name             string
		view             calendarView
		anchor, from, to time.Time
		want             string
	}{
		{"day", viewDay, dateAt(t, utc, 2026, time.March, 2), day, day.AddDate(0, 0, 1), "2 March 2026"},
		{"week", viewWeek, dateAt(t, utc, 2026, time.March, 4), week, weekTo, "2–8 March 2026"},
		{"week crossing a month", viewWeek, dateAt(t, utc, 2026, time.April, 1), crossing, crossingTo, "30 March – 5 April 2026"},
		{"month", viewMonth, dateAt(t, utc, 2026, time.March, 15), month, month.AddDate(0, 0, 42), "March 2026"},
		{"agenda today", viewAgenda, today, today, today.AddDate(0, 0, 30), "Next 30 days"},
	}
	for _, tc := range cases {
		if got := windowLabel(tc.view, tc.anchor, tc.from, tc.to, today); got != tc.want {
			t.Errorf("%s: windowLabel = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// ---------- handler tests ----------

// calendarViewServer wires the fake store and returns the server plus the
// seeded event start for the view tests.
func calendarViewServer(t *testing.T, ics string) *Server {
	t.Helper()
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	if ics != "" {
		fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics", ics)}
	}
	return calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)
}

// cellHTML returns the <td> markup for one dated grid cell, so a test can
// assert which events landed in it.
func cellHTML(t *testing.T, body, date string) string {
	t.Helper()
	at := strings.Index(body, `data-date="`+date+`"`)
	if at < 0 {
		t.Fatalf("no grid cell for %s:\n%s", date, body)
	}
	start := strings.LastIndex(body[:at], "<td")
	if start < 0 {
		t.Fatalf("cell for %s has no opening tag:\n%s", date, body)
	}
	end := strings.Index(body[start:], "</td>")
	if end < 0 {
		t.Fatalf("cell for %s is not closed:\n%s", date, body)
	}
	return body[start : start+end]
}

func TestCalendarMonthViewRendersGridAndPlacesEvent(t *testing.T) {
	// A timed event on 2026-03-15 in the UTC viewing location.
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	s := calendarViewServer(t, icsEvent("m", "March Standup", start, start.Add(time.Hour), ""))

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=month&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`class="calendar-grid" role="table"`,
		`<caption class="visually-hidden">March 2026</caption>`,
		`class="calendar-views"`,
		`view=month&amp;date=2026-02-01`,
		`view=month&amp;date=2026-04-01`,
		`view=day&amp;date=2026-03-15`,
		`view=week&amp;date=2026-03-15`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("month view missing %q:\n%s", want, body)
		}
	}
	if got := strings.Count(body, "data-date="); got != monthGridDays {
		t.Errorf("month grid rendered %d cells, want %d", got, monthGridDays)
	}
	// 2026-02-23 is the first (leading) February cell and must be marked.
	if !strings.Contains(cellHTML(t, body, "2026-02-23"), "outside") {
		t.Errorf("leading day is not marked outside:\n%s", cellHTML(t, body, "2026-02-23"))
	}
	if !strings.Contains(cellHTML(t, body, "2026-03-15"), "March Standup") {
		t.Errorf("event not placed in its day cell:\n%s", cellHTML(t, body, "2026-03-15"))
	}
	if strings.Contains(cellHTML(t, body, "2026-03-16"), "March Standup") {
		t.Errorf("event leaked into the wrong cell")
	}
	// The day cell links to the create form preserving the view.
	if !strings.Contains(cellHTML(t, body, "2026-03-15"), "/calendar/new?date=2026-03-15") {
		t.Errorf("day cell missing its create link:\n%s", cellHTML(t, body, "2026-03-15"))
	}
}

func TestCalendarWeekViewRendersSevenCellsAndNavigation(t *testing.T) {
	start := time.Date(2026, time.March, 11, 9, 0, 0, 0, time.UTC)
	s := calendarViewServer(t, icsEvent("w", "Midweek", start, start.Add(time.Hour), ""))

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-11", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, `<caption class="visually-hidden">9–15 March 2026</caption>`) {
		t.Errorf("week caption missing:\n%s", body)
	}
	if got := strings.Count(body, "data-date="); got != 7 {
		t.Errorf("week grid rendered %d cells, want 7", got)
	}
	for _, want := range []string{
		`<th scope="col">Mon</th>`,
		`view=week&amp;date=2026-03-04`,
		`view=week&amp;date=2026-03-18`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("week view missing %q:\n%s", want, body)
		}
	}
	if !strings.Contains(cellHTML(t, body, "2026-03-11"), "Midweek") {
		t.Errorf("week event not placed in its cell:\n%s", cellHTML(t, body, "2026-03-11"))
	}
}

func TestCalendarDayViewRendersOnlyItsDay(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	onDay := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	nextDay := onDay.AddDate(0, 0, 1)
	doc := icsEvent("a", "On Day", onDay, onDay.Add(time.Hour), "")
	doc = strings.TrimSuffix(doc, "END:VCALENDAR\r\n") +
		"BEGIN:VEVENT\r\nUID:b\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:" +
		nextDay.Format("20060102T150405Z") + "\r\nDTEND:" +
		nextDay.Add(time.Hour).Format("20060102T150405Z") + "\r\nSUMMARY:Next Day\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics", doc)}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, "On Day") {
		t.Errorf("day view missing its own event:\n%s", body)
	}
	if strings.Contains(body, "Next Day") {
		t.Errorf("day view leaked an adjacent day's event:\n%s", body)
	}
	if !strings.Contains(body, `class="calendar-day"`) {
		t.Errorf("day view missing its day heading:\n%s", body)
	}
	if !strings.Contains(body, "view=day&amp;date=2026-03-15") {
		t.Errorf("day view missing its view selector link:\n%s", body)
	}
}

func TestCalendarNewFromDayCellPrefillsDateAndKeepsView(t *testing.T) {
	s := calendarViewServer(t, "")
	rec := calendarRequest(t, http.MethodGet, "/calendar/new?date=2026-03-15&view=month", nil, calendarUser(), s.handleCalendarNew)
	body := rec.Body.String()
	if !strings.Contains(body, `value="2026-03-15T09:00"`) {
		t.Errorf("new-event form not prefilled with the clicked date:\n%s", body)
	}
	if !strings.Contains(body, `class="calendar-form"`) {
		t.Errorf("new-event form did not open:\n%s", body)
	}
	// The month grid is still behind the form, preserving the view.
	if !strings.Contains(body, `<caption class="visually-hidden">March 2026</caption>`) {
		t.Errorf("create form did not preserve the month view:\n%s", body)
	}
}

// viewLinkHTML returns the selector anchor for one view label, so a test can
// assert where the current marker sits instead of counting markers on the page.
func viewLinkHTML(t *testing.T, body, label string) string {
	t.Helper()
	end := strings.Index(body, ">"+label+"</a>")
	if end < 0 {
		t.Fatalf("no view link labelled %q:\n%s", label, body)
	}
	start := strings.LastIndex(body[:end], "<a ")
	if start < 0 {
		t.Fatalf("view link %q has no opening tag:\n%s", label, body)
	}
	return body[start : end+len(label)+6]
}

// TestCalendarMonthViewIsDefault pins the v1.3 decision: an empty or unknown
// view renders the month grid and marks Month in the view switcher, while an
// explicit ?view=agenda still selects the agenda.
func TestCalendarMonthViewIsDefault(t *testing.T) {
	start := withinWindow(1, 9)
	s := calendarViewServer(t, icsEvent("a", "Standup", start, start.Add(time.Hour), ""))

	rec := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, `class="calendar-grid" role="table"`) {
		t.Errorf("default view should render the month grid:\n%s", body)
	}
	if got := strings.Count(body, "data-date="); got != monthGridDays {
		t.Errorf("default month grid rendered %d cells, want %d", got, monthGridDays)
	}
	if month := viewLinkHTML(t, body, "Month"); !strings.Contains(month, `aria-current="page"`) {
		t.Errorf("default view does not mark Month as current: %s", month)
	}
	if agenda := viewLinkHTML(t, body, "Agenda"); strings.Contains(agenda, `aria-current="page"`) {
		t.Errorf("default view marks Agenda as current: %s", agenda)
	}
	if strings.Contains(body, "Next 30 days") {
		t.Errorf("default view should not be the agenda:\n%s", body)
	}

	// Month is the default, not the only view: an explicit agenda still wins.
	rec = calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	body = rec.Body.String()
	if !strings.Contains(body, "Next 30 days") {
		t.Errorf("?view=agenda should render the agenda:\n%s", body)
	}
	if strings.Contains(body, `class="calendar-grid" role="table"`) {
		t.Errorf("?view=agenda should not render the month grid:\n%s", body)
	}
	if agenda := viewLinkHTML(t, body, "Agenda"); !strings.Contains(agenda, `aria-current="page"`) {
		t.Errorf("?view=agenda does not mark Agenda as current: %s", agenda)
	}
}

// TestCalendarPeriodAppearsOnceVisually pins the ticket-05 polish as v2.0
// moved it: the period is shown once. Every view carries it visibly in the
// chrome row, and the grids keep it as a caption that is hidden from sight
// rather than repeated above the table.
func TestCalendarPeriodAppearsOnceVisually(t *testing.T) {
	s := calendarViewServer(t, "")

	for _, target := range []string{
		"/calendar?view=month&date=2026-03-15",
		"/calendar?view=week&date=2026-03-15",
		"/calendar?view=day&date=2026-03-15",
	} {
		rec := calendarRequest(t, http.MethodGet, target, nil, calendarUser(), s.handleCalendar)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", target, rec.Code)
		}
		body := rec.Body.String()
		window := visiblePeriod(t, body)
		if strings.Contains(window, "visually-hidden") {
			t.Errorf("%s hides the period label in the chrome row:\n%s", target, window)
		}
		if !strings.Contains(window, "2026") {
			t.Errorf("%s: the period label in the chrome row is %q, want the viewed period:\n%s", target, window, body)
		}
		caption := captionHTML(t, body)
		if !strings.Contains(caption, `class="visually-hidden"`) {
			t.Errorf("%s repeats the period above the table instead of hiding its caption:\n%s", target, caption)
		}
	}

	agenda := calendarRequest(t, http.MethodGet, "/calendar?view=agenda", nil, calendarUser(), s.handleCalendar)
	agendaBody := agenda.Body.String()
	if window := visiblePeriod(t, agendaBody); !strings.Contains(window, "Next 30 days") {
		t.Errorf("agenda lost its visible period label:\n%s", agendaBody)
	}
	if strings.Contains(agendaBody, "<caption>") {
		t.Errorf("agenda should not have a table caption:\n%s", agendaBody)
	}
}

// toolbarHTML returns the calendar toolbar's markup, which holds the period
// nav, the view switcher and the new-event button and no nested <div>.
func toolbarHTML(t *testing.T, body string) string {
	t.Helper()
	const open = `<div class="calendar-toolbar">`
	_, after, ok := strings.Cut(body, open)
	if !ok {
		t.Fatalf("calendar page has no toolbar:\n%s", body)
	}
	toolbar, _, ok := strings.Cut(after, "</div>")
	if !ok {
		t.Fatalf("calendar toolbar is not closed:\n%s", body)
	}
	return toolbar
}

// visiblePeriod returns the chrome row's period label markup.
func visiblePeriod(t *testing.T, body string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, `<strong class="calendar-window">`)
	if !ok {
		t.Fatalf("page has no visible period label:\n%s", body)
	}
	label, _, ok := strings.Cut(after, "</strong>")
	if !ok {
		t.Fatalf("the visible period label is not closed:\n%s", body)
	}
	return label
}

// captionHTML returns the period caption of whichever grid the page rendered.
func captionHTML(t *testing.T, body string) string {
	t.Helper()
	_, after, ok := strings.Cut(body, "<caption")
	if !ok {
		t.Fatalf("page has no grid caption:\n%s", body)
	}
	caption, _, ok := strings.Cut(after, "</caption>")
	if !ok {
		t.Fatalf("the grid caption is not closed:\n%s", body)
	}
	return caption
}

// TestCalendarChromeIsTwoRows proves the v2.0 shape: one row pairs the page
// title with the new-event action, and exactly one other chrome row stands
// between it and the grid, carrying the period nav, the period and the view
// switcher in that order. The CSS that lays the two rows out is asserted
// against the served stylesheet in assets_test.go.
func TestCalendarChromeIsTwoRows(t *testing.T) {
	s := calendarViewServer(t, "")
	body := calendarRequest(t, http.MethodGet, "/calendar", nil, calendarUser(), s.handleCalendar).Body.String()

	const headOpen = `<div class="calendar-head">`
	_, afterHead, ok := strings.Cut(body, headOpen)
	if !ok {
		t.Fatalf("calendar page has no title row:\n%s", body)
	}
	head, _, ok := strings.Cut(afterHead, "</div>")
	if !ok {
		t.Fatalf("calendar title row is not closed:\n%s", body)
	}
	if !strings.Contains(head, `<h1 id="calendar-title">Calendar</h1>`) {
		t.Errorf("the title row does not hold the page title:\n%s", head)
	}
	if !strings.Contains(head, `class="new" hx-get="/calendar/new" hx-target="#calendar" hx-swap="outerHTML"`) {
		t.Errorf("the title row does not hold the new-event action:\n%s", head)
	}
	if got := strings.Count(head, "<button"); got != 1 {
		t.Errorf("the title row has %d buttons, want 1 (New event):\n%s", got, head)
	}

	toolbar := toolbarHTML(t, body)
	for _, want := range []string{
		`<nav class="calendar-nav" aria-label="Calendar period">`,
		`<strong class="calendar-window">`,
		`<nav class="calendar-views" aria-label="Calendar view">`,
		`aria-label="Previous period"`,
		`aria-label="Next period"`,
	} {
		if !strings.Contains(toolbar, want) {
			t.Errorf("second row missing %q:\n%s", want, toolbar)
		}
	}

	nav := strings.Index(toolbar, `<nav class="calendar-nav"`)
	window := strings.Index(toolbar, `<strong class="calendar-window"`)
	views := strings.Index(toolbar, `<nav class="calendar-views"`)
	if nav < 0 || window < 0 || views < 0 || !(nav < window && window < views) {
		t.Errorf("second row out of order (period %d, label %d, views %d):\n%s", nav, window, views, toolbar)
	}
	if got := strings.Count(toolbar, "<nav "); got != 2 {
		t.Errorf("second row has %d navs, want 2 (period and views):\n%s", got, toolbar)
	}

	// The title row, then the second row, then the grid: no third chrome row
	// between them, which is what five stacked rows used to be.
	headAt := strings.Index(body, headOpen)
	toolbarAt := strings.Index(body, `<div class="calendar-toolbar">`)
	gridAt := strings.Index(body, `<table class="calendar-grid"`)
	if headAt < 0 || toolbarAt < 0 || gridAt < 0 || !(headAt < toolbarAt && toolbarAt < gridAt) {
		t.Fatalf("chrome rows are not one title row and one toolbar row above the grid (head %d, toolbar %d, grid %d)", headAt, toolbarAt, gridAt)
	}
}

// TestCalendarViewSelectorMarksActiveView pins the aria-current marker on the
// active view link, and that it reaches the page as a real attribute rather
// than being escaped (ZgotmplZ) or dropped by html/template. It reads the
// calendar's own toolbar: the layout's app bar marks its destination the same
// way, on the same page, so counting the whole document would count two.
func TestCalendarViewSelectorMarksActiveView(t *testing.T) {
	start := withinWindow(1, 9)
	s := calendarViewServer(t, icsEvent("a", "Standup", start, start.Add(time.Hour), ""))
	for _, view := range []string{"agenda", "day", "week", "month"} {
		rec := calendarRequest(t, http.MethodGet, "/calendar?view="+view+"&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
		body := rec.Body.String()
		toolbar := toolbarHTML(t, body)
		if got := strings.Count(toolbar, `aria-current="page"`); got != 1 {
			t.Errorf("view %s: aria-current count = %d, want 1", view, got)
		}
		if strings.Contains(body, "ZgotmplZ") || strings.Contains(body, "&#34;page&#34;") {
			t.Errorf("view %s: aria-current was escaped or dropped by the template", view)
		}
	}
}
