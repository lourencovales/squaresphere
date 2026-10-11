package calendar

import (
	"slices"
	"strings"
	"time"
)

// iTIP methods the webmail sends (RFC 5546 §1.4). REPLY (receive/RSVP) is out
// of scope for this ticket.
const (
	MethodRequest = "REQUEST"
	MethodCancel  = "CANCEL"
)

// RevisedSequence returns the SEQUENCE for next when it revises stored: stored's
// SEQUENCE incremented by one when the edit is significant under design §4.1,
// and otherwise stored's SEQUENCE unchanged. A caller that sends no mail keeps
// the stored value, so a cosmetic save never bumps SEQUENCE.
func RevisedSequence(stored, next Event) int {
	if significantChange(stored, next) {
		return stored.Sequence + 1
	}
	return stored.Sequence
}

// significantChange reports whether revising stored into next is significant
// under design §4.1: a change to a trigger property (DTSTART/DTEND/DURATION by
// way of Start/End/AllDay, RRULE, RDATE, EXDATE, STATUS), LOCATION, the
// organizer, or the attendee list. Cosmetic fields (SUMMARY, DESCRIPTION) are
// not significant.
func significantChange(stored, next Event) bool {
	if !stored.Start.Equal(next.Start) || !stored.End.Equal(next.End) || stored.AllDay != next.AllDay {
		return true
	}
	if stored.RRule != next.RRule {
		return true
	}
	if !equalTimeLists(stored.RDates, next.RDates) || !equalTimeLists(stored.ExDates, next.ExDates) {
		return true
	}
	if stored.Status != next.Status {
		return true
	}
	if stored.Location != next.Location {
		return true
	}
	if !equalOrganizer(stored.Organizer, next.Organizer) {
		return true
	}
	return !equalAttendees(stored.Attendees, next.Attendees)
}

// equalTimeLists reports whether two date-time lists are equal instant by
// instant, insensitive to the location each value carries.
func equalTimeLists(a, b []time.Time) bool {
	return slices.EqualFunc(a, b, func(x, y time.Time) bool { return x.Equal(y) })
}

// equalOrganizer compares organizers by address, case-insensitively. The CN is
// presentation only, so a change of display name is not a significant revision.
// A nil organizer differs from a non-nil one; two nil organizers are equal.
func equalOrganizer(a, b *Organizer) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return strings.EqualFold(strings.TrimSpace(a.Address), strings.TrimSpace(b.Address))
}

// equalAttendees reports whether two attendee lists are equal in order and in
// every surfaced parameter. Addresses compare case-insensitively.
func equalAttendees(a, b []Attendee) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if !strings.EqualFold(strings.TrimSpace(x.Address), strings.TrimSpace(y.Address)) ||
			x.CN != y.CN || x.Role != y.Role || x.PartStat != y.PartStat ||
			x.RSVP != y.RSVP || x.CUTYPE != y.CUTYPE {
			return false
		}
	}
	return true
}
