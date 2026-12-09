package calendar

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-ical"
)

// productID identifies the encoder in the VCALENDAR PRODID property.
const productID = "-//git.assilvestrar.club//squaresphere//EN"

// Event is one VEVENT from a calendar resource. Times are kept in the location
// they were authored in: Start/End carry the resolved TZID location (or UTC),
// and TZID records the authored name verbatim. AllDay events use DATE values
// and their times are date midnights in UTC.
//
// An event with a non-zero RecurrenceID is an override: a single instance of a
// series, identified by the original start it replaces. The master event has a
// zero RecurrenceID and carries RRule/RDates/ExDates.
type Event struct {
	UID          string
	Summary      string
	Description  string
	Location     string
	Start        time.Time
	End          time.Time
	AllDay       bool
	Calendar     string
	TZID         string
	RRule        string
	RDates       []time.Time
	ExDates      []time.Time
	RecurrenceID time.Time
	// Status is the authored VEVENT STATUS ("CONFIRMED", "TENTATIVE",
	// "CANCELLED", or "" when unset). Cancelled is the only value that
	// affects expansion; the others are kept so a round-trip preserves the
	// authored state and a cancelled override can be un-cancelled by clearing
	// or replacing Status.
	Status ical.EventStatus

	// Organizer is the VEVENT ORGANIZER, or nil for a personal event with no
	// group scheduling. Attendees are the invitees, in the authored order.
	Organizer *Organizer
	Attendees []Attendee
	// Sequence is the VEVENT SEQUENCE revision number (0 for a new event).
	Sequence int
	// DTStamp is the VEVENT DTSTAMP, the revision's creation/modification time.
	// At equal SEQUENCE it breaks the newer-wins tie (RFC 5546 §2.1.5), and it
	// survives a parse/encode round-trip.
	DTStamp time.Time

	// Alarms holds the event's DISPLAY reminders parsed from its VALARM
	// children. They are not encoded from this model: alarms ride on the
	// preserved raw component, so a round-trip keeps them without the form
	// touching them.
	Alarms []Alarm

	// source retains the resource the event was parsed from so that
	// VTIMEZONE components (and unmodelled VEVENT properties) survive a
	// parse/encode round-trip. It is nil for a newly built event.
	source *ical.Calendar
	raw    *ical.Component
}

// Newer reports whether e obsoletes other as an iTIP revision: a higher
// SEQUENCE wins, and at equal SEQUENCE the later DTSTAMP wins (RFC 5546
// §2.1.5). It is false when the two revisions are equal, so a re-delivered
// identical revision does not count as an update.
func (e Event) Newer(other Event) bool {
	if e.Sequence != other.Sequence {
		return e.Sequence > other.Sequence
	}
	return e.DTStamp.After(other.DTStamp)
}

// Organizer is the VEVENT ORGANIZER (RFC 5545 §3.8.4.3). Address is a bare
// mailbox; component() encodes it as a mailto: cal-address.
//
// component() rebuilds the property from these fields, so an unmodelled
// parameter such as SENT-BY is dropped on re-encode rather than preserved from
// the parsed source (delegation is out of scope; design §6).
type Organizer struct {
	Address string // e.g. "alice@example.com"
	CN      string // display name, optional
}

// Attendee is one VEVENT ATTENDEE (RFC 5545 §3.8.4.1) with the parameters we
// surface. Zero values mean "use the RFC default", so component() omits the
// parameter; PartStat is always emitted.
//
// component() rebuilds each ATTENDEE property from these fields, so parameters
// it does not model — delegation (DELEGATED-FROM/DELEGATED-TO/SENT-BY), MEMBER,
// DIR, LANGUAGE — are dropped on re-encode rather than preserved from the parsed
// source. Delegation is out of scope for v1 (design §6); any future code that
// rewrites attendees (e.g. applying a REPLY) must merge those parameters if it
// needs to keep them.
type Attendee struct {
	Address  string // bare mailbox; encoded as mailto:
	CN       string // CN, optional
	Role     string // ROLE: CHAIR, REQ-PARTICIPANT (default), OPT-PARTICIPANT, NON-PARTICIPANT
	PartStat string // PARTSTAT: NEEDS-ACTION (default), ACCEPTED, DECLINED, TENTATIVE, DELEGATED
	RSVP     bool   // RSVP: default FALSE
	CUTYPE   string // CUTYPE: INDIVIDUAL (default), GROUP, RESOURCE, ROOM, UNKNOWN
}

