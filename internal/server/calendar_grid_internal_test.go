package server

import (
	"context"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere"
	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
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

func TestGridHourMarksSupportAZoneWhoseDSTRemovesMidnight(t *testing.T) {
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	// America/Havana 2026-03-08: the clocks jump 00:00 -> 01:00, so local
	// midnight does not exist, the day opens at 01:00 and is 23 hours long. The
	// key is its first real instant, which is what materializeDays builds.
	marks := gridMarks(agendaDay{key: time.Date(2026, time.March, 8, 1, 0, 0, 0, havana)})
	if len(marks) != 23 {
		t.Errorf("midnight-less day has %d hour marks, want 23 (a 23-hour day)", len(marks))
	}
	if got := marks[0].Label; got != "01:00" {
		t.Errorf("midnight-less day first mark = %q, want 01:00 (local midnight does not exist)", got)
	}
	if got := marks[len(marks)-1].Label; got != "23:00" {
		t.Errorf("midnight-less day last mark = %q, want 23:00", got)
	}
	for _, m := range marks {
		if m.Label == "00:00" {
			t.Errorf("midnight-less day has a 00:00 mark, which does not exist locally")
		}
	}
	// 03:00 is two real hours into the 23-hour day, so it sits at 2/23 down.
	if got, want := marks[2].TopPct, 2.0/23.0*100; math.Abs(got-want) > 1e-9 {
		t.Errorf("03:00 mark top = %v, want %v", got, want)
	}
	if got, want := marks[len(marks)-1].TopPct, 22.0/23.0*100; math.Abs(got-want) > 1e-9 {
		t.Errorf("last mark top = %v, want %v", got, want)
	}
}

func TestCalendarWeekHourLabelsFollowEachColumnAcrossDST(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	s := calendarViewServer(t, "")
	user := calendarUser()
	user.Location = loc

	// 2026-03-04 is a Wednesday, so the week runs Mon 2 – Sun 8 March; Sunday is
	// the spring-forward day, 23 real hours with no local 02:00.
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-04", nil, user, s.handleCalendar)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	spring := cellHTML(t, body, "2026-03-08")
	if strings.Contains(spring, ">02:00</span>") {
		t.Errorf("spring-forward column has a 02:00 label, which does not exist locally:\n%s", spring)
	}
	if got := strings.Count(spring, "hourgrid-mark"); got != 23 {
		t.Errorf("spring-forward column has %d hour labels, want 23", got)
	}
	// 03:00 is two real hours into the 23-hour day, so its label must sit at
	// 2/23 of the column, not the first day's 3/24.
	wantTop := `style="--top: ` + gridPercent(2.0/23.0*100) + `">03:00</span>`
	if !strings.Contains(spring, wantTop) {
		t.Errorf("spring-forward column 03:00 is not at its own line position %q:\n%s", wantTop, spring)
	}

	regular := cellHTML(t, body, "2026-03-02")
	if got := strings.Count(regular, "hourgrid-mark"); got != 24 {
		t.Errorf("24-hour column has %d hour labels, want 24", got)
	}
	if !strings.Contains(regular, ">02:00</span>") {
		t.Errorf("24-hour column is missing its 02:00 label:\n%s", regular)
	}
}

func TestCalendarHavanaMidnightlessWeekAndDayKeepTheirHourGrid(t *testing.T) {
	loc, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	s := calendarViewServer(t, "")
	user := calendarUser()
	user.Location = loc

	// The week Mon 2 – Sun 8 March 2026 crosses the midnight-less transition, so
	// it must still be seven columns with no repeated or missing day.
	week := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-04", nil, user, s.handleCalendar)
	if week.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", week.Code)
	}
	weekBody := week.Body.String()
	if got := strings.Count(weekBody, `class="hourgrid-day`); got != 7 {
		t.Errorf("DST week rendered %d day columns, want 7:\n%s", got, weekBody)
	}
	if !strings.Contains(weekBody, `data-date="2026-03-08"`) {
		t.Errorf("DST week is missing the 2026-03-08 column:\n%s", weekBody)
	}
	spring := cellHTML(t, weekBody, "2026-03-08")
	if !strings.Contains(spring, ">01:00</span>") || strings.Contains(spring, ">00:00</span>") {
		t.Errorf("DST week's transition column does not open at 01:00:\n%s", spring)
	}

	// A day view opened on the transition date keeps that date and its marks.
	day := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-08", nil, user, s.handleCalendar)
	if day.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", day.Code)
	}
	dayBody := day.Body.String()
	if !strings.Contains(dayBody, `data-date="2026-03-08"`) {
		t.Errorf("day view of the transition date rendered the wrong day:\n%s", dayBody)
	}
}

