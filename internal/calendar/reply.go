package calendar

import (
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// ApplyAttendeePartStat rewrites the master VEVENT named by uid so the attendee
// whose mailto cal-address equals address carries partStat (and, when cn is
// non-empty, that CN). The rewrite happens on the raw component in place, so
// every ATTENDEE parameter the model does not carry — the delegation trio
// (DELEGATED-FROM/DELEGATED-TO/SENT-BY), MEMBER, DIR, LANGUAGE — survives
// instead of being dropped by the rebuild path (design §6; ticket-06 review
// note). It returns false when no master with that uid carries the attendee.
func ApplyAttendeePartStat(cal *ical.Calendar, uid, address, partStat, cn string) bool {
	if cal == nil {
		return false
	}
	address = strings.TrimSpace(address)
	for _, comp := range cal.Children {
		if comp.Name != ical.CompEvent || comp.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		uidProp := comp.Props.Get(ical.PropUID)
		if uidProp == nil || uidProp.Value != uid {
			continue
		}
		attendees := comp.Props[ical.PropAttendee]
		for i := range attendees {
			if !strings.EqualFold(trimMailto(attendees[i].Value), address) {
				continue
			}
			if attendees[i].Params == nil {
				attendees[i].Params = ical.Params{}
			}
			attendees[i].Params.Set(ical.ParamParticipationStatus, partStat)
			if cn != "" {
				attendees[i].Params.Set(ical.ParamCommonName, safeParamValue(cn))
			}
			return true
		}
		return false
	}
	return false
}

// SetMasterDTStamp sets the DTSTAMP of the master VEVENT named by uid, so the
// stored copy records the revision last applied to it and the next same-SEQUENCE
// reply can be compared against it. A zero stamp or an absent master is a no-op.
func SetMasterDTStamp(cal *ical.Calendar, uid string, stamp time.Time) {
	if cal == nil || stamp.IsZero() {
		return
	}
	for _, comp := range cal.Children {
		if comp.Name != ical.CompEvent || comp.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		uidProp := comp.Props.Get(ical.PropUID)
		if uidProp == nil || uidProp.Value != uid {
			continue
		}
		comp.Props.SetDateTime(ical.PropDateTimeStamp, stamp.UTC())
		return
	}
}
