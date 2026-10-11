package calendar

import (
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"
)

// delegatedICS is a stored event whose addressed attendee carries the
// unmodelled delegation/MEMBER/DIR/LANGUAGE parameters the model drops on a
// rebuild.
const delegatedICS = `BEGIN:VCALENDAR
VERSION:2.0
PRODID:-//test//EN
BEGIN:VEVENT
UID:delegated@example.com
DTSTAMP:20240301T120000Z
DTSTART:20240603T150000Z
DTEND:20240603T153000Z
SUMMARY:Project sync
ORGANIZER;CN=Alice:mailto:alice@example.com
ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION;DELEGATED-TO="mailto:carol@example.com";MEMBER="mailto:team@example.com";DIR="ldap://example.com/cn=Bob";LANGUAGE=en:mailto:bob@example.com
SEQUENCE:1
END:VEVENT
END:VCALENDAR
`

// TestApplyAttendeePartStatMergesUnmodelledParameters proves applying a reply
// updates the addressed attendee's PARTSTAT and CN while preserving the
// parameters the model does not carry, by cal-address.
func TestApplyAttendeePartStatMergesUnmodelledParameters(t *testing.T) {
	cal := decodeCalendar(t, []byte(delegatedICS))
	if !ApplyAttendeePartStat(cal, "delegated@example.com", "bob@example.com", "ACCEPTED", "Bob Renamed") {
		t.Fatal("ApplyAttendeePartStat = false, want true for the stored attendee")
	}
	var buf strings.Builder
	if err := ical.NewEncoder(&buf).Encode(cal); err != nil {
		t.Fatalf("encode: %v", err)
	}
	text := buf.String()
	for _, want := range []string{
		"PARTSTAT=ACCEPTED",
		`CN=Bob Renamed`,
		`DELEGATED-TO="mailto:carol@example.com"`,
		`MEMBER="mailto:team@example.com"`,
		`DIR="ldap://example.com/cn=Bob"`,
		`LANGUAGE=en`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("rewritten attendee lost %q:\n%s", want, text)
		}
	}
}

// TestApplyAttendeePartStatMissing proves an unknown uid or address is a no-op.
func TestApplyAttendeePartStatMissing(t *testing.T) {
	cal := decodeCalendar(t, []byte(delegatedICS))
	if ApplyAttendeePartStat(cal, "other@example.com", "bob@example.com", "ACCEPTED", "") {
		t.Error("ApplyAttendeePartStat matched the wrong uid")
	}
	if ApplyAttendeePartStat(cal, "delegated@example.com", "nobody@example.com", "ACCEPTED", "") {
		t.Error("ApplyAttendeePartStat matched an absent attendee")
	}
}

// TestApplyAttendeePartStatKeepsExistingCN proves a reply with no CN leaves the
// authored display name in place.
func TestApplyAttendeePartStatKeepsExistingCN(t *testing.T) {
	cal := decodeCalendar(t, []byte(delegatedICS))
	if !ApplyAttendeePartStat(cal, "delegated@example.com", "BOB@example.com", "DECLINED", "") {
		t.Fatal("ApplyAttendeePartStat = false, want true (address match is case-insensitive)")
	}
	vevent := cal.Children[0]
	att := vevent.Props.Get(ical.PropAttendee)
	if got := att.Params.Get(ical.ParamCommonName); got != "Bob" {
		t.Errorf("CN = %q, want the existing Bob", got)
	}
	if got := att.Params.Get(ical.ParamParticipationStatus); got != "DECLINED" {
		t.Errorf("PARTSTAT = %q, want DECLINED", got)
	}
}

// TestParseITIPReturnsMethodAndEvents proves ParseITIP round-trips the method
// EncodeITIP wrote alongside the VEVENT.
func TestParseITIPReturnsMethodAndEvents(t *testing.T) {
	data, err := EncodeITIP([]Event{itipEvent()}, MethodReply, time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("EncodeITIP: %v", err)
	}
	method, events, err := ParseITIP(data)
	if err != nil {
		t.Fatalf("ParseITIP: %v", err)
	}
	if method != MethodReply {
		t.Errorf("method = %q, want REPLY", method)
	}
	if len(events) != 1 || events[0].UID != itipEvent().UID {
		t.Fatalf("events = %+v, want the encoded event", events)
	}
}
