package server

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	ical "github.com/emersion/go-ical"
	gomessage "github.com/emersion/go-message"

	"git.assilvestrar.club/lourenco/webmail"
	"git.assilvestrar.club/lourenco/webmail/internal/calendar"
	"git.assilvestrar.club/lourenco/webmail/internal/smtp"
	"git.assilvestrar.club/lourenco/webmail/internal/store"
	"git.assilvestrar.club/lourenco/webmail/internal/web"
)

// recordingSender is the Sender seam stand-in for the invitation tests: it
// records every transmitted message (an invitation sends one per attendee).
type recordingSender struct {
	msgs []*smtp.Message
	err  error
}

func (r *recordingSender) Send(_ context.Context, _, _ string, msg *smtp.Message) error {
	if r.err != nil {
		return r.err
	}
	r.msgs = append(r.msgs, msg)
	return nil
}

// invitationServer builds the real templates over the calendar, sender, and
// identity seams.
func invitationServer(t *testing.T, fc *fakeCalendar, sender Sender, ids IdentityStore) *Server {
	t.Helper()
	ren, err := web.New(webmail.Templates())
	if err != nil {
		t.Fatalf("web.New: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	opts := []Option{WithCalendar(&fakeCalendarFactory{store: fc})}
	if sender != nil {
		opts = append(opts, WithSender(sender))
	}
	if ids != nil {
		opts = append(opts, WithIdentities(ids))
	}
	return New(logger, ren, nil, opts...)
}

// scheduledEventICS is a stored event already carrying an organizer, an
// attendee, and SEQUENCE 0.
func scheduledEventICS(uid, summary string, start, end time.Time, extra string) string {
	return icsEvent(uid, summary, start, end,
		"ORGANIZER;CN=Alice:mailto:alice@example.org\r\n"+
			"ATTENDEE;CN=Bob;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:bob@example.net\r\n"+
			"SEQUENCE:0\r\n"+extra)
}

// sentCalendar decodes an outgoing message and returns the VCALENDAR-level
// METHOD, its VEVENT, and the Content-Type method parameter of the text/calendar
// part. It fails if the part carries a Content-Disposition.
func sentCalendar(t *testing.T, raw []byte) (string, *ical.Component, string) {
	t.Helper()
	e, err := gomessage.Read(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read sent message: %v", err)
	}
	if got := e.Header.Get("Content-Class"); got != "urn:content-classes:calendarmessage" {
		t.Errorf("Content-Class = %q, want urn:content-classes:calendarmessage", got)
	}
	mr := e.MultipartReader()
	if mr == nil {
		t.Fatalf("sent message is not multipart:\n%s", raw)
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("NextPart: %v", err)
		}
		mediaType, params, err := part.Header.ContentType()
		if err != nil {
			t.Fatalf("ContentType: %v", err)
		}
		if mediaType != "text/calendar" {
			continue
		}
		if disp := part.Header.Get("Content-Disposition"); disp != "" {
			t.Errorf("text/calendar part Content-Disposition = %q, want none", disp)
		}
		body, err := io.ReadAll(part.Body)
		if err != nil {
			t.Fatalf("read calendar body: %v", err)
		}
		cal, err := ical.NewDecoder(bytes.NewReader(body)).Decode()
		if err != nil {
			t.Fatalf("decode calendar part: %v\n%s", err, body)
		}
		method, err := cal.Props.Text(ical.PropMethod)
		if err != nil {
			t.Fatalf("calendar METHOD: %v", err)
		}
		if method != params["method"] {
			t.Errorf("METHOD %q != Content-Type method %q", method, params["method"])
		}
		events := vevents(cal)
		if len(events) != 1 {
			t.Fatalf("calendar carries %d VEVENTs, want 1", len(events))
		}
		return method, events[0], params["method"]
	}
	t.Fatalf("no text/calendar part in sent message:\n%s", raw)
	return "", nil, ""
}

// attendeeAddresses returns the bare addresses of a VEVENT's ATTENDEE lines.
func attendeeAddresses(vevent *ical.Component) []string {
	var out []string
	for _, prop := range vevent.Props.Values(ical.PropAttendee) {
		out = append(out, strings.TrimPrefix(prop.Value, "mailto:"))
	}
	return out
}

func TestCalendarSaveSendsRequestPerAttendee(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net, carol@example.org"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	if len(sender.msgs) != 2 {
		t.Fatalf("sent %d messages, want 2 (one per attendee)", len(sender.msgs))
	}
	wantRecipients := map[string]string{"bob@example.net": "", "carol@example.org": ""}
	for _, msg := range sender.msgs {
		if len(msg.Recipients) != 1 {
			t.Fatalf("message has %d recipients, want 1", len(msg.Recipients))
		}
		if msg.From != "alice@example.org" {
			t.Errorf("envelope From = %q, want the organizer identity", msg.From)
		}
		if _, ok := wantRecipients[msg.Recipients[0]]; !ok {
			t.Fatalf("unexpected recipient %q", msg.Recipients[0])
		}
		delete(wantRecipients, msg.Recipients[0])
		method, vevent, _ := sentCalendar(t, msg.Data)
		if method != calendar.MethodRequest {
			t.Errorf("METHOD = %q, want REQUEST", method)
		}
		org := vevent.Props.Get(ical.PropOrganizer)
		if org == nil || org.Value != "mailto:alice@example.org" {
			t.Errorf("ORGANIZER = %v, want mailto:alice@example.org", org)
		}
		if got := attendeeAddresses(vevent); len(got) != 2 {
			t.Errorf("ATTENDEEs = %v, want both invitees", got)
		}
		if vevent.Props.Get(ical.PropSequence) != nil {
			t.Errorf("first invitation should carry no SEQUENCE, got %q",
				vevent.Props.Get(ical.PropSequence).Value)
		}
	}
	if len(wantRecipients) != 0 {
		t.Errorf("recipients not delivered: %v", wantRecipients)
	}

	stored := findEvent(t, fc.put[0].cal, "")
	if stored.Props.Get(ical.PropOrganizer) == nil {
		t.Error("stored event has no ORGANIZER")
	}
	if len(stored.Props.Values(ical.PropAttendee)) != 2 {
		t.Error("stored event does not carry both ATTENDEEs")
	}
}

func TestCalendarSaveWithoutAttendeesSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Dentist"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {""},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("personal event sent %d messages, want none", len(sender.msgs))
	}
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1", len(fc.put))
	}
	stored := findEvent(t, fc.put[0].cal, "")
	if stored.Props.Get(ical.PropOrganizer) != nil || len(stored.Props.Values(ical.PropAttendee)) != 0 {
		t.Error("personal event must carry no organizer or attendees")
	}
}

func TestCalendarEditSignificantChangeBumpsAndResends(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	// Move the event later: a DTSTART change is significant, so SEQUENCE bumps
	// and the attendee is re-invited.
	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"to":         {start.Add(2 * time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.msgs))
	}
	method, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if method != calendar.MethodRequest {
		t.Errorf("METHOD = %q, want REQUEST", method)
	}
	seq := vevent.Props.Get(ical.PropSequence)
	if seq == nil || seq.Value != "1" {
		t.Errorf("SEQUENCE = %v, want 1", seq)
	}
	storedSeq := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropSequence)
	if storedSeq == nil || storedSeq.Value != "1" {
		t.Errorf("stored SEQUENCE = %v, want 1", storedSeq)
	}
}

func TestCalendarEditCosmeticChangeSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
		"uid":        {"e-uid"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync (renamed)"},
		"from":       {start.Format("2006-01-02T15:04")},
		"to":         {start.Add(time.Hour).Format("2006-01-02T15:04")},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("cosmetic change sent %d messages, want none", len(sender.msgs))
	}
	// SEQUENCE 0 is omitted on encode, so a non-bumped event has no SEQUENCE
	// property at all (RFC 5546 §3.2.2 allows this).
	if got := findEvent(t, fc.put[0].cal, "").Props.Get(ical.PropSequence); got != nil {
		t.Errorf("stored SEQUENCE = %q, want none (no bump without mail)", got.Value)
	}
}

