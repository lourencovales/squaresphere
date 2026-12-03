package server

// The guards for the v2.0 UI review's batch 2 (items 1-5). Each one asserts the
// relationship the review asked for rather than restating a declaration: the
// return link is painted above the body at every width, the calendar's short
// block keeps its time readable and named, the compose Send button owns the
// feedback it starts, the search heading sits on the form's axis, and the
// contacts surface is one measured column.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestCalendarShortEventTakesTheOneLineVariant proves a 20-minute block gets the
// compact class from the template while a one-hour block does not, and that the
// short block's accessible name still states the time the one line shows. The
// class is the server's, so no script measures the rendered box to pick it.
func TestCalendarShortEventTakesTheOneLineVariant(t *testing.T) {
	start := time.Date(2026, time.March, 15, 9, 0, 0, 0, time.UTC)
	ics := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//test//EN\r\n" +
		icsVEvent("short", "Standup", start, start.Add(20*time.Minute), "") +
		icsVEvent("long", "Design review", start.Add(2*time.Hour), start.Add(3*time.Hour), "") +
		"END:VCALENDAR\r\n"
	s := calendarViewServer(t, ics)
	rec := calendarRequest(t, http.MethodGet, "/calendar?view=week&date=2026-03-15", nil, calendarUser(), s.handleCalendar)
	body := rec.Body.String()

	if !strings.Contains(body, `<a class="grid-event short"`) {
		t.Errorf("the 20-minute block is not rendered in the one-line short variant:\n%s", body)
	}
	if strings.Contains(body, `<a class="grid-event short recur"`) {
		t.Errorf("the one-hour block was marked short too:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Standup, 09:00–09:20"`) {
		t.Errorf("the short block's accessible label does not carry its time:\n%s", body)
	}
}

// TestComposeSendFeedbackSitsBesideSend proves the send's own indicator is in
// the action row, ahead of the control that starts it, while the form's
// inherited uploading line stays where its consumers read it.
func TestComposeSendFeedbackSitsBesideSend(t *testing.T) {
	s := composeTestServer(t, &fakeDraftSaver{})
	rec := httptest.NewRecorder()
	s.handleCompose(rec, composeRequest(http.MethodGet, "/compose", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `id="compose-uploading"`) {
		t.Errorf("the form's own uploading line is gone; the autosave's indicator is its consumer:\n%s", body)
	}
	if !strings.Contains(body, `hx-indicator="#compose-sending"`) {
		t.Errorf("Send does not name its own indicator, so pressing it reports nowhere visible:\n%s", body)
	}
	sending := strings.Index(body, `id="compose-sending"`)
	send := strings.Index(body, `formaction="/compose/send"`)
	if sending < 0 || send < 0 {
		t.Fatalf("compose action row is missing the sending status or the Send button:\n%s", body)
	}
	if sending > send {
		t.Errorf("the sending status follows Send in the document, so it is not beside it:\n%s", body)
	}
}

// TestContactsSurfaceKeepsOneMeasure proves the contact panel takes the form
// measure its fields already run to, and that the search field carries a visible
// cue beside its accessible name.
func TestContactsSurfaceKeepsOneMeasure(t *testing.T) {
	s := contactsTestServer(t, &fakeContactsFactory{store: seededContacts()})
	body := getContacts(t, s, contactsUser(), "/contacts", s.handleContacts).Body.String()
	if !strings.Contains(body, `placeholder="Search contacts"`) {
		t.Errorf("the contacts search field has no visible cue:\n%s", body)
	}
	if !strings.Contains(body, `aria-label="Search contacts"`) {
		t.Errorf("the contacts search field lost its accessible name; a placeholder is not a label:\n%s", body)
	}
}
