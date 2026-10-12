package server

import (
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
)

// approx reports whether two percentages are equal to within floating-point
// noise, so the layout maths can be asserted without brittle formatting.
func approx(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestGridHourMarksStepOneRealHourAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	spring := gridMarks(agendaDay{key: time.Date(2026, time.March, 8, 0, 0, 0, 0, loc)})
	labels := map[string]int{}
	for _, m := range spring {
		labels[m.Label]++
	}
	if labels["02:00"] != 0 {
		t.Errorf("spring-forward day has a 02:00 mark, which does not exist locally")
	}
	if labels["03:00"] != 1 {
		t.Errorf("spring-forward day is missing the 03:00 mark: %v", labels)
	}
	if len(spring) != 23 {
		t.Errorf("spring-forward day has %d hour marks, want 23 (a 23-hour day)", len(spring))
	}
	// 03:00 is two real hours after local midnight, so it sits at 2/23 down.
	if got, want := spring[2].TopPct, 2.0/23.0*100; math.Abs(got-want) > 1e-9 {
		t.Errorf("03:00 mark top = %v, want %v", got, want)
	}
	if got, want := spring[len(spring)-1].TopPct, 22.0/23.0*100; math.Abs(got-want) > 1e-9 {
		t.Errorf("last mark top = %v, want %v", got, want)
	}

	fall := gridMarks(agendaDay{key: time.Date(2026, time.November, 1, 0, 0, 0, 0, loc)})
	if len(fall) != 25 {
		t.Errorf("fall-back day has %d hour marks, want 25 (a 25-hour day)", len(fall))
	}
	one := 0
	for _, m := range fall {
		if m.Label == "01:00" {
			one++
		}
	}
	if one != 2 {
		t.Errorf("fall-back day has %d 01:00 marks, want 2 (the repeated hour)", one)
	}
}

func TestGridBlocksPlaceEventsByElapsedFraction(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	// On the 23-hour spring-forward day, a 03:00 event is two real hours after
	// local midnight, so its true position is 2/23 of the column, not 3/24.
	day := time.Date(2026, time.March, 8, 0, 0, 0, 0, loc)
	start := time.Date(2026, time.March, 8, 3, 0, 0, 0, loc)
	entry := agendaEntry{day: day, start: start, end: start.Add(time.Hour), view: agendaEvent{Title: "Early"}}
	days := materializeDays([]agendaEntry{entry}, day, day.AddDate(0, 0, 1), true)
	if len(days) != 1 || len(days[0].GridBlocks) != 1 {
		t.Fatalf("materialized %d day(s) with %d block(s), want one of each", len(days), len(days[0].GridBlocks))
	}
	block := days[0].GridBlocks[0]
	approx(t, block.TopPct, 2.0/23.0*100)
	approx(t, block.HeightPct, 1.0/23.0*100)
	if !block.Start.Equal(start) || !block.End.Equal(start.Add(time.Hour)) {
		t.Errorf("block kept times %s–%s, want the occurrence window", block.Start, block.End)
	}
}

func TestGridBlocksClampToTheDayAndKeepMinimumHeight(t *testing.T) {
	day := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	// An event crossing midnight is clipped to the bottom of its start day, and
	// a zero-length event still gets a snap-sized block.
	spansMidnight := agendaEntry{day: day, start: day.Add(23 * time.Hour), end: day.Add(25 * time.Hour), view: agendaEvent{Title: "Overnight"}}
	zero := agendaEntry{day: day, start: day.Add(9 * time.Hour), end: day.Add(9 * time.Hour), view: agendaEvent{Title: "Zero"}}
	days := materializeDays([]agendaEntry{spansMidnight, zero}, day, day.AddDate(0, 0, 1), true)
	blocks := days[0].GridBlocks
	if len(blocks) != 2 {
		t.Fatalf("got %d blocks, want 2", len(blocks))
	}
	approx(t, blocks[0].TopPct, 23.0/24.0*100)
	approx(t, blocks[0].HeightPct, 1.0/24.0*100)
	approx(t, blocks[1].HeightPct, float64(gridSnapMinutes)/float64(24*60)*100)
}

