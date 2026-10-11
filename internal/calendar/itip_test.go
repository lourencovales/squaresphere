package calendar

import (
	"bytes"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"
)

// itipEvent is a minimal group-scheduled event for the iTIP encode tests.
func itipEvent() Event {
	start := time.Date(2026, time.June, 1, 15, 0, 0, 0, time.UTC)
	return Event{
		UID:      "itip-encode@example.com",
		Summary:  "Project sync",
		Start:    start,
		End:      start.Add(30 * time.Minute),
		Sequence: 2,
		Organizer: &Organizer{
			Address: "alice@example.com",
			CN:      "Alice",
		},
		Attendees: []Attendee{{
			Address:  "bob@example.net",
			CN:       "Bob",
			RSVP:     true,
			PartStat: "NEEDS-ACTION",
		}},
	}
}

func decodeCalendar(t *testing.T, data []byte) *ical.Calendar {
	t.Helper()
	cal, err := ical.NewDecoder(bytes.NewReader(data)).Decode()
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, data)
	}
	return cal
}

func TestEncodeITIPSetsMethodCalscaleAndFreshDTSTAMP(t *testing.T) {
	stamp := time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC)
	data, err := EncodeITIP([]Event{itipEvent()}, MethodRequest, stamp)
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	cal := decodeCalendar(t, data)

	if got, err := cal.Props.Text(ical.PropMethod); err != nil || got != "REQUEST" {
		t.Errorf("METHOD = %q (err %v), want REQUEST", got, err)
	}
	if got, err := cal.Props.Text(ical.PropCalendarScale); err != nil || got != "GREGORIAN" {
		t.Errorf("CALSCALE = %q (err %v), want GREGORIAN", got, err)
	}

	vevent := cal.Children[0]
	dtstamp := vevent.Props.Get(ical.PropDateTimeStamp)
	if dtstamp == nil {
		t.Fatal("VEVENT has no DTSTAMP")
	}
	got, err := dtstamp.DateTime(time.UTC)
	if err != nil {
		t.Fatalf("DTSTAMP: %v", err)
	}
	if !got.Equal(stamp) {
		t.Errorf("DTSTAMP = %s, want the supplied fresh stamp %s", got, stamp)
	}
}

// TestEncodeITIPOverridesStoredDTSTAMP proves the outgoing copy gets the fresh
// stamp even when the event was parsed with its own DTSTAMP (which component()
// would otherwise preserve).
func TestEncodeITIPOverridesStoredDTSTAMP(t *testing.T) {
	events, err := Parse([]byte(lisbonRoundTripICS), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	stamp := time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC)
	data, err := EncodeITIP(events, MethodRequest, stamp)
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	vevent := decodeCalendar(t, data).Children[0]
	dtstamp, err := vevent.Props.Get(ical.PropDateTimeStamp).DateTime(time.UTC)
	if err != nil {
		t.Fatalf("DTSTAMP: %v", err)
	}
	if !dtstamp.Equal(stamp) {
		t.Errorf("DTSTAMP = %s, want the fresh stamp %s", dtstamp, stamp)
	}
}

// TestEncodeDropsMethod proves stored calendar data does not become an iTIP
// message: calendar.Encode must not emit a METHOD.
func TestEncodeDropsMethod(t *testing.T) {
	data, err := Encode([]Event{itipEvent()})
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if cal := decodeCalendar(t, data); cal.Props.Get(ical.PropMethod) != nil {
		t.Errorf("Encode emitted a METHOD: %s", data)
	}
}

func TestEncodeITIPRejectsEmptyMethod(t *testing.T) {
	if _, err := EncodeITIP([]Event{itipEvent()}, "", time.Now()); err == nil {
		t.Fatal("EncodeITIP with an empty method should fail")
	}
}

// TestEncodeITIPPreservesVTIMEZONE checks that the iTIP encode path keeps the
// VTIMEZONE components referenced by the events, like Encode does (design §6:
// any TZID used by DTSTART/DTEND requires the matching VTIMEZONE).
func TestEncodeITIPPreservesVTIMEZONE(t *testing.T) {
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
ORGANIZER:mailto:lead@example.com
ATTENDEE;PARTSTAT=NEEDS-ACTION:mailto:bob@example.net
END:VEVENT
END:VCALENDAR
`
	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	stamp := time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC)
	data, err := EncodeITIP(events, MethodRequest, stamp)
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "BEGIN:VTIMEZONE") || !strings.Contains(text, "TZNAME:WEST") {
		t.Errorf("iTIP encode lost the referenced VTIMEZONE:\n%s", text)
	}
	cal := decodeCalendar(t, data)
	var zones int
	for _, child := range cal.Children {
		if child.Name == ical.CompTimezone {
			zones++
		}
	}
	if zones != 1 {
		t.Errorf("iTIP calendar carries %d VTIMEZONEs, want 1", zones)
	}
}

func TestRevisedSequence(t *testing.T) {
	start := time.Date(2026, time.June, 1, 15, 0, 0, 0, time.UTC)
	stored := Event{
		UID:       "seq@example.com",
		Summary:   "Project sync",
		Location:  "Room 1",
		Start:     start,
		End:       start.Add(30 * time.Minute),
		Sequence:  1,
		Organizer: &Organizer{Address: "alice@example.com", CN: "Alice"},
		Attendees: []Attendee{{Address: "bob@example.net", PartStat: "NEEDS-ACTION", RSVP: true}},
	}

	cases := []struct {
		name string
		next func(Event) Event
		want int
	}{
		{"identical save keeps the sequence", func(e Event) Event { return e }, 1},
		{"summary-only change is cosmetic", func(e Event) Event { e.Summary = "Renamed"; return e }, 1},
		{"DTSTART change bumps", func(e Event) Event { e.Start = e.Start.Add(time.Hour); return e }, 2},
		{"DTEND change bumps", func(e Event) Event { e.End = e.End.Add(time.Hour); return e }, 2},
		{"RRULE change bumps", func(e Event) Event { e.RRule = "FREQ=WEEKLY"; return e }, 2},
		{"RDATE change bumps", func(e Event) Event { e.RDates = []time.Time{start.AddDate(0, 0, 1)}; return e }, 2},
		{"EXDATE change bumps", func(e Event) Event { e.ExDates = []time.Time{start.AddDate(0, 0, 2)}; return e }, 2},
		{"STATUS change bumps", func(e Event) Event { e.Status = ical.EventCancelled; return e }, 2},
		{"LOCATION change bumps", func(e Event) Event { e.Location = "Room 2"; return e }, 2},
		{"attendee added bumps", func(e Event) Event {
			e.Attendees = append(e.Attendees, Attendee{Address: "carol@example.net"})
			return e
		}, 2},
		{"attendee removed bumps", func(e Event) Event { e.Attendees = nil; return e }, 2},
		{"organizer change bumps", func(e Event) Event {
			e.Organizer = &Organizer{Address: "dave@example.com", CN: "Dave"}
			return e
		}, 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RevisedSequence(stored, tc.next(stored)); got != tc.want {
				t.Errorf("RevisedSequence = %d, want %d", got, tc.want)
			}
		})
	}
}
