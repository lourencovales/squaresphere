package calendar

import (
	"errors"
	"fmt"
	"sort"
	"time"

	rrule "github.com/teambition/rrule-go"
)

// Expansion bounds. A recurrence rule is authored by whoever sent the
// invitation or wrote the calendar, so a dense rule (FREQ=SECONDLY, or one
// that starts decades before the window) must not be allowed to allocate or
// spin without limit when a view is rendered.
const (
	// maxExpandedOccurrences is the most instances one event series may
	// contribute to a single window. A daily event spans a month view at most
	// ~42 times, so this leaves ample headroom for legitimate series while
	// stopping a per-second rule after its first thousand instances.
	maxExpandedOccurrences = 1000
	// maxRecurrenceScan is the most instances the expander steps through while
	// looking for the window, counted from DTSTART. It bounds a rule that starts
	// long before the window and would otherwise be walked instance by instance
	// just to reach it; 100,000 covers a daily series for over two centuries.
	maxRecurrenceScan = 100_000
)

// ErrExpansionLimit reports that a recurrence rule produced more instances than
// the expansion bounds allow, so the series was refused instead of rendered.
var ErrExpansionLimit = errors.New("calendar: recurrence expansion exceeds the limit")

// Expand returns every occurrence of events that overlaps the window
// [from, to), with display times converted to the viewer's location. Events are
// grouped by UID: one master (zero RecurrenceID) plus any RECURRENCE-ID
// overrides. The window is applied against absolute instants, so it is
// unaffected by the authored timezone.
//
// Expand does not mutate events; a caller renders, and edits, from the returned
// Occurrence values and the original Event.
func Expand(events []Event, from, to time.Time, viewer *time.Location) ([]Occurrence, error) {
	if !from.Before(to) {
		return nil, fmt.Errorf("calendar: window start %s is not before end %s", from, to)
	}
	groups, order := groupByUID(events)

	var occs []Occurrence
	for _, uid := range order {
		master, overrides := splitMasterOverrides(groups[uid])
		if master == nil {
			// Overrides without a master: treat each as a standalone
			// instance so a dangling override is still visible.
			for _, ov := range overrides {
				if occ, ok := occurrenceFor(ov, ov.Alarms, ov.Start, ov.End, viewer, false, from, to); ok {
					occs = append(occs, occ)
				}
			}
			continue
		}
		groupOccs, err := expandGroup(uid, *master, overrides, from, to, viewer)
		if err != nil {
			return nil, err
		}
		occs = append(occs, groupOccs...)
	}

	sort.SliceStable(occs, func(i, j int) bool {
		if !occs[i].Start.Equal(occs[j].Start) {
			return occs[i].Start.Before(occs[j].Start)
		}
		return occs[i].UID < occs[j].UID
	})
	return occs, nil
}

func groupByUID(events []Event) (map[string][]Event, []string) {
	groups := make(map[string][]Event, len(events))
	var order []string
	for _, e := range events {
		if _, ok := groups[e.UID]; !ok {
			order = append(order, e.UID)
		}
		groups[e.UID] = append(groups[e.UID], e)
	}
	return groups, order
}

// splitMasterOverrides partitions a UID's events into the single master and its
// RECURRENCE-ID overrides.
func splitMasterOverrides(events []Event) (*Event, []Event) {
	var master *Event
	var overrides []Event
	for i := range events {
		if events[i].RecurrenceID.IsZero() && master == nil {
			master = &events[i]
			continue
		}
		overrides = append(overrides, events[i])
	}
	return master, overrides
}

func expandGroup(uid string, master Event, overrides []Event, from, to time.Time, viewer *time.Location) ([]Occurrence, error) {
	recurring := master.RRule != "" || len(master.RDates) > 0
	byRecurrenceID := make(map[int64]Event, len(overrides))
	for _, ov := range overrides {
		byRecurrenceID[ov.RecurrenceID.Unix()] = ov
	}

	// Instance starts of the master over the window (widened by the master's
	// duration so an occurrence that started before the window is still seen).
	var starts []time.Time
	duration := master.End.Sub(master.Start)
	if !recurring {
		starts = append(starts, master.Start)
	} else {
		set, err := master.recurrenceSet()
		if err != nil {
			return nil, fmt.Errorf("calendar: event %q: %w", uid, err)
		}
		starts, err = boundedBetween(set.Iterator(), from.Add(-duration), to)
		if err != nil {
			return nil, fmt.Errorf("calendar: event %q: %w", uid, err)
		}
	}

	consumed := make(map[int64]bool, len(overrides))
	var occs []Occurrence
	for _, start := range starts {
		key := start.Unix()
		if ov, ok := byRecurrenceID[key]; ok {
			consumed[key] = true
			if occ, ok := occurrenceFor(ov, instanceAlarms(ov, master), ov.Start, ov.End, viewer, true, from, to); ok {
				occs = append(occs, occ)
			}
			continue
		}
		occ, ok := occurrenceFor(master, master.Alarms, start, start.Add(duration), viewer, recurring, from, to)
		if !ok {
			continue
		}
		occs = append(occs, occ)
	}

	// Overrides whose master instance fell outside the generated window (for
	// example an occurrence moved from later in the series) still belong in the
	// window if they now fall inside it.
	for _, ov := range overrides {
		if consumed[ov.RecurrenceID.Unix()] {
			continue
		}
		if occ, ok := occurrenceFor(ov, instanceAlarms(ov, master), ov.Start, ov.End, viewer, true, from, to); ok {
			occs = append(occs, occ)
		}
	}

	return occs, nil
}

