package calendar

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-ical"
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

// TestParseSkipsUnknownTimezoneEventAndReports proves one unparseable VEVENT
// does not hide the rest of the calendar: the good event is returned and the
// bad one is surfaced in the error rather than failing the whole parse.
func TestParseSkipsUnknownTimezoneEventAndReports(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:weird-tz@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=W. Europe Standard Time:20240325T090000
DTEND;TZID=W. Europe Standard Time:20240325T100000
END:VEVENT
BEGIN:VEVENT
UID:good@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
SUMMARY:Good
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err == nil {
		t.Fatal("Parse succeeded, want the skipped event reported as an error")
	}
	if !strings.Contains(err.Error(), "unknown timezone") {
		t.Fatalf("error = %v, want it to mention unknown timezone", err)
	}
	if len(events) != 1 || events[0].UID != "good@example.com" {
		t.Fatalf("events = %+v, want only the parseable event", events)
	}
}

// TestParseDurationFallback proves DTEND is derived from DTSTART + DURATION
// when the event carries a DURATION instead of an explicit end.
func TestParseDurationFallback(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:duration@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DURATION:PT1H30M
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	wantEnd := ev.Start.Add(90 * time.Minute)
	if !ev.End.Equal(wantEnd) {
		t.Errorf("End = %s, want %s (DTSTART + DURATION)", ev.End, wantEnd)
	}
}