// Alarm is one VALARM reminder parsed from an event. A relative trigger (the
// common case) sets Offset — the duration before the occurrence start, or
// before its end when RelatedEnd — while an absolute VALUE=DATE-TIME trigger
// sets At instead. Only ACTION:DISPLAY alarms are represented; others are
// ignored. Description is the reminder text, falling back to the event summary.
type Alarm struct {
	Description string
	Offset      time.Duration
	RelatedEnd  bool
	At          time.Time
}

// FireTime returns the instant the alarm fires for an occurrence spanning
// [start, end). A relative trigger is measured from the start, or from the end
// when RelatedEnd; an absolute trigger ignores the occurrence window.
func (a Alarm) FireTime(start, end time.Time) time.Time {
	if !a.At.IsZero() {
		return a.At
	}
	if a.RelatedEnd {
		return end.Add(a.Offset)
	}
	return start.Add(a.Offset)
}

// Occurrence is a single concrete instance of a series, ready for display.
// Start and End are in the viewer's location, except for all-day events, which
// keep their authored date midnights so the date is not shifted. RecurrenceID
// is the original start a caller would use to write an override; it is zero for
// a non-recurring event.
type Occurrence struct {
	UID          string
	Summary      string
	Description  string
	Location     string
	Calendar     string
	AllDay       bool
	TZID         string
	Start        time.Time
	End          time.Time
	RecurrenceID time.Time

	// Alarms are the reminders attached to this instance, with fire times in
	// the viewer's location. An override's own alarms replace the master's.
	Alarms []OccurrenceAlarm
}

// OccurrenceAlarm is an alarm resolved for one occurrence: the instant it fires
// (in the viewer's location) and the reminder text.
type OccurrenceAlarm struct {
	FireTime    time.Time
	Description string
}

// Cancelled reports whether the event is authored as STATUS:CANCELLED. A
// cancelled instance is dropped from expansion; clearing Status (or setting it
// to CONFIRMED/TENTATIVE) un-cancels it.
func (e Event) Cancelled() bool {
	return e.Status == ical.EventCancelled
}

// Parse decodes an iCalendar VCALENDAR and returns its VEVENTs in document
// order, tagging each with calendarName. Overrides (VEVENTs with a
// RECURRENCE-ID) are returned as separate events sharing the master's UID.
//
// Parsing is per-event resilient: a VCALENDAR that cannot be decoded is
// returned as a hard error, but a single unparseable VEVENT (for example an
// unknown TZID) is skipped and reported in the returned error while every
// other event is still returned. Callers should use the events even when the
// error is non-nil, so one odd event cannot hide the whole calendar.
func Parse(ics []byte, calendarName string) ([]Event, error) {
	cal, err := ical.NewDecoder(bytes.NewReader(ics)).Decode()
	if err != nil {
		return nil, fmt.Errorf("calendar: decode: %w", err)
	}
	return ParseCalendar(cal, calendarName)
}

// ParseCalendar is Parse for an already-decoded iCalendar calendar. As with
// Parse, per-event failures are collected into the returned error while the
// successfully parsed events are returned alongside it.
func ParseCalendar(cal *ical.Calendar, calendarName string) ([]Event, error) {
	var events []Event
	var problems []error
	for _, comp := range cal.Children {
		if comp.Name != ical.CompEvent {
			continue
		}
		ev, err := parseEvent(comp, calendarName)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		ev.source = cal
		events = append(events, ev)
	}
	if len(problems) > 0 {
		return events, errors.Join(problems...)
	}
	return events, nil
}

