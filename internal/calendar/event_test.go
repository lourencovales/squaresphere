package calendar

import (
	"strings"
	"testing"
	"time"
)

const lisbonRoundTripICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:standup@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T093000
SUMMARY:Daily standup
LOCATION:Room 1\, floor 2
DESCRIPTION:Line one\nLine two\, with comma
ORGANIZER:mailto:lead@example.com
CATEGORIES:Work,Team
RRULE:FREQ=WEEKLY;BYDAY=MO;COUNT=4
EXDATE;TZID=Europe/Lisbon:20240401T090000
END:VEVENT
END:VCALENDAR
`

func TestParsePopulatesEvent(t *testing.T) {
	events, err := Parse([]byte(lisbonRoundTripICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	got := events[0]

	if got.UID != "standup@example.com" {
		t.Errorf("UID = %q", got.UID)
	}
	if got.Summary != "Daily standup" {
		t.Errorf("Summary = %q", got.Summary)
	}
	if got.Location != "Room 1, floor 2" {
		t.Errorf("Location = %q", got.Location)
	}
	if got.Description != "Line one\nLine two, with comma" {
		t.Errorf("Description = %q", got.Description)
	}
	if got.Calendar != "work" {
		t.Errorf("Calendar = %q", got.Calendar)
	}
	if got.TZID != "Europe/Lisbon" {
		t.Errorf("TZID = %q", got.TZID)
	}
	if got.AllDay {
		t.Error("AllDay = true, want false")
	}
	if got.RRule != "FREQ=WEEKLY;BYDAY=MO;COUNT=4" {
		t.Errorf("RRule = %q", got.RRule)
	}

	wantStart := time.Date(2024, 3, 25, 9, 0, 0, 0, mustLocation(t, "Europe/Lisbon"))
	if !got.Start.Equal(wantStart) {
		t.Errorf("Start = %s, want %s", got.Start, wantStart)
	}
	if got.Start.Location().String() != "Europe/Lisbon" {
		t.Errorf("Start location = %q, want Europe/Lisbon (stored data must not be converted)", got.Start.Location())
	}
	wantEnd := wantStart.Add(30 * time.Minute)
	if !got.End.Equal(wantEnd) {
		t.Errorf("End = %s, want %s", got.End, wantEnd)
	}
	if len(got.ExDates) != 1 || !got.ExDates[0].Equal(time.Date(2024, 4, 1, 9, 0, 0, 0, mustLocation(t, "Europe/Lisbon"))) {
		t.Errorf("ExDates = %v", got.ExDates)
	}
}

func TestAllDayEventParsesAsDate(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:holiday@example.com
DTSTAMP:20240301T120000Z
DTSTART;VALUE=DATE:20240425
DTEND;VALUE=DATE:20240426
SUMMARY:Public holiday
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "personal")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := events[0]
	if !got.AllDay {
		t.Fatal("AllDay = false, want true")
	}
	if got.TZID != "" {
		t.Errorf("TZID = %q, want empty for all-day", got.TZID)
	}
	wantStart := time.Date(2024, 4, 25, 0, 0, 0, 0, time.UTC)
	if !got.Start.Equal(wantStart) {
		t.Errorf("Start = %s, want %s", got.Start, wantStart)
	}
	if !got.End.Equal(time.Date(2024, 4, 26, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("End = %s, want 2024-04-26", got.End)
	}
}

func TestParseRejectsMissingDTSTART(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:no-start@example.com
DTSTAMP:20240301T120000Z
SUMMARY:No start
END:VEVENT
END:VCALENDAR
`
	if _, err := Parse([]byte(ics), "work"); err == nil {
		t.Fatal("Parse succeeded, want error for missing DTSTART")
	}
}