func TestMaterializeDaysSkipsGridPlacementWhenNoGridRenders(t *testing.T) {
	day := time.Date(2026, time.March, 15, 0, 0, 0, 0, time.UTC)
	// One timed and one all-day occurrence: the month view lists both in Events
	// but must not pay to build the hour-grid blocks and all-day band it never
	// renders.
	timed := agendaEntry{day: day, start: day.Add(9 * time.Hour), end: day.Add(10 * time.Hour), view: agendaEvent{Title: "Standup"}}
	allDay := agendaEntry{day: day, start: day, allDay: true, view: agendaEvent{Title: "Holiday"}}
	days := materializeDays([]agendaEntry{timed, allDay}, day, day.AddDate(0, 0, 1), false)
	if len(days) != 1 {
		t.Fatalf("materialized %d days, want 1", len(days))
	}
	if len(days[0].Events) != 2 {
		t.Errorf("month materialization kept %d events, want both listed", len(days[0].Events))
	}
	if len(days[0].GridBlocks) != 0 || len(days[0].AllDay) != 0 {
		t.Errorf("month materialization built grid fields (blocks=%d allday=%d), want neither",
			len(days[0].GridBlocks), len(days[0].AllDay))
	}
}

func TestAssignLanesSplitsOverlappingEventsSideBySide(t *testing.T) {
	base := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	blocks := []gridBlock{
		{Start: base, End: base.Add(2 * time.Hour)},
		{Start: base.Add(30 * time.Minute), End: base.Add(90 * time.Minute)},
		// A separate, later cluster with no overlap gets the full width.
		{Start: base.Add(3 * time.Hour), End: base.Add(4 * time.Hour)},
	}
	assignLanes(blocks)
	if blocks[0].WidthPct != 50 || blocks[1].WidthPct != 50 {
		t.Errorf("overlapping widths = %v, %v; want 50, 50", blocks[0].WidthPct, blocks[1].WidthPct)
	}
	if blocks[0].LeftPct != 0 || blocks[1].LeftPct != 50 {
		t.Errorf("overlapping lefts = %v, %v; want 0, 50", blocks[0].LeftPct, blocks[1].LeftPct)
	}
	if blocks[2].WidthPct != 100 || blocks[2].LeftPct != 0 {
		t.Errorf("lone event = left %v width %v; want 0/100", blocks[2].LeftPct, blocks[2].WidthPct)
	}
}

func TestCalendarDayViewRendersHourGridBlocks(t *testing.T) {
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	s := calendarViewServer(t, icsEvent("m", "March Standup", start, start.Add(time.Hour), ""))
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	for _, want := range []string{
		`class="calendar-hourgrid"`,
		`class="grid-event`,
		`tabindex="0"`,
		`data-path="/cal/work/e.ics"`,
		`data-uid="m"`,
		`data-calendar="/cal/work"`,
		`data-timezone="UTC"`,
		`data-start="2026-03-15T09:00:00Z"`,
		`data-day-start="2026-03-15T00:00:00Z"`,
		`data-day-end="2026-03-16T00:00:00Z"`,
		// 09:00 is 9/24 down the day column.
		`--top: 37.5%`,
		`data-grid-save`,
		`name="view" value="day"`,
		`src="/static/calendar-grid.js"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("day hour grid missing %q:\n%s", want, body)
		}
	}
}

func TestCalendarDayViewPlacesAllDayEventInItsBand(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/a.ics",
		icsAllDayEvent("a", "Holiday", "20260315", "20260316"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	if !strings.Contains(body, `class="hourgrid-allday-cell"`) || !strings.Contains(body, "Holiday") {
		t.Errorf("all-day event not rendered in the all-day band:\n%s", body)
	}
	if strings.Contains(body, `class="grid-event`) {
		t.Errorf("all-day event should not be a timed grid block:\n%s", body)
	}
}