func parseEvent(comp *ical.Component, calendarName string) (Event, error) {
	ev := Event{
		Calendar: calendarName,
		raw:      comp,
	}
	props := comp.Props

	for _, field := range []struct {
		name string
		dst  *string
	}{
		{ical.PropUID, &ev.UID},
		{ical.PropSummary, &ev.Summary},
		{ical.PropDescription, &ev.Description},
		{ical.PropLocation, &ev.Location},
	} {
		value, err := props.Text(field.name)
		if err != nil {
			return Event{}, fmt.Errorf("calendar: VEVENT %q: %s: %w", ev.UID, field.name, err)
		}
		*field.dst = value
	}

	startProp := props.Get(ical.PropDateTimeStart)
	if startProp == nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: missing DTSTART", ev.UID)
	}
	allDay := startProp.ValueType() == ical.ValueDate
	start, tzid, err := parseDateTimeProp(startProp)
	if err != nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: DTSTART: %w", ev.UID, err)
	}
	ev.Start = start
	ev.AllDay = allDay
	ev.TZID = tzid

	end, err := parseEventEnd(comp, start, allDay)
	if err != nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: DTEND: %w", ev.UID, err)
	}
	ev.End = end

	// RRULE's value type is RECUR, not TEXT, so read it raw rather than via
	// Props.Text (which enforces a text value type).
	if prop := props.Get(ical.PropRecurrenceRule); prop != nil {
		ev.RRule = prop.Value
	}

	if ev.RDates, err = parseDateList(props, ical.PropRecurrenceDates, start.Location()); err != nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: RDATE: %w", ev.UID, err)
	}
	if ev.ExDates, err = parseDateList(props, ical.PropExceptionDates, start.Location()); err != nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: EXDATE: %w", ev.UID, err)
	}

	if idProp := props.Get(ical.PropRecurrenceID); idProp != nil {
		id, _, err := parseDateTimeProp(idProp)
		if err != nil {
			return Event{}, fmt.Errorf("calendar: VEVENT %q: RECURRENCE-ID: %w", ev.UID, err)
		}
		ev.RecurrenceID = id
	}

	status, err := props.Text(ical.PropStatus)
	if err != nil {
		return Event{}, fmt.Errorf("calendar: VEVENT %q: STATUS: %w", ev.UID, err)
	}
	ev.Status = ical.EventStatus(strings.ToUpper(status))

	if orgProp := props.Get(ical.PropOrganizer); orgProp != nil {
		ev.Organizer = &Organizer{
			Address: trimMailto(orgProp.Value),
			CN:      orgProp.Params.Get(ical.ParamCommonName),
		}
	}
	for _, attProp := range props.Values(ical.PropAttendee) {
		ev.Attendees = append(ev.Attendees, Attendee{
			Address:  trimMailto(attProp.Value),
			CN:       attProp.Params.Get(ical.ParamCommonName),
			Role:     attProp.Params.Get(ical.ParamRole),
			PartStat: attProp.Params.Get(ical.ParamParticipationStatus),
			RSVP:     strings.EqualFold(attProp.Params.Get(ical.ParamRSVP), "TRUE"),
			CUTYPE:   attProp.Params.Get(ical.ParamCalendarUserType),
		})
	}
	// A non-integer SEQUENCE is treated as 0 (the new-event value) rather than
	// failing the event: sequence is advisory revision metadata, not identity.
	if seqProp := props.Get(ical.PropSequence); seqProp != nil {
		if seq, err := seqProp.Int(); err == nil {
			ev.Sequence = seq
		}
	}
	// A malformed DTSTAMP is advisory like a malformed SEQUENCE: keep the zero
	// time rather than fail the event, so callers treat a missing stamp as unable
	// to prove staleness rather than as the oldest revision.
	if stampProp := props.Get(ical.PropDateTimeStamp); stampProp != nil {
		if stamp, _, err := parseDateTimeProp(stampProp); err == nil {
			ev.DTStamp = stamp.UTC()
		}
	}

	ev.Alarms = parseAlarms(comp, ev.Summary, start.Location())

	return ev, nil
}

