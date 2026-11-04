package server

import (
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
)

// TestMailMessageSizeLabel pins the list's size column: binary units, one
// decimal above a kilobyte, and a plain byte count below it.
func TestMailMessageSizeLabel(t *testing.T) {
	cases := map[int64]string{
		0:       "0 B",
		1023:    "1023 B",
		1024:    "1.0 KB",
		1536:    "1.5 KB",
		1 << 20: "1.0 MB",
		1 << 30: "1.0 GB",
	}
	for size, want := range cases {
		if got := (MailMessage{Size: size}).SizeLabel(); got != want {
			t.Errorf("size %d: SizeLabel = %q, want %q", size, got, want)
		}
	}
}

// TestLastPathSegment pins the collection-path helper the calendar uses to name
// a calendar it did not discover: trailing slashes are ignored, and a path with
// no segment keeps what it has.
func TestLastPathSegment(t *testing.T) {
	cases := map[string]string{
		"/cal/work":    "work",
		"/cal/work/":   "work",
		"/cal//deep/x": "x",
		"work":         "work",
		"":             "",
		"/":            "",
	}
	for path, want := range cases {
		if got := lastPathSegment(path); got != want {
			t.Errorf("lastPathSegment(%q) = %q, want %q", path, got, want)
		}
	}
}

// TestCalendarNameForPath pins the legend lookup: a discovered calendar keeps
// its display name, and an undiscovered collection yields nothing so the caller
// can fall back rather than inventing a name here.
func TestCalendarNameForPath(t *testing.T) {
	calendars := []calendarLegend{
		{Path: "/cal/work", Name: "Work"},
		{Path: "/cal/home", Name: "Personal"},
	}
	if got := calendarNameForPath(calendars, "/cal/work"); got != "Work" {
		t.Errorf("discovered calendar name = %q, want Work", got)
	}
	if got := calendarNameForPath(calendars, "/cal/other"); got != "" {
		t.Errorf("undiscovered calendar name = %q, want empty", got)
	}
}

// TestDisplayCalendarNameFallsBack pins the legend's naming order: the stored
// name, else the last path segment, else a numbered label — never a blank row.
func TestDisplayCalendarNameFallsBack(t *testing.T) {
	named := calendar.Calendar{Path: "/cal/work", Name: "Work"}
	if got := displayCalendarName(named, 0); got != "Work" {
		t.Errorf("named calendar = %q, want Work", got)
	}
	pathOnly := calendar.Calendar{Path: "/cal/team/"}
	if got := displayCalendarName(pathOnly, 1); got != "team" {
		t.Errorf("path-only calendar = %q, want team", got)
	}
	unnamed := calendar.Calendar{Path: "/"}
	if got := displayCalendarName(unnamed, 2); got != "Calendar 3" {
		t.Errorf("unnamed calendar = %q, want Calendar 3", got)
	}
}

// TestViewerLocationFallsBackToUTC proves a user without a stored zone still
// gets a usable location, so the agenda never panics on a nil zone.
func TestViewerLocationFallsBackToUTC(t *testing.T) {
	if got := viewerLocation(&AuthUser{}); got != time.UTC {
		t.Errorf("viewerLocation(nil zone) = %v, want UTC", got)
	}
	zone := time.FixedZone("CET", 3600)
	if got := viewerLocation(&AuthUser{Location: zone}); got != zone {
		t.Errorf("viewerLocation(zone) = %v, want the user's zone", got)
	}
}

// TestIdentityFieldErrorRendersItsMessage proves the form error carries the
// text the template shows, which is why the field and message travel together.
func TestIdentityFieldErrorRendersItsMessage(t *testing.T) {
	err := &identityFieldError{Field: "address", Message: "Enter a valid email address."}
	if got := err.Error(); got != "Enter a valid email address." {
		t.Errorf("Error() = %q", got)
	}
}