// retryPanel returns the markup of the form carrying the invite_retry marker,
// so a test reads the retry panel's own fields rather than one of the other
// forms on the page (the legend and the grid-save form also post hidden inputs).
func retryPanel(t *testing.T, body string) string {
	t.Helper()
	marker := strings.Index(body, `name="invite_retry"`)
	if marker < 0 {
		t.Fatalf("no invite retry panel in body:\n%s", body)
	}
	start := strings.LastIndex(body[:marker], "<form")
	end := strings.Index(body[marker:], "</form>")
	if start < 0 || end < 0 {
		t.Fatalf("invite retry panel is not a complete form:\n%s", body)
	}
	return body[start : marker+end]
}

// TestCalendarGridInviteRetryStaysInTheGrid proves a successful invitation
// retry submitted from the day grid re-renders that grid rather than the
// agenda. The retry is driven from the rendered panel's own hidden fields, so a
// panel that fails to carry its view/date context fails the test.
func TestCalendarGridInviteRetryStaysInTheGrid(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/s.ics",
		scheduledEventICS("s", "Planning", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	// A time change is a significant revision, so the save resends the
	// invitation (which fails), re-rendering the grid's retry panel.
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
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, ">Retry sending</button>") {
		t.Fatalf("failed invitation send did not render the retry panel:\n%s", body)
	}

	// Retry from the panel's own hidden fields only.
	sender.err = nil
	panel := retryPanel(t, body)
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {renderedHiddenInput(t, panel, "csrf_token")},
		"path":         {renderedHiddenInput(t, panel, "path")},
		"uid":          {renderedHiddenInput(t, panel, "uid")},
		"invite_retry": {"1"},
		"view":         {renderedHiddenInput(t, panel, "view")},
		"date":         {renderedHiddenInput(t, panel, "date")},
	}, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	retryBody := retry.Body.String()
	if !strings.Contains(retryBody, "Invitation sent.") {
		t.Fatalf("retry did not report success:\n%s", retryBody)
	}
	if !strings.Contains(retryBody, `class="calendar-hourgrid"`) {
		t.Errorf("successful grid retry dropped out of the hour grid:\n%s", retryBody)
	}
	if !strings.Contains(retryBody, `data-single-day="1"`) {
		t.Errorf("re-rendered grid lost its view context (the day view's single column):\n%s", retryBody)
	}
	if len(sender.msgs) != 1 {
		t.Errorf("retry sent %d messages, want 1", len(sender.msgs))
	}
}