// parseAlarms extracts the DISPLAY reminders from an event's VALARM children.
// A VALARM that is not a DISPLAY alarm, or whose trigger cannot be parsed, is
// skipped without failing the event, since RFC 5545 allows alarm kinds this
// webmail does not surface. summary is the fallback reminder text for an alarm
// with no DESCRIPTION, and loc resolves a floating absolute trigger.
func parseAlarms(comp *ical.Component, summary string, loc *time.Location) []Alarm {
	var alarms []Alarm
	for _, child := range comp.Children {
		if child.Name != ical.CompAlarm {
			continue
		}
		if alarm, ok := parseAlarm(child, summary, loc); ok {
			alarms = append(alarms, alarm)
		}
	}
	return alarms
}

// parseAlarm parses one VALARM. The bool is false when the alarm is not a
// DISPLAY reminder or its trigger cannot be read, so the caller skips it.
func parseAlarm(comp *ical.Component, summary string, loc *time.Location) (Alarm, bool) {
	action, err := comp.Props.Text(ical.PropAction)
	if err != nil || !strings.EqualFold(strings.TrimSpace(action), "DISPLAY") {
		return Alarm{}, false
	}
	trigger := comp.Props.Get(ical.PropTrigger)
	if trigger == nil {
		return Alarm{}, false
	}
	alarm := Alarm{Description: summary}
	if desc, err := comp.Props.Text(ical.PropDescription); err == nil && strings.TrimSpace(desc) != "" {
		alarm.Description = desc
	}
	if trigger.ValueType() == ical.ValueDateTime {
		at, err := trigger.DateTime(loc)
		if err != nil {
			return Alarm{}, false
		}
		alarm.At = at
		return alarm, true
	}
	offset, err := trigger.Duration()
	if err != nil {
		return Alarm{}, false
	}
	alarm.Offset = offset
	alarm.RelatedEnd = strings.EqualFold(trigger.Params.Get(ical.ParamRelated), "END")
	return alarm, true
}

// parseEventEnd resolves DTEND, falling back to DTSTART+DURATION, then to a
// one-day span for all-day events without an end.
func parseEventEnd(comp *ical.Component, start time.Time, allDay bool) (time.Time, error) {
	if endProp := comp.Props.Get(ical.PropDateTimeEnd); endProp != nil {
		end, _, err := parseDateTimeProp(endProp)
		if err != nil {
			return time.Time{}, err
		}
		return end, nil
	}
	if durProp := comp.Props.Get(ical.PropDuration); durProp != nil {
		dur, err := durProp.Duration()
		if err != nil {
			return time.Time{}, err
		}
		return start.Add(dur), nil
	}
	if allDay {
		return start.AddDate(0, 0, 1), nil
	}
	return start, nil
}

// parseDateTimeProp parses a single date-time/date property, resolving its TZID
// parameter. It returns the authored TZID alongside the value.
//
// A property with no TZID parameter is a floating time and is deliberately
// treated as UTC (see ResolveTimezone). A round-trip therefore re-emits it as
// an explicit UTC value rather than preserving its floating form.
func parseDateTimeProp(prop *ical.Prop) (time.Time, string, error) {
	tzid := prop.Params.Get(ical.PropTimezoneID)
	loc, err := ResolveTimezone(tzid)
	if err != nil {
		return time.Time{}, "", err
	}
	t, err := prop.DateTime(loc)
	if err != nil {
		return time.Time{}, "", err
	}
	return t, tzid, nil
}