func TestCalendarGridSaveStaysInDayGridAndPersistsTime(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Standup", start, start.Add(time.Hour), ""))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Standup"},
		"timezone":   {"UTC"},
		"from":       {"2026-03-15T10:00"},
		"to":         {"2026-03-15T11:00"},
		"view":       {"day"},
		"date":       {"2026-03-15"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Event saved.") || !strings.Contains(body, `class="calendar-hourgrid"`) {
		t.Errorf("grid save did not re-render the day grid:\n%s", body)
	}
	if !strings.Contains(body, `data-start="2026-03-15T10:00:00Z"`) {
		t.Errorf("re-rendered grid does not show the moved start:\n%s", body)
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	events, err := calendar.ParseCalendar(fc.put[0].cal, "Work")
	if err != nil {
		t.Fatalf("parse written resource: %v", err)
	}
	master, ok := masterEvent(events)
	if !ok {
		t.Fatal("written resource has no event")
	}
	if !master.Start.Equal(start.Add(time.Hour)) {
		t.Errorf("stored start = %s, want %s", master.Start, start.Add(time.Hour))
	}
}

func TestCalendarGridSaveRecurringWritesOccurrenceOverride(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		recurringResource("r", "Standup", start, "FREQ=DAILY;COUNT=3"))}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	moved := start.Add(2 * time.Hour)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":    {"csrf-1"},
		"path":          {"/cal/work/r.ics"},
		"uid":           {"r"},
		"calendar":      {"/cal/work"},
		"title":         {"Standup"},
		"timezone":      {"UTC"},
		"from":          {moved.Format("2006-01-02T15:04")},
		"to":            {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"recurring":     {"1"},
		"recurrence_id": {recurrenceStamp(start)},
		"scope":         {"occurrence"},
		"view":          {"day"},
		"date":          {"2026-03-15"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("occurrence grid save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 || len(vevents(fc.put[0].cal)) != 2 {
		t.Fatalf("want the master and one override written, got %d put(s)", len(fc.put))
	}
	override := findEvent(t, fc.put[0].cal, recurrenceStamp(start))
	if got := override.Props.Get("DTSTART"); got == nil || got.Value != moved.Format("20060102T150405Z") {
		t.Errorf("override DTSTART = %v, want %s", got, moved.Format("20060102T150405Z"))
	}
}

func TestCalendarGridSaveInvitesBumpSequenceAndResend(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		scheduledEventICS("s", "Planning", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	moved := start.Add(time.Hour)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/s.ics"},
		"uid":        {"s"},
		"calendar":   {"/cal/work"},
		"title":      {"Planning"},
		"timezone":   {"UTC"},
		"from":       {moved.Format("2006-01-02T15:04")},
		"to":         {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"attendees":  {"bob@example.net"},
		"organizer":  {"alice@example.org"},
		"view":       {"day"},
		"date":       {"2026-03-15"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Event saved.") {
		t.Fatalf("invite grid save failed: code=%d\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Errorf("sent %d invitation(s), want 1 on a time change", len(sender.msgs))
	}
	events, err := calendar.ParseCalendar(fc.put[0].cal, "Work")
	if err != nil {
		t.Fatalf("parse written resource: %v", err)
	}
	master, _ := masterEvent(events)
	if master.Sequence != 1 {
		t.Errorf("stored SEQUENCE = %d, want 1 (a significant revision bumps it)", master.Sequence)
	}
}

func TestCalendarGridScriptIsExternalAndWired(t *testing.T) {
	script, err := fs.ReadFile(webmail.Static(), "calendar-grid.js")
	if err != nil {
		t.Fatalf("read calendar-grid.js: %v", err)
	}
	for _, want := range []string{
		`pointerdown`,
		`pointermove`,
		`pointerup`,
		`calendar-grid-save`,
		`requestSubmit`,
		`Intl.DateTimeFormat`,
		`ArrowUp`,
		`ArrowDown`,
		`setPointerCapture`,
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("calendar-grid.js missing %q", want)
		}
	}
	// The script is loaded as an external file (CSP script-src 'self'), never
	// inline.
	if strings.Contains(string(script), "<script") {
		t.Errorf("calendar-grid.js must not contain an inline script tag")
	}

	s := calendarViewServer(t, "")
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-11", nil, calendarUser(), s.handleCalendar)
	if !strings.Contains(rec.Body.String(), `src="/static/calendar-grid.js"`) {
		t.Errorf("week view does not load the grid script:\n%s", rec.Body.String())
	}
}
