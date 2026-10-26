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

// TestAttendeeResponseRevisionRoundTrip proves the recorded response revision is
// written to and read back from the attendee's line, and that a missing record,
// an unknown attendee, or a nil calendar reports no record.
func TestAttendeeResponseRevisionRoundTrip(t *testing.T) {
	cal := decodeCalendar(t, []byte(delegatedICS))
	stamp := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	if _, _, ok := AttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com"); ok {
		t.Fatal("AttendeeResponseRevision reported a record before any was set")
	}
	SetAttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com", 2, stamp)
	seq, got, ok := AttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com")
	if !ok || seq != 2 || !got.Equal(stamp) {
		t.Fatalf("AttendeeResponseRevision = (%d, %s, %v), want (2, %s, true)", seq, got, ok, stamp)
	}
	if _, _, ok := AttendeeResponseRevision(cal, "delegated@example.com", "nobody@example.com"); ok {
		t.Error("AttendeeResponseRevision reported a record for an unknown attendee")
	}
	// A zero stamp is a no-op, and a nil calendar is safe.
	SetAttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com", 9, time.Time{})
	if seq, _, _ := AttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com"); seq != 2 {
		t.Errorf("a zero stamp overwrote the record (seq = %d)", seq)
	}
	SetAttendeeResponseRevision(nil, "x", "bob@example.com", 1, stamp)
}

// TestPendingCancelsRoundTrip pins the removal-CANCEL ledger: one property per
// removed address on the master VEVENT carrying the send identity the first
// attempt used (ticket 03), read back in order, cleared by an empty set, and
// dropped by a model rebuild so it never reaches the wire.
func TestPendingCancelsRoundTrip(t *testing.T) {
	cal := decodeCalendar(t, []byte(delegatedICS))
	if got := PendingCancels(cal, "delegated@example.com"); got != nil {
		t.Fatalf("PendingCancels on a fresh resource = %v, want nil", got)
	}
	SetPendingCancels(cal, "delegated@example.com", []PendingCancel{{
		Address:     "carol@example.com",
		Organizer:   "alice@example.com",
		OrganizerCN: "Alice",
	}, {Address: "dave@example.com"}})
	got := PendingCancels(cal, "delegated@example.com")
	if len(got) != 2 || got[0].Address != "carol@example.com" || got[1].Address != "dave@example.com" {
		t.Fatalf("PendingCancels = %v, want the two recorded addresses in order", got)
	}
	if got[0].Organizer != "alice@example.com" || got[0].OrganizerCN != "Alice" {
		t.Errorf("PendingCancels organizer = %q/%q, want alice@example.com/Alice", got[0].Organizer, got[0].OrganizerCN)
	}

	// A model rebuild must not carry the ledger into an outgoing iTIP message.
	events, err := ParseCalendar(cal, "")
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	comp, err := events[0].component()
	if err != nil {
		t.Fatalf("component: %v", err)
	}
	if comp.Props.Get(propPendingCancel) != nil {
		t.Error("a model rebuild carried the pending-CANCEL ledger; it must stay on the stored resource")
	}

	SetPendingCancels(cal, "delegated@example.com", nil)
	if got := PendingCancels(cal, "delegated@example.com"); got != nil {
		t.Errorf("PendingCancels after clear = %v, want nil", got)
	}
	// An unknown uid is a no-op rather than a panic.
	SetPendingCancels(cal, "other@example.com", []PendingCancel{{Address: "x@example.com"}})
	if got := PendingCancels(cal, "other@example.com"); got != nil {
		t.Errorf("PendingCancels for an unknown uid = %v, want nil", got)
	}

	// A ledger written by a v0.8 build carries only the address; it must still
	// read, as an entry with no recorded organizer.
	master := masterComponent(cal, "delegated@example.com")
	legacy := ical.NewProp(propPendingCancel)
	legacy.Value = "legacy@example.com"
	master.Props.Add(legacy)
	got = PendingCancels(cal, "delegated@example.com")
	if len(got) != 1 || got[0].Address != "legacy@example.com" || got[0].Organizer != "" {
		t.Errorf("v0.8 ledger read = %v, want [legacy@example.com] with no organizer", got)
	}
}

// TestEncodeITIPDropsPendingCancelLedgerForEveryMethod proves the stored
// removal-CANCEL ledger never reaches the wire on any iTIP method: a REQUEST, a
// CANCEL, and a REPLY encoded from a resource that carries it all drop the
// property, not only the retried CANCEL (ticket 04 review).
func TestEncodeITIPDropsPendingCancelLedgerForEveryMethod(t *testing.T) {
	for _, method := range []string{MethodRequest, MethodCancel, MethodReply} {
		t.Run(method, func(t *testing.T) {
			cal := decodeCalendar(t, []byte(delegatedICS))
			SetPendingCancels(cal, "delegated@example.com", []PendingCancel{{Address: "carol@example.com"}})
			events, err := ParseCalendar(cal, "")
			if err != nil {
				t.Fatalf("ParseCalendar: %v", err)
			}
			data, err := EncodeITIP(events, method, time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("EncodeITIP: %v", err)
			}
			for _, comp := range decodeCalendar(t, data).Children {
				if comp.Name != ical.CompEvent {
					continue
				}
				if prop := comp.Props.Get(propPendingCancel); prop != nil {
					t.Errorf("%s VEVENT leaked the pending-CANCEL ledger: %v", method, prop)
				}
			}
		})
	}
}