// parseDateList parses every value of a possibly comma-separated RDATE/EXDATE
// property, expressed in defaultLoc when the property carries no TZID.
func parseDateList(props ical.Props, name string, defaultLoc *time.Location) ([]time.Time, error) {
	var out []time.Time
	for _, prop := range props.Values(name) {
		for value := range strings.SplitSeq(prop.Value, ",") {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			single := prop
			single.Value = value
			loc := defaultLoc
			if tzid := prop.Params.Get(ical.PropTimezoneID); tzid != "" {
				resolved, err := ResolveTimezone(tzid)
				if err != nil {
					return nil, err
				}
				loc = resolved
			}
			t, err := single.DateTime(loc)
			if err != nil {
				return nil, err
			}
			out = append(out, t)
		}
	}
	return out, nil
}

// Encode serialises events into an iCalendar VCALENDAR. A master and its
// overrides (sharing a UID) should be encoded together as one resource.
//
// Encode always builds a fresh VCALENDAR carrying only VERSION, PRODID, the
// VTIMEZONE components referenced by the events, and the VEVENTs themselves.
// Properties and components outside that model are deliberately dropped:
// CALSCALE and X-WR-CALNAME (calendar-level metadata the webmail does not
// edit), METHOD (this is stored calendar data, not an iTIP message), and
// non-VEVENT children such as VTODO, VJOURNAL and VFREEBUSY.
func Encode(events []Event) ([]byte, error) {
	return encodeEvents(events, "", time.Time{})
}

// EncodeITIP serialises events as an iTIP message: a fresh VCALENDAR that also
// carries CALSCALE and METHOD at the calendar level, and each VEVENT with a
// fresh DTSTAMP set to stamp (design §2.4, §4.2). METHOD must match the
// outgoing part's Content-Type method parameter (RFC 6047 §2.4). Referenced
// VTIMEZONEs are kept, as Encode keeps them.
func EncodeITIP(events []Event, method string, stamp time.Time) ([]byte, error) {
	if strings.TrimSpace(method) == "" {
		return nil, errors.New("calendar: iTIP encode requires a METHOD")
	}
	return encodeEvents(events, method, stamp)
}

// encodeEvents builds a VCALENDAR for events. A non-empty method sets the
// VCALENDAR-level METHOD and CALSCALE; a non-zero stamp overrides every
// VEVENT's DTSTAMP (the iTIP instance-creation time).
func encodeEvents(events []Event, method string, stamp time.Time) ([]byte, error) {
	if len(events) == 0 {
		return nil, errors.New("calendar: no events to encode")
	}
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, productID)
	if method != "" {
		cal.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
		cal.Props.SetText(ical.PropMethod, method)
	}

	seenTZID := map[string]bool{}
	for i := range events {
		for _, tz := range events[i].timezones() {
			tzid := tz.Props.Get(ical.PropTimezoneID)
			if tzid == nil || seenTZID[tzid.Value] {
				continue
			}
			seenTZID[tzid.Value] = true
			cal.Children = append(cal.Children, cloneComponent(tz))
		}
	}
	for i := range events {
		comp, err := events[i].component()
		if err != nil {
			return nil, err
		}
		if !stamp.IsZero() {
			comp.Props.SetDateTime(ical.PropDateTimeStamp, stamp.UTC())
		}
		cal.Children = append(cal.Children, comp)
	}

	var buf bytes.Buffer
	if err := ical.NewEncoder(&buf).Encode(cal); err != nil {
		return nil, fmt.Errorf("calendar: encode: %w", err)
	}
	return buf.Bytes(), nil
}

// Encode serialises a single event (a master or an override) on its own.
func (e Event) Encode() ([]byte, error) {
	return Encode([]Event{e})
}