func TestCalendarDeleteSendsCancel(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1 CANCEL", len(sender.msgs))
	}
	method, vevent, _ := sentCalendar(t, sender.msgs[0].Data)
	if method != calendar.MethodCancel {
		t.Errorf("METHOD = %q, want CANCEL", method)
	}
	if status, err := vevent.Props.Text(ical.PropStatus); err != nil || status != "CANCELLED" {
		t.Errorf("STATUS = %q (err %v), want CANCELLED", status, err)
	}
	seq := vevent.Props.Get(ical.PropSequence)
	if seq == nil || seq.Value != "1" {
		t.Errorf("SEQUENCE = %v, want 1 (bumped)", seq)
	}
	if len(fc.deleted) != 1 || fc.deleted[0] != "/cal/work/e.ics" {
		t.Errorf("deleted = %v, want the event resource", fc.deleted)
	}
}

func TestCalendarDeleteWithoutAttendeesSendsNothing(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		icsEvent("e-uid", "Dentist", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(sender.msgs) != 0 {
		t.Fatalf("personal delete sent %d messages, want none", len(sender.msgs))
	}
	if len(fc.deleted) != 1 {
		t.Errorf("deleted = %v, want the event resource", fc.deleted)
	}
}

func TestCalendarSaveSurfacesRetryableSendError(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// The DAV write must have happened before the failed send.
	if len(fc.put) != 1 {
		t.Fatalf("put called %d times, want 1 (write first, then send)", len(fc.put))
	}
	if !strings.Contains(rec.Body.String(), "invitation email could not be sent") {
		t.Errorf("response does not surface the retryable send error:\n%s", rec.Body.String())
	}
}

func TestCalendarDeleteSurfacesRetryableCancelError(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	start := withinWindow(1, 9)
	fc.objects["/cal/work"] = []calendar.Object{mustObject(t, "/cal/work/e.ics",
		scheduledEventICS("e-uid", "Project sync", start, start.Add(time.Hour), ""))}
	sender := &recordingSender{err: context.DeadlineExceeded}
	s := invitationServer(t, fc, sender, nil)

	rec := calendarRequest(t, http.MethodPost, "/calendar/delete", url.Values{
		"csrf_token": {"csrf-1"},
		"path":       {"/cal/work/e.ics"},
	}, calendarUser(), s.handleCalendarDelete)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if len(fc.deleted) != 0 {
		t.Errorf("event deleted despite a failed cancellation: %v", fc.deleted)
	}
	if !strings.Contains(rec.Body.String(), "cancellation email could not be sent") {
		t.Errorf("response does not surface the retryable cancel error:\n%s", rec.Body.String())
	}
}

// TestCalendarSaveUsesSelectedIdentityAsOrganizer proves the organizer send-as
// identity supplies From and ORGANIZER when a stored identity is chosen.
func TestCalendarSaveUsesSelectedIdentityAsOrganizer(t *testing.T) {
	fc := newFakeCalendar()
	fc.calendars = []calendar.Calendar{workCalendar()}
	ids := &fakeIdentityStore{rows: []store.Identity{{
		ID: 1, UserID: 9, DisplayName: "Alice Alias", Address: "alias@example.org", ReplyTo: "replies@example.org",
	}}}
	sender := &recordingSender{}
	s := invitationServer(t, fc, sender, ids)

	rec := calendarRequest(t, http.MethodPost, "/calendar/save", url.Values{
		"csrf_token": {"csrf-1"},
		"calendar":   {"/cal/work"},
		"title":      {"Project sync"},
		"from":       {"2026-06-01T15:00"},
		"to":         {"2026-06-01T15:30"},
		"timezone":   {"UTC"},
		"attendees":  {"bob@example.net"},
		"organizer":  {"alias@example.org"},
	}, calendarUser(), s.handleCalendarSave)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if len(sender.msgs) != 1 {
		t.Fatalf("sent %d messages, want 1", len(sender.msgs))
	}
	msg := sender.msgs[0]
	if msg.From != "alias@example.org" {
		t.Errorf("envelope From = %q, want the selected identity", msg.From)
	}
	_, vevent, _ := sentCalendar(t, msg.Data)
	org := vevent.Props.Get(ical.PropOrganizer)
	if org == nil || org.Value != "mailto:alias@example.org" {
		t.Errorf("ORGANIZER = %v, want mailto:alias@example.org", org)
	}
	if cn := org.Params.Get(ical.ParamCommonName); cn != "Alice Alias" {
		t.Errorf("ORGANIZER CN = %q, want Alice Alias", cn)
	}
}