// TestReapplyAttendeeResponseRevisions proves a stored per-attendee reply ledger
// can be re-applied onto a rebuilt resource: the model rebuild drops the
// X-WEBMAIL-RESP-* parameters, so copying them back per cal-address is what
// keeps the ledger across an edit. An address no longer attending must not
// resurrect a stale entry.
func TestReapplyAttendeeResponseRevisions(t *testing.T) {
	stamp := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	prior := decodeCalendar(t, []byte(delegatedICS))
	SetAttendeeResponseRevision(prior, "delegated@example.com", "bob@example.com", 2, stamp)

	events, err := ParseCalendar(prior, "")
	if err != nil {
		t.Fatalf("ParseCalendar: %v", err)
	}
	data, err := Encode(events)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	rebuilt := decodeCalendar(t, data)
	if _, _, ok := AttendeeResponseRevision(rebuilt, "delegated@example.com", "bob@example.com"); ok {
		t.Fatal("the rebuilt component already carried the ledger; the test cannot prove a re-apply")
	}

	ReapplyAttendeeResponseRevisions(prior, rebuilt, "delegated@example.com")
	seq, got, ok := AttendeeResponseRevision(rebuilt, "delegated@example.com", "bob@example.com")
	if !ok || seq != 2 || !got.Equal(stamp) {
		t.Fatalf("re-applied revision = (%d, %s, %v), want (2, %s, true)", seq, got, ok, stamp)
	}

	// An attendee removed by the rebuild must not get its old entry back.
	withoutBob := decodeCalendar(t, []byte(delegatedICS))
	withoutBob.Children[0].Props.Del(ical.PropAttendee)
	ReapplyAttendeeResponseRevisions(prior, withoutBob, "delegated@example.com")
	if _, _, ok := AttendeeResponseRevision(withoutBob, "delegated@example.com", "bob@example.com"); ok {
		t.Error("a re-apply resurrected a ledger entry for an address that is no longer an attendee")
	}
	// A nil prior or an unknown uid is a no-op rather than a panic.
	ReapplyAttendeeResponseRevisions(nil, withoutBob, "delegated@example.com")
	ReapplyAttendeeResponseRevisions(prior, withoutBob, "other@example.com")
}

// TestEncodeITIPDropsReplyLedgerForEveryMethod proves the stored per-attendee
// reply ledger never reaches the wire on any iTIP method: a REQUEST, a CANCEL
// and a REPLY encoded from a resource that carries it all rebuild the ATTENDEE
// lines from the model and so drop the parameters.
func TestEncodeITIPDropsReplyLedgerForEveryMethod(t *testing.T) {
	for _, method := range []string{MethodRequest, MethodCancel, MethodReply} {
		t.Run(method, func(t *testing.T) {
			cal := decodeCalendar(t, []byte(delegatedICS))
			SetAttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com", 2,
				time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC))
			events, err := ParseCalendar(cal, "")
			if err != nil {
				t.Fatalf("ParseCalendar: %v", err)
			}
			data, err := EncodeITIP(events, method, time.Date(2026, time.May, 20, 12, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatalf("EncodeITIP: %v", err)
			}
			for _, comp := range decodeCalendar(t, data).Children {
				if comp.Name != ical.CompEvent {
					continue
				}
				for _, att := range comp.Props.Values(ical.PropAttendee) {
					if att.Params.Get(paramResponseSequence) != "" || att.Params.Get(paramResponseDTStamp) != "" {
						t.Errorf("%s VEVENT leaked the reply ledger on %s", method, att.Value)
					}
				}
			}
		})
	}
}

// TestReplySuperseded proves the per-attendee staleness rule: a reply answering
// an event revision older than the master is always stale, an attendee's own
// out-of-order reply is stale, but another attendee's first reply is not.
func TestReplySuperseded(t *testing.T) {
	stamp := func(s string) time.Time {
		t.Helper()
		ts, err := time.Parse(responseStampLayout, s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return ts
	}
	cal := decodeCalendar(t, []byte(delegatedICS))
	SetAttendeeResponseRevision(cal, "delegated@example.com", "bob@example.com", 2, stamp("20260601T120000Z"))

	tests := []struct {
		name      string
		address   string
		seq       int
		stamp     time.Time
		masterSeq int
		want      bool
	}{
		{"reply answering an older master revision", "bob@example.com", 1, stamp("20260601T130000Z"), 2, true},
		{"same attendee, older stamp", "bob@example.com", 2, stamp("20260601T110000Z"), 2, true},
		{"same attendee, newer stamp", "bob@example.com", 2, stamp("20260601T130000Z"), 2, false},
		{"same attendee, equal stamp", "bob@example.com", 2, stamp("20260601T120000Z"), 2, false},
		{"another attendee's first reply", "carol@example.com", 2, stamp("20260601T110000Z"), 2, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ReplySuperseded(cal, "delegated@example.com", tt.address, tt.seq, tt.stamp, tt.masterSeq); got != tt.want {
				t.Errorf("ReplySuperseded() = %v, want %v", got, tt.want)
			}
		})
	}
}