// timezones returns the VTIMEZONE components of the resource this event came
// from, so they can be carried into an encoded calendar.
func (e Event) timezones() []*ical.Component {
	if e.source == nil {
		return nil
	}
	var out []*ical.Component
	for _, child := range e.source.Children {
		if child.Name == ical.CompTimezone {
			out = append(out, child)
		}
	}
	return out
}

// component builds the VEVENT to encode, starting from the parsed component so
// unmodelled properties survive, then overwriting the modelled ones.
func (e Event) component() (*ical.Component, error) {
	if e.UID == "" {
		return nil, errors.New("calendar: event has no UID")
	}
	var comp *ical.Component
	if e.raw != nil {
		comp = cloneComponent(e.raw)
	} else {
		comp = ical.NewComponent(ical.CompEvent)
	}
	props := comp.Props
	// The removal-CANCEL ledger rides on the stored resource only; a model rebuild
	// must never carry it into an outgoing iTIP message, so drop it here. The
	// server sets it on the encoded resource after Encode (putEventsPendingCancels).
	props.Del(propPendingCancel)

	props.SetText(ical.PropUID, e.UID)
	switch {
	case !e.DTStamp.IsZero():
		props.SetDateTime(ical.PropDateTimeStamp, e.DTStamp.UTC())
	case props.Get(ical.PropDateTimeStamp) == nil:
		props.SetDateTime(ical.PropDateTimeStamp, time.Now().UTC())
	}
	setOrDelText(props, ical.PropSummary, e.Summary)
	setOrDelText(props, ical.PropDescription, e.Description)
	setOrDelText(props, ical.PropLocation, e.Location)

	props.Set(dateTimeProp(ical.PropDateTimeStart, e.Start, e.AllDay))
	props.Set(dateTimeProp(ical.PropDateTimeEnd, e.End, e.AllDay))
	props.Del(ical.PropDuration)

	if e.RRule != "" {
		// RRULE is a RECUR value, not TEXT: assign it raw so its
		// separators are not escaped.
		prop := ical.NewProp(ical.PropRecurrenceRule)
		prop.Value = e.RRule
		props.Set(prop)
	} else {
		props.Del(ical.PropRecurrenceRule)
	}
	props.Del(ical.PropRecurrenceDates)
	for _, t := range e.RDates {
		props.Add(dateTimeProp(ical.PropRecurrenceDates, t, e.AllDay))
	}
	props.Del(ical.PropExceptionDates)
	for _, t := range e.ExDates {
		props.Add(dateTimeProp(ical.PropExceptionDates, t, e.AllDay))
	}

	if e.RecurrenceID.IsZero() {
		props.Del(ical.PropRecurrenceID)
	} else {
		props.Set(dateTimeProp(ical.PropRecurrenceID, e.RecurrenceID, e.AllDay))
	}

	setOrDelText(props, ical.PropStatus, string(e.Status))

	// The raw clone still carries the authored ORGANIZER/ATTENDEE/SEQUENCE
	// lines, so each modelled property must be replaced, not merged. Attendees
	// are deleted wholesale before re-adding so a no-op save neither duplicates
	// nor reorders them. Consequence: a parameter that lives only on the raw
	// ATTENDEE line (delegation, MEMBER, DIR, LANGUAGE, and this app's own
	// X-WEBMAIL-RESP-* reply ledger) is not carried by a model rebuild — which
	// is what keeps those advisory parameters off the wire, but would also drop
	// the reply ledger from a stored write. The server therefore re-applies the
	// stored ledger per cal-address after encoding a rebuild
	// (ReapplyAttendeeResponseRevisions), and the REPLY path re-merges it with
	// ApplyAttendeePartStat (ADR-0013 records the parameter drop).
	if e.Organizer == nil {
		props.Del(ical.PropOrganizer)
	} else {
		props.Set(organizerProp(*e.Organizer))
	}
	props.Del(ical.PropAttendee)
	for _, att := range e.Attendees {
		props.Add(attendeeProp(att))
	}
	if e.Sequence == 0 {
		props.Del(ical.PropSequence)
	} else {
		seqProp := ical.NewProp(ical.PropSequence)
		seqProp.Value = strconv.Itoa(e.Sequence)
		props.Set(seqProp)
	}

	return comp, nil
}

