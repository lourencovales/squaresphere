package calendar

import (
	"testing"
	"time"
)

// alarmEventICS wraps one VEVENT body (properties and VALARM children) in a
// VCALENDAR so alarm fixtures stay readable.
func alarmEventICS(body string) string {
	return "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//test//EN\nBEGIN:VEVENT\n" + body + "END:VEVENT\nEND:VCALENDAR\n"
}

func TestParseAlarmRelativeTriggerFromStart(t *testing.T) {
	ics := alarmEventICS("UID:a\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT15M\nDESCRIPTION:Standup soon\nEND:VALARM\n")

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	if len(events[0].Alarms) != 1 {
		t.Fatalf("got %d alarms, want 1", len(events[0].Alarms))
	}
	alarm := events[0].Alarms[0]
	if alarm.Offset != -15*time.Minute || alarm.RelatedEnd {
		t.Errorf("Offset = %s (relatedEnd %v), want -15m from start", alarm.Offset, alarm.RelatedEnd)
	}
	if alarm.Description != "Standup soon" {
		t.Errorf("Description = %q", alarm.Description)
	}
	if alarm.At.IsZero() == false {
		t.Errorf("At = %s, want zero for a relative trigger", alarm.At)
	}
}

func TestParseAlarmRelativeTriggerRelatedEnd(t *testing.T) {
	ics := alarmEventICS("UID:a\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER;RELATED=END:-PT5M\nEND:VALARM\n")

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	alarm := events[0].Alarms[0]
	if alarm.Offset != -5*time.Minute || !alarm.RelatedEnd {
		t.Errorf("Offset = %s (relatedEnd %v), want -5m from end", alarm.Offset, alarm.RelatedEnd)
	}
	// With no DESCRIPTION the reminder text falls back to the summary.
	if alarm.Description != "Standup" {
		t.Errorf("Description = %q, want the summary fallback", alarm.Description)
	}
}

func TestParseAlarmAbsoluteTrigger(t *testing.T) {
	ics := alarmEventICS("UID:a\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER;VALUE=DATE-TIME:20240325T083000Z\nEND:VALARM\n")

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := time.Date(2024, 3, 25, 8, 30, 0, 0, time.UTC)
	alarm := events[0].Alarms[0]
	if !alarm.At.Equal(want) {
		t.Errorf("At = %s, want %s", alarm.At, want)
	}
	if alarm.Offset != 0 || alarm.RelatedEnd {
		t.Errorf("Offset = %s (relatedEnd %v), want zero for an absolute trigger", alarm.Offset, alarm.RelatedEnd)
	}
}

func TestParseAlarmNonDisplayIgnored(t *testing.T) {
	ics := alarmEventICS("UID:a\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\n" +
		"BEGIN:VALARM\nACTION:EMAIL\nTRIGGER:-PT15M\nDESCRIPTION:Emailed reminder\nEND:VALARM\n")

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(events[0].Alarms) != 0 {
		t.Errorf("got %d alarms, want none for a non-DISPLAY alarm", len(events[0].Alarms))
	}
}

func TestParseAlarmUnparseableTriggerSkipped(t *testing.T) {
	ics := alarmEventICS("UID:a\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:not-a-duration\nEND:VALARM\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT1H\nDESCRIPTION:Kept\nEND:VALARM\n")

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v (an unparseable trigger must not fail the event)", err)
	}
	if len(events[0].Alarms) != 1 || events[0].Alarms[0].Description != "Kept" {
		t.Errorf("Alarms = %+v, want only the parseable one", events[0].Alarms)
	}
}

func TestExpandAlarmOverrideReplacesMaster(t *testing.T) {
	ics := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//test//EN\n" +
		"BEGIN:VEVENT\nUID:series\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\nRRULE:FREQ=DAILY;COUNT=2\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT10M\nEND:VALARM\nEND:VEVENT\n" +
		"BEGIN:VEVENT\nUID:series\nRECURRENCE-ID:20240326T090000Z\nDTSTART:20240326T100000Z\nDTEND:20240326T103000Z\n" +
		"SUMMARY:Standup (moved)\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT5M\nDESCRIPTION:Later\nEND:VALARM\nEND:VEVENT\n" +
		"END:VCALENDAR\n"

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	occs, err := Expand(events,
		time.Date(2024, 3, 25, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 28, 0, 0, 0, 0, time.UTC),
		time.UTC)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2", len(occs))
	}
	first, second := occs[0], occs[1]
	if want := time.Date(2024, 3, 25, 8, 50, 0, 0, time.UTC); len(first.Alarms) != 1 || !first.Alarms[0].FireTime.Equal(want) {
		t.Errorf("master instance alarms = %+v, want one firing at %s", first.Alarms, want)
	}
	if want := time.Date(2024, 3, 26, 9, 55, 0, 0, time.UTC); len(second.Alarms) != 1 || !second.Alarms[0].FireTime.Equal(want) {
		t.Errorf("override instance alarms = %+v, want one firing at %s", second.Alarms, want)
	}
	if second.Alarms[0].Description != "Later" {
		t.Errorf("override description = %q", second.Alarms[0].Description)
	}
}

func TestExpandAlarmOverrideInheritsMaster(t *testing.T) {
	ics := "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//test//EN\n" +
		"BEGIN:VEVENT\nUID:series\nDTSTART:20240325T090000Z\nDTEND:20240325T093000Z\n" +
		"SUMMARY:Standup\nRRULE:FREQ=DAILY;COUNT=2\n" +
		"BEGIN:VALARM\nACTION:DISPLAY\nTRIGGER:-PT10M\nEND:VALARM\nEND:VEVENT\n" +
		"BEGIN:VEVENT\nUID:series\nRECURRENCE-ID:20240326T090000Z\nDTSTART:20240326T100000Z\nDTEND:20240326T103000Z\n" +
		"SUMMARY:Standup (moved)\nEND:VEVENT\n" +
		"END:VCALENDAR\n"

	events, err := Parse([]byte(ics), "work")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	occs, err := Expand(events,
		time.Date(2024, 3, 25, 0, 0, 0, 0, time.UTC),
		time.Date(2024, 3, 28, 0, 0, 0, 0, time.UTC),
		time.UTC)
	if err != nil {
		t.Fatalf("Expand: %v", err)
	}
	if len(occs) != 2 {
		t.Fatalf("got %d occurrences, want 2", len(occs))
	}
	second := occs[1]
	want := time.Date(2024, 3, 26, 9, 50, 0, 0, time.UTC)
	if len(second.Alarms) != 1 || !second.Alarms[0].FireTime.Equal(want) {
		t.Errorf("override without its own alarm = %+v, want the master's firing at %s", second.Alarms, want)
	}
}
