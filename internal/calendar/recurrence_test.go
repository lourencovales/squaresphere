package calendar

import (
	"errors"
	"testing"
	"time"
)

// calendarWith wraps a single VEVENT in a minimal VCALENDAR.
func calendarWith(vevent string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" + vevent + "END:VCALENDAR\r\n")
}

func mustParseOne(t *testing.T, ics string, calendar string) Event {
	t.Helper()
	events, err := Parse([]byte(ics), calendar)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	return events[0]
}

func TestExpandWeeklyAcrossDSTKeepsWallClock(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
SUMMARY:Standup
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=3
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	from := time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon)
	to := time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon)

	occs, err := Expand([]Event{ev}, from, to, lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3: %v", len(occs), occs)
	}
	// Lisbon springs forward on 2024-03-31: before it WET (UTC+0), after WEST (UTC+1).
	wantOffsets := []int{0, 3600, 3600}
	for i, occ := range occs {
		local := occ.Start.In(lisbon)
		if local.Hour() != 9 || local.Minute() != 0 {
			t.Errorf("occurrence %d local time = %s, want 09:00 in Europe/Lisbon", i, local)
		}
		if _, offset := occ.Start.Zone(); offset != wantOffsets[i] {
			t.Errorf("occurrence %d offset = %d, want %d", i, offset, wantOffsets[i])
		}
	}
}

func TestExpandUntilInLocalTime(t *testing.T) {
	// UNTIL has no trailing Z, so it is in DTSTART's timezone, not UTC.
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:until@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=DAILY;UNTIL=20240328T090000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	from := time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon)
	to := time.Date(2024, 4, 5, 0, 0, 0, 0, lisbon)

	occs, err := Expand([]Event{ev}, from, to, lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 4 {
		t.Fatalf("got %d occurrences, want 4 (25-28 March inclusive): %v", len(occs), occs)
	}
	last := occs[3].Start.In(lisbon)
	if last.Day() != 28 || last.Hour() != 9 {
		t.Errorf("last occurrence = %s, want 2024-03-28 09:00 local", last)
	}
}

func TestExpandCount(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:count@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=DAILY;COUNT=3
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 5, 1, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3", len(occs))
	}
}

func TestExpandExDateExcludesInstances(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:exdate@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=DAILY;COUNT=4
EXDATE;TZID=Europe/Lisbon:20240326T090000,20240327T090000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	if len(ev.ExDates) != 2 {
		t.Fatalf("parsed %d EXDATEs from a multi-value line, want 2", len(ev.ExDates))
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 5, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2 (25 and 28 March): %v", len(occs), occs)
	}
	if occs[0].Start.In(lisbon).Day() != 25 || occs[1].Start.In(lisbon).Day() != 28 {
		t.Errorf("occurrences on days %d, %d; want 25, 28", occs[0].Start.In(lisbon).Day(), occs[1].Start.In(lisbon).Day())
	}
}

func TestExpandRDateAddsInstances(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:rdate@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=2
RDATE;TZID=Europe/Lisbon:20240403T090000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	if len(ev.RDates) != 1 {
		t.Fatalf("parsed %d RDATEs, want 1", len(ev.RDates))
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3 (two Mondays + one RDATE): %v", len(occs), occs)
	}
	if day := occs[2].Start.In(lisbon).Day(); day != 3 {
		t.Errorf("RDATE occurrence day = %d, want 3 April", day)
	}
}

func TestExpandRDateOnlySeriesIncludesDTSTART(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:rdateonly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RDATE;TZID=Europe/Lisbon:20240403T090000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2 (DTSTART + RDATE): %v", len(occs), occs)
	}
}

func TestExpandAllDayRecurrenceKeepsDates(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:allday@example.com
DTSTAMP:20240301T120000Z
DTSTART;VALUE=DATE:20240325
DTEND;VALUE=DATE:20240326
SUMMARY:All-day standup
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=2
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	// A viewer far away must not shift an all-day event onto the wrong date.
	newYork := mustLocation(t, "America/New_York")
	from := time.Date(2024, 3, 24, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 4, 15, 0, 0, 0, 0, time.UTC)
	occs, err := Expand([]Event{ev}, from, to, newYork)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2", len(occs))
	}
	for i, occ := range occs {
		if !occ.AllDay {
			t.Errorf("occurrence %d AllDay = false, want true", i)
		}
		if occ.Start.Location() != time.UTC {
			t.Errorf("occurrence %d location = %v, want UTC (dates unchanged)", i, occ.Start.Location())
		}
	}
	if got := occs[0].Start.Format("2006-01-02"); got != "2024-03-25" {
		t.Errorf("first all-day date = %s, want 2024-03-25", got)
	}
	if got := occs[1].Start.Format("2006-01-02"); got != "2024-04-01" {
		t.Errorf("second all-day date = %s, want 2024-04-01", got)
	}
}

