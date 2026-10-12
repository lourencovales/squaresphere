package calendar

import (
	"strconv"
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

// masterAttendee returns the ATTENDEE property of the master VEVENT named by uid
// whose cal-address equals address (case-insensitively), or nil when there is no
// such master or attendee.
func masterAttendee(cal *ical.Calendar, uid, address string) *ical.Prop {
	comp := masterComponent(cal, uid)
	if comp == nil {
		return nil
	}
	address = strings.TrimSpace(address)
	attendees := comp.Props[ical.PropAttendee]
	for i := range attendees {
		if strings.EqualFold(trimMailto(attendees[i].Value), address) {
			return &attendees[i]
		}
	}
	return nil
}

// masterComponent returns the master VEVENT (the one without a RECURRENCE-ID)
// named by uid, or nil when there is no such component.
func masterComponent(cal *ical.Calendar, uid string) *ical.Component {
	if cal == nil {
		return nil
	}
	for _, comp := range cal.Children {
		if comp.Name != ical.CompEvent || comp.Props.Get(ical.PropRecurrenceID) != nil {
			continue
		}
		if uidProp := comp.Props.Get(ical.PropUID); uidProp != nil && uidProp.Value == uid {
			return comp
		}
	}
	return nil
}

// The X- property this app writes on a stored VEVENT to remember the removal
// CANCELs the resource still owes. It names one removed attendee per property.
// Two X- parameters carry the send identity the first attempt used, so a retry
// after a clear-all (which leaves the master personal, with no ORGANIZER left to
// re-derive from) sends what the first attempt would have sent (ticket 03). They
// ride on the stored resource only: outgoing iTIP messages are built from the
// event model, whose rebuild drops them (see Event.component), so they never
// reach the wire.
const (
	propPendingCancel             = "X-WEBMAIL-CANCEL-PENDING"
	paramPendingCancelOrganizer   = "X-WEBMAIL-CANCEL-ORGANIZER"
	paramPendingCancelOrganizerCN = "X-WEBMAIL-CANCEL-ORGANIZER-CN"
)

// PendingCancel is one removal CANCEL the stored resource still owes: the
// removed attendee's cal-address together with the ORGANIZER/From identity the
// first attempt used. Organizer is the CANCEL's ORGANIZER cal-address and is
// empty when the first attempt's CANCEL carried none; OrganizerCN is its display
// name. The From identity is re-derived from Organizer on retry (organizerIdentity
// resolves the same send-as identity), so the address and CN are enough.
type PendingCancel struct {
	Address     string
	Organizer   string
	OrganizerCN string
}

// PendingCancels returns the removal CANCELs recorded on the master VEVENT named
// by uid as still owed, in the order they were written. A missing master or an
// empty ledger yields nil. A v0.8 ledger carries only the address, which decodes
// to an entry with an empty Organizer, so an old ledger still reads.
func PendingCancels(cal *ical.Calendar, uid string) []PendingCancel {
	comp := masterComponent(cal, uid)
	if comp == nil {
		return nil
	}
	props := comp.Props[propPendingCancel]
	if len(props) == 0 {
		return nil
	}
	out := make([]PendingCancel, 0, len(props))
	for _, prop := range props {
		if address := strings.TrimSpace(prop.Value); address != "" {
			out = append(out, PendingCancel{
				Address:     address,
				Organizer:   strings.TrimSpace(prop.Params.Get(paramPendingCancelOrganizer)),
				OrganizerCN: prop.Params.Get(paramPendingCancelOrganizerCN),
			})
		}
	}
	return out
}

// SetPendingCancels replaces the removal-CANCEL ledger on the master VEVENT
// named by uid with pending, so a retry re-derives exactly the CANCELs still
// owed. An empty set (or a missing master) clears the ledger.
func SetPendingCancels(cal *ical.Calendar, uid string, pending []PendingCancel) {
	comp := masterComponent(cal, uid)
	if comp == nil {
		return
	}
	comp.Props.Del(propPendingCancel)
	for _, entry := range pending {
		address := strings.TrimSpace(entry.Address)
		if address == "" {
			continue
		}
		prop := ical.NewProp(propPendingCancel)
		prop.Value = address
		if organizer := strings.TrimSpace(entry.Organizer); organizer != "" {
			prop.Params.Set(paramPendingCancelOrganizer, safeParamValue(organizer))
			if entry.OrganizerCN != "" {
				prop.Params.Set(paramPendingCancelOrganizerCN, safeParamValue(entry.OrganizerCN))
			}
		}
		comp.Props.Add(prop)
	}
}

// The X- parameters this app writes on an ATTENDEE line to remember the last
// REPLY it applied for that attendee. Namespaced and advisory, they ride on the
// line so no separate store is needed.
const (
	paramResponseSequence = "X-WEBMAIL-RESP-SEQ"
	paramResponseDTStamp  = "X-WEBMAIL-RESP-DTSTAMP"
)

// responseStampLayout is the iCalendar UTC DATE-TIME form for the recorded
// response stamp.
const responseStampLayout = "20060102T150405Z"

// AttendeeResponseRevision returns the SEQUENCE and DTSTAMP of the last REPLY
// this app applied for the attendee, recorded on the ATTENDEE line. ok is false
// when there is no master, no such attendee, or no recorded revision.
func AttendeeResponseRevision(cal *ical.Calendar, uid, address string) (int, time.Time, bool) {
	prop := masterAttendee(cal, uid, address)
	if prop == nil {
		return 0, time.Time{}, false
	}
	seqValue := prop.Params.Get(paramResponseSequence)
	stampValue := prop.Params.Get(paramResponseDTStamp)
	if seqValue == "" || stampValue == "" {
		return 0, time.Time{}, false
	}
	seq, err := strconv.Atoi(seqValue)
	if err != nil {
		return 0, time.Time{}, false
	}
	stamp, err := time.Parse(responseStampLayout, stampValue)
	if err != nil {
		return 0, time.Time{}, false
	}
	return seq, stamp, true
}

// SetAttendeeResponseRevision records the revision of the REPLY just applied for
// the attendee, so a later out-of-order reply from that attendee is rejected. A
// zero stamp or an absent master/attendee is a no-op.
func SetAttendeeResponseRevision(cal *ical.Calendar, uid, address string, seq int, stamp time.Time) {
	prop := masterAttendee(cal, uid, address)
	if prop == nil || stamp.IsZero() {
		return
	}
	if prop.Params == nil {
		prop.Params = ical.Params{}
	}
	prop.Params.Set(paramResponseSequence, strconv.Itoa(seq))
	prop.Params.Set(paramResponseDTStamp, stamp.UTC().Format(responseStampLayout))
}

// ReapplyAttendeeResponseRevisions copies the per-attendee reply ledger
// (X-WEBMAIL-RESP-SEQ / -DTSTAMP) recorded on prior's master VEVENT named by uid
// onto the matching ATTENDEE lines of cal. A write that rebuilds the resource
// from the event model drops those parameters (see Event.component), so the
// caller re-applies the stored ledger afterwards; without it a whole-event edit,
// an occurrence write, or the stored-copy rebuild in storeAttendeeResponse
// resets the ledger and a later out-of-order REPLY is applied instead of
// rejected (ADR-0013). Only addresses still present as
// attendees in cal receive a record, so a removed attendee's entry is dropped
// rather than resurrected.
func ReapplyAttendeeResponseRevisions(prior, cal *ical.Calendar, uid string) {
	dst := masterComponent(cal, uid)
	if dst == nil || prior == nil {
		return
	}
	for _, att := range dst.Props[ical.PropAttendee] {
		address := trimMailto(att.Value)
		seq, stamp, ok := AttendeeResponseRevision(prior, uid, address)
		if !ok {
			continue
		}
		SetAttendeeResponseRevision(cal, uid, address, seq, stamp)
	}
}

// ReplySuperseded reports whether an organizer-side REPLY for address at
// (seq, stamp) is an older revision that must be ignored: either it answers an
// event revision older than masterSeq, or it is out of order for the attendee's
// own last recorded response. The comparison is per attendee, so a delayed first
// reply from one attendee is never dropped because another attendee replied
// later. A missing stamp on either side cannot prove staleness.
func ReplySuperseded(cal *ical.Calendar, uid, address string, seq int, stamp time.Time, masterSeq int) bool {
	if seq < masterSeq {
		return true
	}
	recSeq, recStamp, ok := AttendeeResponseRevision(cal, uid, address)
	if !ok {
		return false
	}
	if recSeq != seq {
		return recSeq > seq
	}
	if recStamp.IsZero() || stamp.IsZero() {
		return false
	}
	return recStamp.After(stamp)
}
