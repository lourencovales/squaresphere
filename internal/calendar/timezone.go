// Package calendar implements the webmail's calendar domain: the event model,
// iCalendar parse/serialise, recurrence expansion and the timezone model.
//
// Time is never rewritten to UTC. An event keeps the location it was authored
// in (its TZID, or UTC); VTIMEZONE components are preserved on round-trip. The
// viewer's timezone is applied only when producing display values from Expand.
package calendar

import (
	"errors"
	"fmt"
	"time"

	// Embed the IANA tz database so TZID resolution does not depend on the
	// host's /usr/share/zoneinfo.
	_ "time/tzdata"
)

// ErrUnknownTimezone reports a TZID that is not an IANA zone name known to the
// embedded tz database (for example a Windows/Exchange zone name). Events with
// such a TZID cannot be resolved to an instant.
var ErrUnknownTimezone = errors.New("calendar: unknown timezone")

// ResolveTimezone maps an iCalendar TZID to a *time.Location. An empty TZID is
// UTC (a date-time with no TZID and no trailing Z is UTC by our convention).
// IANA names are served from the embedded tz database (time/tzdata), so this is
// independent of the host system.
func ResolveTimezone(tzid string) (*time.Location, error) {
	if tzid == "" {
		return time.UTC, nil
	}
	loc, err := time.LoadLocation(tzid)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownTimezone, tzid)
	}
	return loc, nil
}

// ViewerTime returns t expressed in the viewer's location. This is the display
// conversion; the stored event keeps its authored location.
func ViewerTime(t time.Time, viewer *time.Location) time.Time {
	if viewer == nil {
		return t
	}
	return t.In(viewer)
}