func TestExpandAppliesRecurrenceIDMoveOverride(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
SUMMARY:Standup
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=3
END:VEVENT
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240330T120000Z
RECURRENCE-ID;TZID=Europe/Lisbon:20240401T090000
DTSTART;TZID=Europe/Lisbon:20240401T110000
DTEND;TZID=Europe/Lisbon:20240401T113000
SUMMARY:Standup (moved)
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("got %d events (master + override), want 2", len(events))
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand(events,
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3 (no duplicate on 1 April): %v", len(occs), occs)
	}
	moved := occs[1].Start.In(lisbon)
	if moved.Day() != 1 || moved.Hour() != 11 {
		t.Errorf("occurrence 1 = %s, want 2024-04-01 11:00 local", moved)
	}
	if occs[1].Summary != "Standup (moved)" {
		t.Errorf("occurrence 1 Summary = %q, want the override's", occs[1].Summary)
	}
	if occs[0].Summary != "Standup" || occs[2].Summary != "Standup" {
		t.Errorf("unoverridden occurrences changed summary: %q, %q", occs[0].Summary, occs[2].Summary)
	}
}

func TestExpandCancelledOverrideIsDropped(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=3
END:VEVENT
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240330T120000Z
RECURRENCE-ID;TZID=Europe/Lisbon:20240401T090000
DTSTART;TZID=Europe/Lisbon:20240401T090000
DTEND;TZID=Europe/Lisbon:20240401T093000
STATUS:CANCELLED
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand(events,
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2 (1 April cancelled): %v", len(occs), occs)
	}
	for _, occ := range occs {
		if occ.Start.In(lisbon).Day() == 1 {
			t.Errorf("cancelled occurrence still present: %v", occ)
		}
	}
}

func TestExpandConvertsToViewerTimezone(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:meeting@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	newYork := mustLocation(t, "America/New_York")
	from := time.Date(2024, 3, 24, 0, 0, 0, 0, time.UTC)
	to := time.Date(2024, 3, 27, 0, 0, 0, 0, time.UTC)
	occs, err := Expand([]Event{ev}, from, to, newYork)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 1 {
		t.Fatalf("got %d occurrences, want 1", len(occs))
	}
	// 09:00 WET == 05:00 EDT.
	if h := occs[0].Start.In(newYork).Hour(); h != 5 {
		t.Errorf("viewer hour = %d, want 5", h)
	}
	if occs[0].TZID != "Europe/Lisbon" {
		t.Errorf("Occurrence.TZID = %q, want the authored zone", occs[0].TZID)
	}
	// The stored event is not rewritten.
	if ev.Start.Location().String() != "Europe/Lisbon" {
		t.Errorf("stored event location = %q, want Europe/Lisbon", ev.Start.Location())
	}
}

func TestExpandNonRecurring(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:single@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
SUMMARY:One-off
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 3, 27, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 1 {
		t.Fatalf("got %d occurrences, want 1", len(occs))
	}
	if !occs[0].RecurrenceID.IsZero() {
		t.Errorf("RecurrenceID = %s, want zero for a non-recurring event", occs[0].RecurrenceID)
	}
}

func TestExpandRecurringSetsRecurrenceID(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=2
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2", len(occs))
	}
	for i, occ := range occs {
		if occ.RecurrenceID.IsZero() {
			t.Errorf("occurrence %d has zero RecurrenceID, want the instance's original start", i)
		}
	}
	if !occs[0].RecurrenceID.Equal(occs[0].Start.In(lisbon)) {
		t.Errorf("RecurrenceID = %s, want %s", occs[0].RecurrenceID, occs[0].Start.In(lisbon))
	}
}

