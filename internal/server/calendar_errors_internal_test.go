package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"git.assilvestrar.club/lourenco/squaresphere/internal/calendar"
)

// calendarEventFixture builds a fake store holding one booked event in the work
// calendar, inside the agenda window.
func calendarEventFixture(t *testing.T) (*fakeCalendar, time.Time) {
	t.Helper()
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e", "Booked", start, start.Add(time.Hour), ""))}
	return fc, start
}

// calendarRecurringFixture builds a recurring event with one occurrence, so the
// occurrence-scoped paths have something real to resolve.
func calendarRecurringFixture(t *testing.T) *fakeCalendar {
	t.Helper()
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/r.ics",
		icsEvent("r", "Standup", start, start.Add(30*time.Minute),
			"RRULE:FREQ=DAILY;COUNT=3\r\n"))}
	return fc
}

// TestCalendarEventReportsAnUnloadableEvent proves the edit form's read failure
// surfaces as a page carrying the reason, not a blank form or a 500.
func TestCalendarEventReportsAnUnloadableEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	fc.getErr = errors.New("caldav unreachable")
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/event?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fe.ics",
		nil, calendarUser(), s.handleCalendarEvent)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "That event could not be loaded.") {
		t.Errorf("page does not report the load failure:\n%s", body)
	}
}

// TestCalendarEventRejectsAMalformedOccurrenceID proves a hand-edited
// recurrence_id cannot put the form into an occurrence scope it cannot resolve:
// the page says so instead of prefilling from a zero time.
func TestCalendarEventRejectsAMalformedOccurrenceID(t *testing.T) {
	fc := calendarRecurringFixture(t)
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/event?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fr.ics&recurrence_id=not-a-date",
		nil, calendarUser(), s.handleCalendarEvent)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "That occurrence could not be loaded.") {
		t.Errorf("page does not reject the malformed occurrence id:\n%s", body)
	}
}

// TestCalendarEventWithoutASeamRendersUnavailable proves an unwired calendar
// factory degrades to the unavailable page rather than attempting a load.
func TestCalendarEventWithoutASeamRendersUnavailable(t *testing.T) {
	s := calendarTestServer(t, nil, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/event?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fe.ics",
		nil, calendarUser(), s.handleCalendarEvent)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, `id="calendar"`) {
		t.Errorf("unavailable calendar page did not render:\n%s", body)
	}
}

// TestCalendarDeleteConfirmRequiresAnEventPath proves the confirmation cannot
// be opened without naming what it would delete.
func TestCalendarDeleteConfirmRequiresAnEventPath(t *testing.T) {
	fc, _ := calendarEventFixture(t)
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet, "/calendar/delete/confirm?calendar=%2Fcal%2Fwork",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "No event was selected.") {
		t.Errorf("confirmation does not ask for an event:\n%s", body)
	}
}

// TestCalendarDeleteConfirmReportsAnUnloadableEvent proves a CalDAV read failure
// during confirmation is reported on the calendar page, not answered with a 500
// or an empty confirmation.
func TestCalendarDeleteConfirmReportsAnUnloadableEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	fc.getErr = errors.New("caldav unreachable")
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fe.ics",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "That event could not be loaded.") {
		t.Errorf("confirmation does not report the load failure:\n%s", body)
	}
}

// TestCalendarDeleteConfirmRejectsAMalformedOccurrenceID proves the destructive
// scope is only offered when the occurrence it names can actually be resolved.
func TestCalendarDeleteConfirmRejectsAMalformedOccurrenceID(t *testing.T) {
	fc := calendarRecurringFixture(t)
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	rec := calendarRequest(t, http.MethodGet,
		"/calendar/delete/confirm?calendar=%2Fcal%2Fwork&path=%2Fcal%2Fwork%2Fr.ics&recurrence_id=nonsense",
		nil, calendarUser(), s.handleCalendarDeleteConfirm)

	if body := rec.Body.String(); !strings.Contains(body, "That occurrence could not be loaded.") {
		t.Errorf("confirmation does not reject the malformed occurrence id:\n%s", body)
	}
}

// TestCalendarDeleteReportsAnUnloadableEvent proves a delete whose resource
// cannot be read leaves the event in place and says so: the handler loads the
// stored object before judging recurrence, so a failed read can never fall
// through to a series delete.
func TestCalendarDeleteReportsAnUnloadableEvent(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	fc.getErr = errors.New("caldav unreachable")
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, nil)

	form := url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"scope":      {scopeSeries},
	}
	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", form,
		calendarUser(), s.handleCalendarDelete)

	if body := rec.Body.String(); !strings.Contains(body, "That event could not be deleted.") {
		t.Errorf("delete does not report the load failure:\n%s", body)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("delete wrote after a failed load: %v", fc.deleted)
	}
}

// TestCalendarVisibilityRequiresACalendar proves an incomplete visibility post
// is refused with a message rather than silently saving a preference for an
// empty path.
func TestCalendarVisibilityRequiresACalendar(t *testing.T) {
	fc, _ := calendarEventFixture(t)
	prefs := &fakeCalendarPrefs{}
	s := calendarTestServer(t, &fakeCalendarFactory{store: fc}, prefs)

	form := url.Values{"csrf_token": {"csrf-1"}, "visible": {"1"}}
	rec := calendarRequest(t, http.MethodPost, "/calendar/visibility", form,
		calendarUser(), s.handleCalendarVisibility)

	if body := rec.Body.String(); !strings.Contains(body, "Calendar preferences could not be saved.") {
		t.Errorf("visibility does not refuse an empty calendar path:\n%s", body)
	}
	if prefs.saveCalls != 0 {
		t.Errorf("visibility saved %d time(s) without a calendar path", prefs.saveCalls)
	}
}