// trimMailto strips the mailto: scheme from a cal-address value so the model
// stores a bare mailbox regardless of the authored case.
func trimMailto(value string) string {
	const scheme = "mailto:"
	if len(value) >= len(scheme) && strings.EqualFold(value[:len(scheme)], scheme) {
		return value[len(scheme):]
	}
	return value
}

// safeParamValue removes the characters an iCalendar parameter value cannot
// carry. go-ical rejects CR/LF/NUL in property *values* but writes parameter
// values raw, so a CN built from a stored display name must be sanitized here or
// it can split the property line.
func safeParamValue(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == 0 {
			return -1
		}
		return r
	}, value)
}

// organizerProp encodes the organizer as a mailto: cal-address with an
// optional CN. Other parameters are not modelled and are not emitted.
func organizerProp(o Organizer) *ical.Prop {
	prop := ical.NewProp(ical.PropOrganizer)
	prop.Value = "mailto:" + o.Address
	if o.CN != "" {
		prop.Params.Set(ical.ParamCommonName, safeParamValue(o.CN))
	}
	return prop
}

// attendeeProp encodes one attendee as a mailto: cal-address. Parameters at
// their RFC default (ROLE=REQ-PARTICIPANT, RSVP=FALSE, CUTYPE=INDIVIDUAL) are
// omitted; PARTSTAT is always emitted, defaulting to NEEDS-ACTION.
func attendeeProp(a Attendee) *ical.Prop {
	prop := ical.NewProp(ical.PropAttendee)
	prop.Value = "mailto:" + a.Address
	if a.CN != "" {
		prop.Params.Set(ical.ParamCommonName, safeParamValue(a.CN))
	}
	if a.CUTYPE != "" && !strings.EqualFold(a.CUTYPE, "INDIVIDUAL") {
		prop.Params.Set(ical.ParamCalendarUserType, safeParamValue(a.CUTYPE))
	}
	if a.Role != "" && !strings.EqualFold(a.Role, "REQ-PARTICIPANT") {
		prop.Params.Set(ical.ParamRole, safeParamValue(a.Role))
	}
	partStat := a.PartStat
	if partStat == "" {
		partStat = "NEEDS-ACTION"
	}
	prop.Params.Set(ical.ParamParticipationStatus, safeParamValue(partStat))
	if a.RSVP {
		prop.Params.Set(ical.ParamRSVP, "TRUE")
	}
	return prop
}

func setOrDelText(props ical.Props, name, value string) {
	if value == "" {
		props.Del(name)
		return
	}
	props.SetText(name, value)
}

func dateTimeProp(name string, t time.Time, allDay bool) *ical.Prop {
	prop := ical.NewProp(name)
	if allDay {
		prop.SetDate(t)
	} else {
		prop.SetDateTime(t)
	}
	return prop
}

// cloneComponent deep-copies a component so an encoded resource never aliases
// the parsed source.
func cloneComponent(c *ical.Component) *ical.Component {
	if c == nil {
		return nil
	}
	out := &ical.Component{Name: c.Name, Props: make(ical.Props, len(c.Props))}
	for name, props := range c.Props {
		copied := make([]ical.Prop, len(props))
		for i, p := range props {
			np := ical.Prop{Name: p.Name, Value: p.Value, Params: make(ical.Params, len(p.Params))}
			for k, v := range p.Params {
				np.Params[k] = append([]string(nil), v...)
			}
			copied[i] = np
		}
		out.Props[name] = copied
	}
	for _, child := range c.Children {
		out.Children = append(out.Children, cloneComponent(child))
	}
	return out
}