func TestExpandWindowOverlapIncludesSpanningEvent(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:long@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T080000
DTEND;TZID=Europe/Lisbon:20240325T180000
SUMMARY:Training day
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	lisbon := mustLocation(t, "Europe/Lisbon")
	// Window starts mid-event.
	occs, err := Expand([]Event{ev},
		time.Date(2024, 3, 25, 12, 0, 0, 0, lisbon),
		time.Date(2024, 3, 25, 23, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 1 {
		t.Fatalf("got %d occurrences, want 1 (event spans window start)", len(occs))
	}
}

func TestExpandRejectsInvertedWindow(t *testing.T) {
	ev := Event{UID: "x", Start: time.Now(), End: time.Now()}
	now := time.Now()
	if _, err := Expand([]Event{ev}, now, now.Add(-time.Hour), time.UTC); err == nil {
		t.Fatal("Expand succeeded with from after to, want error")
	}
}

// TestExpandOverrideMovedFromOutsideWindowIsIncluded proves that an override
// whose master instance falls outside the generated window is still expanded
// when the override moves it into the window.
func TestExpandOverrideMovedFromOutsideWindowIsIncluded(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=4
END:VEVENT
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240330T120000Z
RECURRENCE-ID;TZID=Europe/Lisbon:20240408T090000
DTSTART;TZID=Europe/Lisbon:20240402T150000
DTEND;TZID=Europe/Lisbon:20240402T160000
SUMMARY:Moved in
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	// A one-day window that contains neither the master's Monday instance nor
	// the overridden one, only the moved occurrence on Tuesday 2 April.
	occs, err := Expand(events,
		time.Date(2024, 4, 2, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 3, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 1 {
		t.Fatalf("got %d occurrences, want 1 (the moved override): %v", len(occs), occs)
	}
	if day := occs[0].Start.In(lisbon).Day(); day != 2 || occs[0].Start.In(lisbon).Hour() != 15 {
		t.Errorf("occurrence = %s, want 2024-04-02 15:00 local", occs[0].Start.In(lisbon))
	}
	if occs[0].Summary != "Moved in" {
		t.Errorf("Summary = %q, want the override's", occs[0].Summary)
	}
}

// TestExpandUTCZRecurrenceIDMatchesTZIDMaster proves a UTC-Z RECURRENCE-ID
// identifies the same instant as a master instance authored in a TZID, so the
// override is applied rather than duplicated.
func TestExpandUTCZRecurrenceIDMatchesTZIDMaster(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
SUMMARY:Standup
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=3
END:VEVENT
BEGIN:VEVENT
UID:weekly@example.com
DTSTAMP:20240330T120000Z
RECURRENCE-ID:20240401T080000Z
DTSTART;TZID=Europe/Lisbon:20240401T110000
DTEND;TZID=Europe/Lisbon:20240401T113000
SUMMARY:Standup (moved)
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	lisbon := mustLocation(t, "Europe/Lisbon")
	occs, err := Expand(events,
		time.Date(2024, 3, 24, 0, 0, 0, 0, lisbon),
		time.Date(2024, 4, 15, 0, 0, 0, 0, lisbon), lisbon)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 3 {
		t.Fatalf("got %d occurrences, want 3 (UTC RECURRENCE-ID matched): %v", len(occs), occs)
	}
	moved := occs[1]
	if moved.Start.In(lisbon).Day() != 1 || moved.Start.In(lisbon).Hour() != 11 {
		t.Errorf("occurrence 1 = %s, want 2024-04-01 11:00 local", moved.Start.In(lisbon))
	}
	if moved.Summary != "Standup (moved)" {
		t.Errorf("occurrence 1 Summary = %q, want the override's", moved.Summary)
	}
}

func TestExpandRefusesSeriesPastOccurrenceLimit(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:dense@example.com
DTSTAMP:20240301T120000Z
DTSTART:20240325T000000Z
DTEND:20240325T000100Z
SUMMARY:Dense
RRULE:FREQ=SECONDLY
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	from := time.Date(2024, 3, 25, 0, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour)
	_, err := Expand([]Event{ev}, from, to, time.UTC)
	if !errors.Is(err, ErrExpansionLimit) {
		t.Fatalf("Expand error = %v, want ErrExpansionLimit", err)
	}
}

func TestExpandRefusesSeriesSteppingPastScanLimitBeforeWindow(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:distant@example.com
DTSTAMP:20240301T120000Z
DTSTART:19700101T000000Z
DTEND:19700101T000100Z
SUMMARY:Distant
RRULE:FREQ=SECONDLY
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	from := time.Date(2024, 3, 25, 0, 0, 0, 0, time.UTC)
	to := from.Add(24 * time.Hour)
	_, err := Expand([]Event{ev}, from, to, time.UTC)
	if !errors.Is(err, ErrExpansionLimit) {
		t.Fatalf("Expand error = %v, want ErrExpansionLimit", err)
	}
}

func TestExpandAllowsSeriesAtOccurrenceLimit(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:atlimit@example.com
DTSTAMP:20240301T120000Z
DTSTART:20240101T090000Z
DTEND:20240101T093000Z
SUMMARY:Daily
RRULE:FREQ=DAILY;COUNT=1000
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	occs, err := Expand([]Event{ev},
		time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.UTC)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != maxExpandedOccurrences {
		t.Fatalf("got %d occurrences, want %d", len(occs), maxExpandedOccurrences)
	}
}

func TestParseCalendarWrapsEventAPI(t *testing.T) {
	events, err := Parse(calendarWith("BEGIN:VEVENT\r\nUID:helper@example.com\r\nDTSTAMP:20240301T120000Z\r\nDTSTART;TZID=Europe/Lisbon:20240325T090000\r\nDTEND;TZID=Europe/Lisbon:20240325T100000\r\nEND:VEVENT\r\n"), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 1 || events[0].UID != "helper@example.com" {
		t.Fatalf("unexpected events: %+v", events)
	}
}