// TestStatusConfirmedRoundTrips proves an authored STATUS:CONFIRMED survives a
// parse/encode round-trip instead of being silently dropped.
func TestStatusConfirmedRoundTrips(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:confirmed@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240325T090000
DTEND;TZID=Europe/Lisbon:20240325T100000
STATUS:CONFIRMED
END:VEVENT
END:VCALENDAR
`
	ev := mustParseOne(t, ics, "work")
	if ev.Status != ical.EventConfirmed {
		t.Fatalf("Status = %q, want CONFIRMED", ev.Status)
	}
	if ev.Cancelled() {
		t.Fatal("Cancelled = true, want false for CONFIRMED")
	}
	encoded, err := ev.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(encoded), "STATUS:CONFIRMED") {
		t.Errorf("encoded event lost STATUS:CONFIRMED:\n%s", encoded)
	}
}

// TestUncancelsOverrideWhenStatusCleared proves a parsed STATUS:CANCELLED
// override can be un-cancelled: clearing Status drops the property rather than
// leaving the cloned raw component's STATUS:CANCELLED in place.
func TestUncancelsOverrideWhenStatusCleared(t *testing.T) {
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
	if len(events) != 2 {
		t.Fatalf("got %d events, want 2", len(events))
	}
	override := events[1]
	if !override.Cancelled() {
		t.Fatal("parsed override is not cancelled")
	}

	override.Status = ""
	encoded, err := override.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if strings.Contains(string(encoded), "STATUS:CANCELLED") {
		t.Errorf("encoded override kept STATUS:CANCELLED after clearing Status:\n%s", encoded)
	}
	again, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	if len(again) != 1 || again[0].Cancelled() {
		t.Fatalf("re-parsed override = %+v, want an uncancelled event", again)
	}
}

// TestRoundTripPreservesModelledAndUnmodelledFields parses, re-serialises and
// re-parses an event and checks that both modelled fields and properties we do
// not model (CATEGORIES) survive.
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
		t.Errorf("encoded iCalendar lost the modelled ORGANIZER:\n%s", text)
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

// TestEncodeStripsControlCharactersFromParameters checks that a display name
// carrying CR/LF/NUL cannot break out of an iCalendar parameter value. go-ical
// rejects those bytes in property values but writes parameter values raw, so the
// encoder must strip them before emitting CN.
func TestEncodeStripsControlCharactersFromParameters(t *testing.T) {
	start := time.Date(2026, time.June, 1, 15, 0, 0, 0, time.UTC)
	event := Event{
		UID:     "ctl@example.com",
		Summary: "Sync",
		Start:   start,
		End:     start.Add(30 * time.Minute),
		Organizer: &Organizer{
			Address: "alice@example.com",
			CN:      "Alice\r\nX-EVIL: injected",
		},
		Attendees: []Attendee{{
			Address:  "bob@example.net",
			CN:       "Bob\nBcc: attacker@example.org\x00",
			PartStat: "NEEDS-ACTION",
		}},
	}
	data, err := Encode([]Event{event})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	text := string(data)
	if strings.Contains(text, "\r\nX-EVIL") || strings.Contains(text, "\nBcc:") {
		t.Errorf("parameter value injected a property line:\n%s", text)
	}
	cal := decodeCalendar(t, data)
	vevent := cal.Children[0]
	if cn := vevent.Props.Get(ical.PropOrganizer).Params.Get(ical.ParamCommonName); strings.ContainsAny(cn, "\r\n\x00") {
		t.Errorf("ORGANIZER CN = %q, want control characters stripped", cn)
	}
	if cn := vevent.Props.Get(ical.PropAttendee).Params.Get(ical.ParamCommonName); strings.ContainsAny(cn, "\r\n\x00") {
		t.Errorf("ATTENDEE CN = %q, want control characters stripped", cn)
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

// groupInviteICS is a group-scheduled VEVENT: an organizer, two attendees with
// distinct parameter sets, and a sequence revision.
const groupInviteICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:sync@example.com
DTSTAMP:20240301T120000Z
DTSTART;TZID=Europe/Lisbon:20240603T150000
DTEND;TZID=Europe/Lisbon:20240603T153000
SUMMARY:Project sync
ORGANIZER;CN=Alice:mailto:alice@example.com
ATTENDEE;CN=Bob;ROLE=CHAIR;PARTSTAT=ACCEPTED;RSVP=TRUE:mailto:bob@example.com
ATTENDEE;CN=Carol;ROLE=OPT-PARTICIPANT;PARTSTAT=TENTATIVE;CUTYPE=ROOM:mailto:carol@example.com
SEQUENCE:2
END:VEVENT
END:VCALENDAR
`

// TestParsePopulatesOrganizerAttendeesSequence proves ORGANIZER, ATTENDEE and
// SEQUENCE become first-class event state with their parameters intact.
func TestParsePopulatesOrganizerAttendeesSequence(t *testing.T) {
	events, err := Parse([]byte(groupInviteICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := events[0]

	wantOrg := Organizer{Address: "alice@example.com", CN: "Alice"}
	if got.Organizer == nil || *got.Organizer != wantOrg {
		t.Errorf("Organizer = %+v, want %+v", got.Organizer, wantOrg)
	}
	wantAtt := []Attendee{
		{Address: "bob@example.com", CN: "Bob", Role: "CHAIR", PartStat: "ACCEPTED", RSVP: true},
		{Address: "carol@example.com", CN: "Carol", Role: "OPT-PARTICIPANT", PartStat: "TENTATIVE", CUTYPE: "ROOM"},
	}
	if !slices.Equal(got.Attendees, wantAtt) {
		t.Errorf("Attendees = %+v, want %+v", got.Attendees, wantAtt)
	}
	if got.Sequence != 2 {
		t.Errorf("Sequence = %d, want 2", got.Sequence)
	}
}

// TestRoundTripPreservesOrganizerAttendeesSequence re-serialises a group
// invite and checks every modelled parameter survives the round-trip.
func TestRoundTripPreservesOrganizerAttendeesSequence(t *testing.T) {
	events, err := Parse([]byte(groupInviteICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	encoded, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	text := string(encoded)
	for _, want := range []string{
		"ORGANIZER;CN=Alice:mailto:alice@example.com",
		"ATTENDEE;CN=Bob;PARTSTAT=ACCEPTED;ROLE=CHAIR;RSVP=TRUE:mailto:bob@example.com",
		"ATTENDEE;CN=Carol;CUTYPE=ROOM;PARTSTAT=TENTATIVE;ROLE=OPT-PARTICIPANT:mailto:carol@example.com",
		"SEQUENCE:2",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("encoded iCalendar missing %q:\n%s", want, text)
		}
	}

	again, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	got, want := again[0], events[0]
	if got.Organizer == nil || want.Organizer == nil || *got.Organizer != *want.Organizer {
		t.Errorf("Organizer round-trip = %+v, want %+v", got.Organizer, want.Organizer)
	}
	if !slices.Equal(got.Attendees, want.Attendees) {
		t.Errorf("Attendees round-trip = %+v, want %+v", got.Attendees, want.Attendees)
	}
	if got.Sequence != want.Sequence {
		t.Errorf("Sequence round-trip = %d, want %d", got.Sequence, want.Sequence)
	}
}

// TestEncodeOmitsEmptyOrganizerAttendeesSequence proves a personal event emits
// no empty ORGANIZER/ATTENDEE/SEQUENCE lines.
func TestEncodeOmitsEmptyOrganizerAttendeesSequence(t *testing.T) {
	ev := Event{
		UID:     "personal@example.com",
		Summary: "Personal",
		Start:   time.Date(2024, 6, 3, 15, 0, 0, 0, time.UTC),
		End:     time.Date(2024, 6, 3, 15, 30, 0, 0, time.UTC),
	}
	encoded, err := ev.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	for _, name := range []string{"ORGANIZER", "ATTENDEE", "SEQUENCE"} {
		if strings.Contains(string(encoded), name) {
			t.Errorf("encoded personal event unexpectedly contains %s:\n%s", name, encoded)
		}
	}
}

// TestEncodeAttendeeOmitsDefaultParameters proves an attendee's RFC-default
// parameters are not emitted, while PARTSTAT is always present (defaulting to
// NEEDS-ACTION when unset).
func TestEncodeAttendeeOmitsDefaultParameters(t *testing.T) {
	ev := Event{
		UID:       "defaults@example.com",
		Summary:   "Defaults",
		Start:     time.Date(2024, 6, 3, 15, 0, 0, 0, time.UTC),
		End:       time.Date(2024, 6, 3, 15, 30, 0, 0, time.UTC),
		Attendees: []Attendee{{Address: "dave@example.com"}},
	}
	encoded, err := ev.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if want := "ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:dave@example.com"; !strings.Contains(string(encoded), want) {
		t.Errorf("encoded attendee = missing %q:\n%s", want, encoded)
	}
	for _, param := range []string{"CN=", "ROLE=", "RSVP=", "CUTYPE="} {
		if strings.Contains(string(encoded), param) {
			t.Errorf("encoded attendee unexpectedly emits default parameter %q:\n%s", param, encoded)
		}
	}
}

// TestNonIntegerSequenceParsesAsZero proves a malformed SEQUENCE does not fail
// the event the way a missing DTSTART does.
func TestNonIntegerSequenceParsesAsZero(t *testing.T) {
	ics := `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:bad-seq@example.com
DTSTAMP:20240301T120000Z
DTSTART:20240603T150000Z
DTEND:20240603T153000Z
SUMMARY:Bad sequence
SEQUENCE:not-a-number
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v (a malformed SEQUENCE must not fail the event)", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if events[0].Sequence != 0 {
		t.Errorf("Sequence = %d, want 0", events[0].Sequence)
	}
}

// TestAttendeeOrderPreservedAndNotDuplicated proves re-encoding a parsed event
// keeps the authored attendee order and does not duplicate the cloned raw lines.
func TestAttendeeOrderPreservedAndNotDuplicated(t *testing.T) {
	events, err := Parse([]byte(groupInviteICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	encoded, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if n := strings.Count(string(encoded), "ATTENDEE"); n != 2 {
		t.Fatalf("encoded iCalendar has %d ATTENDEE lines, want 2:\n%s", n, encoded)
	}

	again, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	reencoded, err := Encode(again)
	if err != nil {
		t.Fatalf("re-Encode: %v", err)
	}
	if n := strings.Count(string(reencoded), "ATTENDEE"); n != 2 {
		t.Errorf("re-encoded iCalendar has %d ATTENDEE lines, want 2:\n%s", n, reencoded)
	}
	bob, carol := strings.Index(string(reencoded), "bob@example.com"), strings.Index(string(reencoded), "carol@example.com")
	if bob < 0 || carol < 0 || bob > carol {
		t.Errorf("attendee order not preserved (bob=%d, carol=%d):\n%s", bob, carol, reencoded)
	}
}

// TestMergeEditPreservesOrganizerAttendeesSequence mimics the ticket-01 merge
// path: a stored master keeps its raw component while a form-owned field is
// edited, so the unmodelled scheduling state must survive the save.
func TestMergeEditPreservesOrganizerAttendeesSequence(t *testing.T) {
	events, err := Parse([]byte(groupInviteICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	master := events[0]

	// The form owns Summary; everything else rides on the retained raw component.
	master.Summary = "Project sync (rescheduled)"

	encoded, err := Encode([]Event{master})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	again, err := Parse(encoded, "work")
	if err != nil {
		t.Fatalf("re-Parse: %v", err)
	}
	got := again[0]
	if got.Summary != "Project sync (rescheduled)" {
		t.Errorf("Summary = %q, want the edited value", got.Summary)
	}
	if got.Organizer == nil || *got.Organizer != (Organizer{Address: "alice@example.com", CN: "Alice"}) {
		t.Errorf("Organizer = %+v, want Alice", got.Organizer)
	}
	if !slices.Equal(got.Attendees, master.Attendees) {
		t.Errorf("Attendees = %+v, want %+v", got.Attendees, master.Attendees)
	}
	if got.Sequence != 2 {
		t.Errorf("Sequence = %d, want 2", got.Sequence)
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

// TestEventNewerRevision pins the RFC 5546 §2.1.5 obsoletion rule: the higher
// SEQUENCE wins, and at equal SEQUENCE the later DTSTAMP wins.
func TestEventNewerRevision(t *testing.T) {
	rev := func(seq int, stamp string) Event {
		t.Helper()
		ts, err := time.Parse("20060102T150405Z", stamp)
		if err != nil {
			t.Fatalf("parse stamp %q: %v", stamp, err)
		}
		return Event{UID: "u", Sequence: seq, DTStamp: ts}
	}
	tests := []struct {
		name string
		a, b Event
		want bool
	}{
		{"higher sequence wins", rev(2, "20240101T000000Z"), rev(1, "20250101T000000Z"), true},
		{"lower sequence loses", rev(1, "20250101T000000Z"), rev(2, "20240101T000000Z"), false},
		{"equal sequence, later stamp wins", rev(2, "20250101T000000Z"), rev(2, "20240101T000000Z"), true},
		{"equal sequence, earlier stamp loses", rev(2, "20240101T000000Z"), rev(2, "20250101T000000Z"), false},
		{"equal sequence, equal stamp is not newer", rev(2, "20240101T000000Z"), rev(2, "20240101T000000Z"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.Newer(tt.b); got != tt.want {
				t.Errorf("Newer() = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestDTStampRoundTrips proves the authored DTSTAMP is parsed into the model and
// re-encoded unchanged, so the stored revision keeps the stamp the tie-break
// compares against.
func TestDTStampRoundTrips(t *testing.T) {
	events, err := Parse([]byte(lisbonRoundTripICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("parsed %d events, want 1", len(events))
	}
	want, err := time.Parse("20060102T150405Z", "20240301T120000Z")
	if err != nil {
		t.Fatalf("parse stamp: %v", err)
	}
	if !events[0].DTStamp.Equal(want) {
		t.Fatalf("DTStamp = %s, want %s", events[0].DTStamp, want)
	}
	encoded, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(encoded), "DTSTAMP:20240301T120000Z") {
		t.Errorf("encoded iCalendar lost the authored DTSTAMP:\n%s", encoded)
	}
}