// boundedBetween collects the instances of a recurrence iterator in [after,
// before] — inclusively, like rrule's Between with inc=true — while refusing to
// expand past the bounds: more than maxExpandedOccurrences instances in the
// window, or more than maxRecurrenceScan instances stepped through from the
// start of the series. The iterator is consumed lazily, so a dense rule fails
// after the bound is reached rather than materializing every instance first.
func boundedBetween(next func() (time.Time, bool), after, before time.Time) ([]time.Time, error) {
	var out []time.Time
	scanned := 0
	for {
		v, ok := next()
		if !ok || v.After(before) {
			return out, nil
		}
		scanned++
		if scanned > maxRecurrenceScan {
			return nil, fmt.Errorf("%w: stepped through more than %d instances before the window", ErrExpansionLimit, maxRecurrenceScan)
		}
		if v.Before(after) {
			continue
		}
		out = append(out, v)
		if len(out) > maxExpandedOccurrences {
			return nil, fmt.Errorf("%w: more than %d instances in the window", ErrExpansionLimit, maxExpandedOccurrences)
		}
	}
}

// instanceAlarms returns the alarms a RECURRENCE-ID override carries for its
// instance: its own when it declares any, otherwise it inherits the master's.
func instanceAlarms(override, master Event) []Alarm {
	if len(override.Alarms) > 0 {
		return override.Alarms
	}
	return master.Alarms
}

// occurrenceFor builds the display occurrence for (event, start, end), with
// alarms resolved against the instance window. A cancelled instance produces no
// occurrence. The window check is an overlap test, so an event that begins
// before the window but ends inside it is kept.
func occurrenceFor(e Event, alarms []Alarm, start, end time.Time, viewer *time.Location, recurring bool, from, to time.Time) (Occurrence, bool) {
	if e.Cancelled() {
		return Occurrence{}, false
	}
	if !overlaps(start, end, from, to) {
		return Occurrence{}, false
	}
	displayStart, displayEnd := start, end
	if !e.AllDay {
		displayStart = ViewerTime(start, viewer)
		displayEnd = ViewerTime(end, viewer)
	}
	recurrenceID := e.RecurrenceID
	if recurrenceID.IsZero() && recurring {
		recurrenceID = start
	}
	return Occurrence{
		UID:          e.UID,
		Summary:      e.Summary,
		Description:  e.Description,
		Location:     e.Location,
		Calendar:     e.Calendar,
		AllDay:       e.AllDay,
		TZID:         e.TZID,
		Start:        displayStart,
		End:          displayEnd,
		RecurrenceID: recurrenceID,
		Alarms:       resolveAlarms(alarms, start, end, viewer),
	}, true
}

// resolveAlarms converts an occurrence's alarms into absolute fire times in the
// viewer's location.
func resolveAlarms(alarms []Alarm, start, end time.Time, viewer *time.Location) []OccurrenceAlarm {
	if len(alarms) == 0 {
		return nil
	}
	out := make([]OccurrenceAlarm, 0, len(alarms))
	for _, a := range alarms {
		out = append(out, OccurrenceAlarm{
			FireTime:    ViewerTime(a.FireTime(start, end), viewer),
			Description: a.Description,
		})
	}
	return out
}

// overlaps reports whether [start, end) intersects [from, to). A zero-length
// event is treated as a point in time.
func overlaps(start, end, from, to time.Time) bool {
	if !end.After(start) {
		return !start.Before(from) && start.Before(to)
	}
	return start.Before(to) && end.After(from)
}

// recurrenceSet builds the rrule.Set for a master event: its RRULE (if any),
// DTSTART, RDATEs and EXDATEs. The rule's UNTIL is parsed in DTSTART's location
// so a local-time UNTIL (no trailing Z) lands on the intended wall clock.
func (e Event) recurrenceSet() (*rrule.Set, error) {
	loc := e.Start.Location()
	var set rrule.Set
	set.DTStart(e.Start)
	if e.RRule != "" {
		opt, err := rrule.StrToROptionInLocation(e.RRule, loc)
		if err != nil {
			return nil, fmt.Errorf("parse RRULE %q: %w", e.RRule, err)
		}
		opt.Dtstart = e.Start
		rule, err := rrule.NewRRule(*opt)
		if err != nil {
			return nil, fmt.Errorf("build RRULE %q: %w", e.RRule, err)
		}
		set.RRule(rule)
	} else {
		// DTSTART is always the first instance of the set, even when the
		// series is defined only by RDATEs.
		set.RDate(e.Start)
	}
	for _, t := range e.RDates {
		set.RDate(t)
	}
	for _, t := range e.ExDates {
		set.ExDate(t)
	}
	return &set, nil
}