func TestParseRejectsUnknownTimezone(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weird-tz@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=W. Europe Standard Time:20240325T090000
DTEND;TZID=W. Europe Standard Time:20240325T100000
END:VEVENT
END:VCALENDAR
`
	_, err := Parse([]byte(ics), "work")
	if err == nil {
		t.Fatal("Parse succeeded, want unknown-timezone error")
	}
	if !strings.Contains(err.Error(), "unknown timezone") {
		t.Fatalf("error = %v, want it to mention unknown timezone", err)
	}
}

// TestRoundTripPreservesModelledAndUnmodelledFields parses, re-serialises and
// re-parses an event and checks that both modelled fields and properties we do
// not model (ORGANIZER, CATEGORIES) survive.
func TestRoundTripPreservesModelledAndUnmodelledFields(t *testing.T) {
	events, err := Parse([]byte(lisbonRoundTripICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	encoded, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	text := string(encoded)
	if !strings.Contains(text, "TZID=Europe/Lisbon") {
		t.Errorf("encoded iCalendar lost the authored TZID:\n%s", text)
	}
	if !strings.Contains(text, "ORGANIZER:mailto:lead@example.com") {
		t.Errorf("encoded iCalendar lost the unmodelled ORGANIZER:\n%s", text)
	}
	if !strings.Contains(text, "CATEGORIES:Work,Team") {
		t.Errorf("encoded iCalendar lost the unmodelled CATEGORIES:\n%s", text)
	}

	again, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if len(again) != 1 {
		t.Fatalf("got %d events after round-trip, want 1", len(again))
	}
	got, want := again[0], events[0]
	if got.UID != want.UID || got.Summary != want.Summary || got.Description != want.Description {
		t.Errorf("round-trip fields differ: got %+v want %+v", got, want)
	}
	if !got.Start.Equal(want.Start) || !got.End.Equal(want.End) {
		t.Errorf("round-trip times differ: got %s..%s want %s..%s", got.Start, got.End, want.Start, want.End)
	}
	if got.TZID != want.TZID || got.AllDay != want.AllDay || got.RRule != want.RRule {
		t.Errorf("round-trip identity differs: got %+v want %+v", got, want)
	}
	if len(got.ExDates) != 1 || !got.ExDates[0].Equal(want.ExDates[0]) {
		t.Errorf("round-trip ExDates differ: got %v want %v", got.ExDates, want.ExDates)
	}
}

func TestEncodeNewEvent(t *testing.T) {
	loc := mustLocation(t, "Europe/Lisbon")
	ev := Event{
		UID:      "new@example.com",
		Summary:  "New event",
		Start:    time.Date(2024, 5, 1, 14, 0, 0, 0, loc),
		End:      time.Date(2024, 5, 1, 15, 0, 0, 0, loc),
		TZID:     "Europe/Lisbon",
		Calendar: "work",
	}
	encoded, err := ev.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	events, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	got := events[0]
	if got.UID != ev.UID || got.Summary != ev.Summary || !got.Start.Equal(ev.Start) || !got.End.Equal(ev.End) {
		t.Errorf("new event round-trip = %+v, want %+v", got, ev)
	}
	if got.TZID != "Europe/Lisbon" {
		t.Errorf("TZID = %q, want Europe/Lisbon", got.TZID)
	}
}

func TestEncodeEmptyIsError(t *testing.T) {
	if _, err := Encode(nil); err == nil {
		t.Fatal("Encode(nil) succeeded, want error")
	}
}

// TestRoundTripPreservesVTIMEZONE checks that an authored VTIMEZONE component
// survives parse/encode even though IANA TZIDs are resolved from time/tzdata.
func TestRoundTripPreservesVTIMEZONE(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VTIMEZONE
TZID:Europe/Lisbon
BEGIN:STANDARD
DTSTART:19701025T020000
TZOFFSETFROM:+0100
TZOFFSETTO:+0000
TZNAME:WET
RRULE:FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU
END:STANDARD
BEGIN:DAYLIGHT
DTSTART:19700329T010000
TZOFFSETFROM:+0000
TZOFFSETTO:+0100
TZNAME:WEST
RRULE:FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU
END:DAYLIGHT
END:VTIMEZONE
BEGIN:VEVENT
UID:tz@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	encoded, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	text := string(encoded)
	if !strings.Contains(text, "BEGIN:VTIMEZONE") || !strings.Contains(text, "TZNAME:WEST") {
		t.Errorf("encoded iCalendar lost the authored VTIMEZONE:\n%s", text)
	}
	if _, err := Parse(encoded, "work"); err != nil {
		t.Errorf("re-Parse with preserved VTIMEZONE: %v", err)
	}
}

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return loc
}