// TestCalendarMonthInviteRetryStaysInTheMonth proves a successful invitation
// retry submitted from the month view returns to the month the form came from.
// The month grid has no Grid columns to read a date from, so the panel must
// carry the anchor itself; anchoring on "today" instead would silently move a
// retry out of a past month.
func TestCalendarMonthInviteRetryStaysInTheMonth(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	// A past month, so a retry that falls back to today is visibly wrong.
	anchor := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	fc.objects["/cal/work/m.ics"] = []calendar.Object{mustObject(t, "/cal/work/m.ics",
		scheduledEventICS("m", "Review", anchor, anchor.Add(time.Hour), ""))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	moved := anchor.Add(time.Hour)
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/m.ics"},
		"uid":        {"m"},
		"calendar":   {"/cal/work"},
		"title":      {"Review"},
		"timezone":   {"UTC"},
		"from":       {moved.Format("2006-01-02T15:04")},
		"to":         {moved.Add(time.Hour).Format("2006-01-02T15:04")},
		"attendees":  {"bob@example.net"},
		"organizer":  {"alice@example.org"},
		"view":       {"month"},
		"date":       {"2026-03-15"},
	}, calendarUser(), s.handleCalendarSave)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "March 2026") {
		t.Fatalf("save did not render the March 2026 month view:\n%s", body)
	}

	// Retry from the panel's own hidden fields only.
	sender.err = nil
	panel := retryPanel(t, body)
	retry := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token":   {renderedHiddenInput(t, panel, "csrf_token")},
		"path":         {renderedHiddenInput(t, panel, "path")},
		"uid":          {renderedHiddenInput(t, panel, "uid")},
		"invite_retry": {"1"},
		"view":         {renderedHiddenInput(t, panel, "view")},
		"date":         {renderedHiddenInput(t, panel, "date")},
	}, calendarUser(), s.handleCalendarSave)
	if retry.Code != http.StatusOK {
		t.Fatalf("retry status = %d, want 200\n%s", retry.Code, retry.Body.String())
	}
	if retryBody := retry.Body.String(); !strings.Contains(retryBody, "March 2026") {
		t.Errorf("successful month retry did not return to the month it came from:\n%s", retryBody)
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

// TestCalendarDayViewRendersHourGridBlocks proves a day view's event block is an
// anchor wrapping its whole box. That markup is the interaction: the browser
// focuses the block with Tab, opens the edit form with Enter or Space, and
// follows href on a press anywhere in the box — no script and no drag handler
// stands between the user and the form. The block used to be a div whose title
// alone was the link, with a drag script owning the pointer, and that split is
// what let a press on the box body do nothing at all.
func TestCalendarDayViewRendersHourGridBlocks(t *testing.T) {
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	s := calendarViewServer(t, icsEvent("m", "March Standup", start, start.Add(time.Hour), ""))
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=day&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()
	for _, want := range []string{
		`class="calendar-hourgrid"`,
		`<a class="grid-event`,
		`data-path="/cal/work/e.ics"`,
		`data-uid="m"`,
		`data-calendar="/cal/work"`,
		`data-timezone="UTC"`,
		`data-start="2026-03-15T09:00:00Z"`,
		`data-day-start="2026-03-15T00:00:00Z"`,
		`data-day-end="2026-03-16T00:00:00Z"`,
		// 09:00 is 9/24 down the day column.
		`--top: 37.5%`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("day hour grid missing %q:\n%s", want, body)
		}
	}

	block := ""
	if at := strings.Index(body, `class="grid-event`); at >= 0 {
		block = body[at:]
		if end := strings.Index(block, "</a>"); end >= 0 {
			block = block[:end]
		}
	}
	// The block's own href and hx-get are what a press anywhere in the box
	// follows, and its title is inert text inside it.
	for _, want := range []string{
		`href="/calendar/event?path=%2Fcal%2Fwork%2Fe.ics`,
		`hx-get="/calendar/event?path=%2Fcal%2Fwork%2Fe.ics`,
		`hx-target="#calendar"`,
		`<span class="title">March Standup</span>`,
	} {
		if !strings.Contains(block, want) {
			t.Errorf("day hour grid block missing %q:\n%s", want, block)
		}
	}
	// Neither drag nor its resize handle survives: not the handle element, not
	// the inner title link it used to shadow, and not the grid script or the
	// hidden save form a drag submitted through.
	for _, gone := range []string{
		`data-grid-resize`,
		`class="grid-resize"`,
		`<a class="title"`,
		`tabindex="0"`,
		`data-grid-save`,
		`src="/static/calendar-grid.js"`,
	} {
		if strings.Contains(body, gone) {
			t.Errorf("day hour grid still renders %q:\n%s", gone, body)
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

func TestCalendarGridShipsNoScript(t *testing.T) {
	// The block is a plain anchor, so the grid carries no script at all: nothing
	// to load, nothing to hydrate, and no second interaction model to disagree
	// with the anchor's own.
	if _, err := fs.ReadFile(squaresphere.Static(), "calendar-grid.js"); err == nil {
		t.Error("static/calendar-grid.js is still shipped; the grid's interaction is the block anchor")
	}
	s := calendarViewServer(t, "")
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-11", nil, calendarUser(), s.handleCalendar)
	if body := rec.Body.String(); strings.Contains(body, "calendar-grid.js") {
		t.Errorf("week view still loads a grid script:\n%s", body)
	}
}
